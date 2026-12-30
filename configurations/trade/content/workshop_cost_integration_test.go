//go:build integration

package content_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/month_closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	workshops "github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// moveAt posts an issue or a return of a day, at a warehouse.
func (r *repair) moveAt(t *testing.T, def entity.Definition, at time.Time, warehouse id.ID, lines ...fields) fields {
	t.Helper()
	return r.f.call(t, http.MethodPost, documentPath(def), withPosting(r.movingAt(def, at, warehouse, lines...)), 201)
}

func (r *repair) movingAt(def entity.Definition, at time.Time, warehouse id.ID, lines ...fields) fields {
	body := r.moving(def, lines...)
	body["date"], body["warehouseId"] = at.Format(time.RFC3339), warehouse
	return body
}

// closeAt closes the work order on a day with what it has been given.
func (r *repair) closeAt(t *testing.T, at time.Time) {
	t.Helper()
	r.body["date"] = at.Format(time.RFC3339)
	r.close(t)
}

// inCost is what the workshop has at a moment, by the closings.
func (f *workshop) inCost(t *testing.T, at time.Time, quantity int64, cost types.MinorUnits) {
	t.Helper()
	balances, err := inventory_cost.Register.BalancesAt(f.ctx, at, accumulation.Filter{"item_id": f.oil})
	require.NoError(t, err)
	var got struct {
		quantity types.Quantity
		cost     types.MinorUnits
	}
	for _, b := range balances {
		if b.InWorkshop() {
			got.quantity, got.cost = got.quantity+b.Quantity, got.cost+b.Amount
		}
	}
	require.Equal(t, pieces(quantity), got.quantity)
	require.Equal(t, cost, got.cost)
}

// soldFor is what the sales of a month cost, by work order.
func (f *workshop) soldFor(t *testing.T, month time.Month) map[id.ID]types.MinorUnits {
	t.Helper()
	rows, err := sales.Register.Turnovers(f.ctx, monthStart(month), monthStart(month+1), nil)
	require.NoError(t, err)
	costs := map[id.ID]types.MinorUnits{}
	for _, row := range rows {
		if row.Cost != 0 {
			costs[row.WorkOrderID] += row.Cost
		}
	}
	return costs
}

func (f *workshop) again(t *testing.T, def entity.Definition, stored fields, want int) fields {
	t.Helper()
	return f.call(t, http.MethodPost, pathOf(def, stored)+"/post", nil, want)
}

// balanced checks the cost of the closed months from first to last against the
// documents: what the registers of the quantities have, what the sales bear and
// what the suppliers were paid.
func (f *workshop) balanced(t *testing.T, first, last time.Month) {
	t.Helper()
	type pile struct {
		organization, warehouse, item, order id.ID
		line                                 string
	}
	type batch struct {
		quantity types.Quantity
		cost     types.MinorUnits
	}
	for month := first; month <= last; month++ {
		from, to := monthStart(month), monthStart(month+1)
		at := func(moment time.Time) map[pile]batch {
			balances, err := inventory_cost.Register.BalancesAt(f.ctx, moment, nil)
			require.NoError(t, err)
			costs := map[pile]batch{}
			for _, b := range balances {
				require.True(t, b.Quantity.IsPositive() && !b.Amount.IsNegative(), "%+v", b)
				costs[pile{b.OrganizationID, b.WarehouseID, b.ItemID, b.WorkOrderID, b.LineCode}] = batch{b.Quantity, b.Amount}
			}
			return costs
		}
		opening, closing := at(from), at(to)

		// Every line has as many goods as the workshop, every warehouse as the stock.
		quantities := map[pile]types.Quantity{}
		has, err := work_in_progress.Register.BalancesAt(f.ctx, to, nil)
		require.NoError(t, err)
		for _, b := range has {
			quantities[pile{b.OrganizationID, b.WarehouseID, b.ItemID, b.WorkOrderID, b.LineCode}] += b.Quantity
		}
		stocked, err := stock.Register.BalancesAt(f.ctx, to, nil)
		require.NoError(t, err)
		for _, b := range stocked {
			quantities[pile{b.OrganizationID, b.WarehouseID, b.ItemID, id.Nil(), ""}] += b.Quantity
		}
		for key, quantity := range quantities {
			if quantity.IsZero() {
				delete(quantities, key) // a reserve and the free stock that lacks it
			}
		}
		costed := map[pile]types.Quantity{}
		for key, b := range closing {
			costed[key] = b.quantity
		}
		require.Equal(t, quantities, costed, "%s", month)

		// Opening + issued − returned − consumed = closing, for every line, and
		// what is consumed is what the sales of the order bear.
		moved, err := inventory_cost.Register.MovementsBetween(f.ctx, from, to, nil)
		require.NoError(t, err)
		lines, consumed := map[pile]batch{}, map[id.ID]types.MinorUnits{}
		for key, b := range opening {
			if key.line != "" {
				lines[key] = b
			}
		}
		var transit batch // what the warehouse gave less what the workshop took
		for _, m := range moved {
			sign := types.MinorUnits(1)
			if m.RecordType == entity.RecordTypeExpense {
				sign = -1
			}
			if m.Operation == inventory_cost.Issue || m.Operation == inventory_cost.Return {
				transit.quantity += m.Quantity * types.Quantity(sign)
				transit.cost += m.Amount * sign
			}
			if !m.InWorkshop() {
				continue
			}
			key := pile{m.OrganizationID, m.WarehouseID, m.ItemID, m.WorkOrderID, m.LineCode}
			b := lines[key]
			b.quantity, b.cost = b.quantity+m.Quantity*types.Quantity(sign), b.cost+m.Amount*sign
			require.False(t, b.quantity.IsNegative() || b.cost.IsNegative(), "%s: %+v after %+v", month, b, m)
			lines[key] = b
			if m.Operation == inventory_cost.Consumption {
				consumed[m.WorkOrderID] += m.Amount
			}
		}
		require.Zero(t, transit)
		for key, b := range lines {
			require.Equal(t, closing[key], b, "%s", month)
		}
		borne := f.soldFor(t, month)
		for order, cost := range consumed {
			require.Equal(t, cost, borne[order], "%s", month)
		}

		// Nothing is lost: what came is what is left and what was spent.
		var total types.MinorUnits
		for _, b := range opening {
			total += b.cost
		}
		bought, err := purchases.Register.Turnovers(f.ctx, from, to, nil)
		require.NoError(t, err)
		for _, p := range bought {
			total += p.Amount
		}
		for _, cost := range borne {
			total -= cost
		}
		lost, err := stock_operations.Register.Turnovers(f.ctx, from, to, accumulation.Filter{"kind": stock_operations.WriteOff})
		require.NoError(t, err)
		for _, o := range lost {
			total -= o.Cost
		}
		for _, b := range closing {
			total -= b.cost
		}
		require.Zero(t, total, "%s", month)
	}
}

// Issued in December, returned in part and consumed in January: the parts keep
// December's average whatever January pays, nothing is left in the workshop, and
// a price changed in December goes all the way through.
func TestWorkshopCostAcrossTheYear(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(12, 1), f.warehouse, 2, 100)
	receipt := f.draft(day(12, 2), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency}, f.line(5, "price", "101", "amount", "505"))
	stored := f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), withPosting(receipt), 201)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{})
	job.moveAt(t, workshop_issue.Definition, day(12, 20), f.warehouse, job.part("goods", 0, 3))
	december, _ := f.closeMonth(t, 12)
	f.costs(t, f.warehouse, monthStart(13), 4, 403)
	f.inCost(t, day(12, 19), 0, 0)
	f.inCost(t, day(12, 21), 3, 302)
	f.inCost(t, monthStart(13), 3, 302)

	f.bought(t, day(13, 5), f.warehouse, 10, 200)
	job.moveAt(t, workshop_return.Definition, day(13, 10), f.warehouse, job.part("goods", 0, 1))
	job.body["goods"].([]fields)[0]["quantity"] = 2
	job.closeAt(t, day(13, 15))
	january, _ := f.closeMonth(t, 13)
	settled := func() {
		t.Helper()
		f.costs(t, f.warehouse, monthStart(13), 4, 403)
		f.inCost(t, monthStart(13), 3, 302)
		f.inCost(t, day(13, 11), 2, 201)
		f.inCost(t, monthStart(14), 0, 0)
		f.costs(t, f.warehouse, monthStart(14), 15, 2504)
		require.Equal(t, map[id.ID]types.MinorUnits{idOf(job.current): 201}, f.soldFor(t, 13))
		f.balanced(t, 12, 13)
	}
	settled()

	receipt["goods"] = []fields{f.line(5, "price", "200", "amount", "1000")}
	stored = f.rewrite(t, goods_receipt.Definition, stored, receipt)
	refusal := f.again(t, month_closing.Definition, january, 422)
	require.Equal(t, posting.CodeSequenceNotRestored, refusal["code"], "January waits for December")
	f.again(t, month_closing.Definition, december, 200)
	f.again(t, month_closing.Definition, january, 200)
	f.inCost(t, monthStart(13), 3, 514)
	f.inCost(t, monthStart(14), 0, 0)
	require.Equal(t, map[id.ID]types.MinorUnits{idOf(job.current): 343}, f.soldFor(t, 13))
	f.balanced(t, 12, 13)

	receipt["goods"] = []fields{f.line(5, "price", "101", "amount", "505")}
	f.rewrite(t, goods_receipt.Definition, stored, receipt)
	f.again(t, month_closing.Definition, december, 200)
	f.again(t, month_closing.Definition, january, 200)
	settled()

	// An issue is in the sequence too: posting it again reopens its month.
	f.again(t, month_closing.Definition, january, 200)
	f.call(t, http.MethodPost, pathOf(month_closing.Definition, january)+"/unpost", nil, 200)
	f.inCost(t, monthStart(14), 3, 302)
	f.call(t, http.MethodPost, pathOf(month_closing.Definition, december)+"/unpost", nil, 200)
	f.inCost(t, monthStart(14), 0, 0)
	refusal = f.again(t, month_closing.Definition, january, 422)
	require.Equal(t, month_closing.CodeStockShort, refusal["code"], "December's cost is gone")
	f.again(t, month_closing.Definition, december, 200)
	f.again(t, month_closing.Definition, january, 200)
	settled()
}

// A month closed before the one the goods were given in cannot tell their cost.
func TestWorkshopCostNeedsTheMonthOfTheIssue(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(10, 1), f.warehouse, 5, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(2, "price", "400")}, []fields{})
	job.moveAt(t, workshop_issue.Definition, day(10, 20), f.warehouse, job.part("goods", 0, 2))
	job.close(t)
	refusal := f.refused(t, http.MethodPost, documentPath(month_closing.Definition), withPosting(f.draft(day(11, 28), nil)), 422, month_closing.CodeStockShort)
	require.Contains(t, refusal, "ЗН-1")
	require.Contains(t, refusal, "Из цеха выбыло больше")
	f.closeMonth(t, 10)
	f.closeMonth(t, 11)
	f.balanced(t, 10, 11)
	require.Equal(t, map[id.ID]types.MinorUnits{idOf(job.current): 200}, f.soldFor(t, 11))
}

// Goods come back to a warehouse that has nothing in the month, and to those
// that send them to each other: a return keeps the cost of its issue, and no
// average depends on itself through the workshop.
func TestWorkshopCostOverWarehouses(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(10, 1), f.warehouse, 3, 100)
	f.bought(t, day(10, 1), f.other, 7, 160)
	job := f.repair(t, "ЗН-1", []fields{f.line(6, "price", "400")}, []fields{f.line(4, "workCode", 11), f.line(2, "workCode", 12)})
	issue, giveBack := workshop_issue.Definition, workshop_return.Definition
	job.moveAt(t, issue, day(10, 10), f.warehouse, job.part("goods", 0, 3))
	job.moveAt(t, issue, day(10, 11), f.other, job.part("goods", 0, 3), job.part("materials", 0, 4))
	f.closeMonth(t, 10)
	f.costs(t, f.warehouse, monthStart(11), 0, 0)
	f.costs(t, f.other, monthStart(11), 0, 0)
	f.inCost(t, monthStart(11), 10, 1420)

	// Nothing but the return happens in the warehouses in November.
	job.moveAt(t, giveBack, day(11, 3), f.warehouse, job.part("goods", 0, 2))
	november, _ := f.closeMonth(t, 11)
	f.costs(t, f.warehouse, monthStart(12), 2, 200)
	f.balanced(t, 10, 11)

	// In December the warehouses also send the goods to each other, and what is
	// given again is returned again.
	f.bought(t, day(12, 1), f.warehouse, 5, 137)
	f.write(t, stock_transfer.Definition, day(12, 2), route(f.warehouse, f.other), f.line(4))
	f.write(t, stock_transfer.Definition, day(12, 3), route(f.other, f.warehouse), f.line(1))
	job.moveAt(t, issue, day(12, 4), f.other, job.part("goods", 0, 2), job.part("materials", 1, 1))
	job.moveAt(t, giveBack, day(12, 5), f.other, job.part("goods", 0, 4), job.part("materials", 0, 1))
	job.moveAt(t, issue, day(12, 6), f.other, job.part("goods", 0, 1))
	job.moveAt(t, issue, day(12, 7), f.warehouse, job.part("goods", 0, 3), job.part("materials", 1, 1))
	f.write(t, stock_transfer.Definition, day(12, 8), route(f.other, f.warehouse), f.line(1))
	f.sold(t, day(12, 9), f.warehouse, 1)
	f.write(t, stock_write_off.Definition, day(12, 9), at(f.other), f.line(1))
	december, _ := f.closeMonth(t, 12)
	f.balanced(t, 10, 12)

	job.moveAt(t, issue, day(13, 2), f.other, job.part("materials", 0, 1))
	job.closeAt(t, day(13, 20))
	january, _ := f.closeMonth(t, 13)
	f.inCost(t, monthStart(14), 0, 0)
	f.balanced(t, 10, 13)
	before := f.soldFor(t, 13)

	// Reopened, the order is in work in January again: December stays closed.
	job.turn(t, workInProgress)
	f.again(t, month_closing.Definition, january, 200)
	require.Empty(t, f.soldFor(t, 13))
	f.balanced(t, 10, 13)
	job.close(t)
	f.again(t, month_closing.Definition, january, 200)
	require.Equal(t, before, f.soldFor(t, 13))
	f.inCost(t, monthStart(14), 0, 0)
	for _, closing := range []fields{november, december, january} {
		f.again(t, month_closing.Definition, closing, 200)
	}
	require.Equal(t, before, f.soldFor(t, 13), "closing again changes nothing")
	f.balanced(t, 10, 13)
}

// A return is dated no earlier than its goods were given, whichever of the two
// is moved.
func TestWorkshopReturnFollowsItsIssue(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(10, 1), f.warehouse, 5, 100)
	f.bought(t, day(10, 1), f.other, 5, 100)
	job := f.repair(t, "ЗН-1", []fields{f.line(4, "price", "400")}, []fields{})
	issue, giveBack := workshop_issue.Definition, workshop_return.Definition
	given := job.moveAt(t, issue, day(11, 10), f.warehouse, job.part("goods", 0, 2))
	job.moveAt(t, issue, day(11, 1), f.other, job.part("goods", 0, 2))
	early := job.movingAt(giveBack, day(11, 9), f.warehouse, job.part("goods", 0, 1))
	refusal := f.refused(t, http.MethodPost, documentPath(giveBack), withPosting(early), 422, workshops.CodeBeforeIssue)
	require.Contains(t, refusal, "09.11.2026")
	// The hour of the same day does not matter.
	back := job.moveAt(t, giveBack, day(11, 10).Add(-5*time.Hour), f.warehouse, job.part("goods", 0, 1))
	body := job.movingAt(issue, day(11, 12), f.warehouse, job.part("goods", 0, 2))
	body["number"], body["version"], body["organizationId"] = given["number"], given["version"], given["organizationId"]
	f.refused(t, http.MethodPut, pathOf(issue, given)+"/repost", body, 422, workshops.CodeBeforeIssue)
	f.call(t, http.MethodPost, pathOf(giveBack, back)+"/unpost", nil, 200)
	f.call(t, http.MethodPut, pathOf(issue, given)+"/repost", body, 200)
}

// Work orders begun before the option, and those kept without it, are costed at
// the average of the month they are closed in, beside the workshop's. Disabling
// the option over an empty workshop leaves its cost to the closings.
func TestWorkshopCostBesideDirectOrders(t *testing.T) {
	f := newWorkshop(t)
	f.bought(t, day(11, 1), f.warehouse, 10, 100)
	lines := func() ([]fields, []fields) {
		return []fields{f.line(1, "price", "400")}, []fields{f.line(1, "workCode", 11)}
	}
	goods, materials := lines()
	direct := f.repair(t, "ЗН-1", goods, materials)
	f.setWorkshop(t, true)
	goods, materials = lines()
	job := f.repair(t, "ЗН-2", goods, materials)
	job.moveAt(t, workshop_issue.Definition, day(11, 26), f.warehouse, job.part("goods", 0, 1), job.part("materials", 0, 1))
	f.closeMonth(t, 11)
	f.costs(t, f.warehouse, monthStart(12), 8, 800)
	f.inCost(t, monthStart(12), 2, 200)

	f.bought(t, day(12, 1), f.warehouse, 8, 200) // the average is 150
	direct.closeAt(t, day(12, 10))
	job.closeAt(t, day(12, 11))
	f.setWorkshop(t, false) // nothing is in the workshop, but its cost is
	december, _ := f.closeMonth(t, 12)
	want := map[id.ID]types.MinorUnits{idOf(direct.current): 300, idOf(job.current): 200}
	require.Equal(t, want, f.soldFor(t, 12))
	f.inCost(t, monthStart(13), 0, 0)
	f.balanced(t, 11, 12)
	f.setWorkshop(t, true)
	rowsOf := map[string]map[string]any{}
	for _, row := range f.reconciliation(t, "2026-12-01", "2026-12-31") {
		rowsOf[fmt.Sprint(row["sales_cost"])] = row
	}
	row := func(consumed, direct, borne, taken, beside string) map[string]any {
		return map[string]any{"month": "2026-12-01", "status": "matches", "written_off": "2", "consumed": consumed, "direct": direct, "sales_cost": borne, "consumed_cost": taken, "direct_cost": beside, "difference": "0"}
	}
	require.Equal(t, map[string]map[string]any{"300": row("0", "2", "300", "0", "300"), "200": row("2", "0", "200", "200", "0")}, rowsOf)
	f.again(t, month_closing.Definition, december, 200)
	require.Equal(t, want, f.soldFor(t, 12))

	rows, err := stock_operations.Register.Turnovers(f.ctx, monthStart(12), monthStart(13), accumulation.Filter{"kind": stock_operations.Consumption})
	require.NoError(t, err)
	costs := map[id.ID]types.MinorUnits{}
	for _, row := range rows {
		costs[row.WorkOrderID] += row.Cost
	}
	require.Equal(t, map[id.ID]types.MinorUnits{idOf(direct.current): 150, idOf(job.current): 100}, costs)
}

// Each organization closes its own workshop.
func TestWorkshopCostIsTheOrganizations(t *testing.T) {
	f := newPlant(t)
	first, second := f.organization, id.New()
	f.exec(t, `INSERT INTO cat_organizations SELECT (jsonb_populate_record(o, jsonb_build_object('id', $1::text, 'code', 'ORG-2', 'name', 'Вторая', 'is_default', false))).* FROM cat_organizations o WHERE id = $2`, second, first)
	jobs := map[id.ID]*repair{}
	for organization, price := range map[id.ID]int{first: 100, second: 300} {
		f.organization = organization
		f.bought(t, day(11, 1), f.warehouse, 5, price)
		job := f.repair(t, "ЗН-"+fmt.Sprint(price), []fields{f.line(2, "price", "400")}, []fields{})
		job.moveAt(t, workshop_issue.Definition, day(11, 26), f.warehouse, job.part("goods", 0, 2))
		job.close(t)
		jobs[organization] = job
	}
	f.organization = first
	f.closeMonth(t, 11)
	require.Equal(t, map[id.ID]types.MinorUnits{idOf(jobs[first].current): 200}, f.soldFor(t, 11))
	f.organization = second
	f.closeMonth(t, 11)
	require.Equal(t, map[id.ID]types.MinorUnits{idOf(jobs[first].current): 200, idOf(jobs[second].current): 600}, f.soldFor(t, 11))
	f.balanced(t, 11, 11)
}

// An issue posted while its month is being closed is either in the closing or
// moves the sequence back: the closing never claims a month it has not counted.
func TestWorkshopCostRace(t *testing.T) {
	f := newPlant(t)
	f.bought(t, day(11, 1), f.warehouse, 40, 100)
	jobs := make([]*repair, 6)
	for i := range jobs {
		jobs[i] = f.repair(t, fmt.Sprintf("ЗН-%d", i), []fields{f.line(2, "price", "400")}, []fields{})
		jobs[i].move(t, workshop_issue.Definition, jobs[i].part("goods", 0, 1))
	}
	closing, _ := f.closeMonth(t, 11)
	for i, job := range jobs {
		issued := f.start(t, http.MethodPost, documentPath(workshop_issue.Definition), withPosting(job.moving(workshop_issue.Definition, job.part("goods", 0, 1))))
		// The form saves the same order: it takes its row before the sequence.
		saved := f.start(t, http.MethodPut, job.url()+"/repost", job.body)
		closed := f.start(t, http.MethodPost, pathOf(month_closing.Definition, closing)+"/post", nil)
		for _, got := range []answer{<-issued, <-saved, <-closed} {
			require.Contains(t, []int{200, 201}, got.status, "%d: %s", i, got.body)
		}
		var boundary time.Time
		require.NoError(t, f.db.Pool.QueryRow(f.ctx, `SELECT boundary FROM sys_sequence_boundaries WHERE sequence = $1 AND partition = $2`, inventory_cost.Sequence, f.organization).Scan(&boundary))
		if boundary.Equal(monthStart(12)) {
			f.balanced(t, 11, 11)
		}
		f.again(t, month_closing.Definition, closing, 200)
		f.balanced(t, 11, 11)
	}
	f.inCost(t, monthStart(12), 12, 1200)
}

// Whatever is given, returned, moved and consumed over three months, nothing of
// the cost is lost, and a second calculation gives the same.
func TestWorkshopCostOfAnything(t *testing.T) {
	f := newPlant(t)
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 7))
	places := []id.ID{f.warehouse, f.other}
	issue, giveBack := workshop_issue.Definition, workshop_return.Definition
	send := func(def entity.Definition, body fields) bool {
		got := <-f.start(t, http.MethodPost, documentPath(def), withPosting(body))
		require.Contains(t, []int{201, 422}, got.status, got.body)
		return got.status == 201
	}
	for _, place := range places {
		f.bought(t, day(10, 1), place, 20, 100+random.IntN(100))
	}
	var jobs []*repair
	done := 0
	var closings []fields
	for month := time.Month(10); month <= 12; month++ {
		for i := range 2 {
			job := f.repair(t, fmt.Sprintf("ЗН-%d-%d", month, i), []fields{f.line(3, "price", "400")}, []fields{f.line(3, "workCode", 11), f.line(2, "workCode", 12)})
			jobs = append(jobs, job)
		}
		for date := 2; date <= 25; date++ {
			at := day(month, date)
			place, other := places[random.IntN(2)], places[random.IntN(2)]
			job := jobs[random.IntN(len(jobs))]
			part, line := "goods", 0
			if random.IntN(2) == 0 {
				part, line = "materials", random.IntN(2)
			}
			ok := false
			switch random.IntN(8) {
			case 0:
				f.bought(t, at, place, 1+random.IntN(4), 80+random.IntN(150))
				ok = true
			case 1:
				if place != other {
					ok = send(stock_transfer.Definition, f.draft(at, route(place, other), f.line(1+random.IntN(5))))
				}
			case 2:
				ok = send(giveBack, job.movingAt(giveBack, at, place, job.part(part, line, 1+random.IntN(2))))
			default:
				ok = send(issue, job.movingAt(issue, at, place, job.part(part, line, 1+random.IntN(2))))
			}
			if ok {
				done++
			}
		}
		// An order that has got all it needs is closed.
		kept := jobs[:0:0]
		for _, job := range jobs {
			job.body["date"], job.body["stateId"] = day(month, 26).Format(time.RFC3339), workCompleted
			got := <-f.start(t, http.MethodPut, job.url()+"/repost", job.body)
			if got.status == 200 {
				job.keep(f.call(t, http.MethodGet, job.url(), nil, 200))
				job.turn(t, workClosed)
				continue
			}
			job.body["stateId"] = workInProgress
			kept = append(kept, job)
		}
		if jobs = kept; len(jobs) == 0 {
			jobs = append(jobs, f.repair(t, fmt.Sprintf("ЗН-%d", month), []fields{f.line(3, "price", "400")}, []fields{f.line(3, "workCode", 11), f.line(2, "workCode", 12)}))
		}
		preliminary := f.reportTotals(t, month)
		closing, _ := f.closeMonth(t, month)
		closings = append(closings, closing)
		final := f.reportTotals(t, month)
		require.Equal(t, preliminary.quantity, final.quantity, "the closing moves no goods")
		require.True(t, preliminary.estimated, "%s", month)
		require.False(t, final.estimated, "%s", month)
		f.inCost(t, monthStart(month+1), final.quantity/int64(pieces(1)), types.MinorUnits(final.cost))
	}
	require.Greater(t, done, 30, "the scenario does something")
	f.balanced(t, 10, 12)
	rows := func() []inventory_cost.Movement {
		moved, err := inventory_cost.Register.MovementsBetween(f.ctx, time.Time{}, time.Time{}, nil)
		require.NoError(t, err)
		for i := range moved {
			moved[i].LineID, moved[i].RecorderVersion, moved[i].CreatedAt = id.Nil(), 0, time.Time{}
		}
		return moved
	}
	before := rows()
	for _, closing := range closings {
		f.again(t, month_closing.Definition, closing, 200)
	}
	require.Equal(t, before, rows())
}

// report reads a report of the workshop's cost as the accountant does.
func (f *workshop) report(t *testing.T, key string, from, to string, columns ...string) []map[string]any {
	t.Helper()
	filters := fields{}
	for name, date := range map[string]string{"from_date": from, "to_date": to} {
		if date != "" {
			filters[name] = date
		}
	}
	rows := reportItems(t, callReport(t, f.router, f.roleUser(t, registry.RoleAccountant), http.MethodPost, "/reports/"+key, fields{"select": columns, "filters": filters, "limit": 500}, 200))
	for _, row := range rows {
		maps.DeleteFunc(row, func(name string, _ any) bool { return !slices.Contains(columns, name) })
		for name, value := range row {
			if amount, ok := value.(map[string]any); ok {
				require.Equal(t, "RUB", amount["currencyCode"], "%v", amount)
				row[name] = amount["amount"]
			}
		}
	}
	return rows
}

var _workshopParts = []string{"opening", "issue", "return", "consumption", "closing"}

// inWorkshop is one row of the cost report: quantities, then costs, of the parts.
func (f *workshop) inWorkshop(t *testing.T, from, to string) []string {
	t.Helper()
	columns := []string{"status"}
	for _, sum := range []string{"quantity", "cost"} {
		for _, part := range _workshopParts {
			columns = append(columns, part+"_"+sum)
		}
	}
	rows := f.report(t, content.WorkshopCostReport, from, to, columns...)
	require.LessOrEqual(t, len(rows), 1, rows)
	var got []string
	for _, row := range rows {
		for _, column := range columns {
			got = append(got, fmt.Sprint(row[column]))
		}
	}
	return got
}

// The cost of the workshop is shown at any date, before the month is closed as
// an estimate, and every change is explained by a movement.
func TestWorkshopCostReport(t *testing.T) {
	f := newPlant(t)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{})
	f.bought(t, day(12, 1), f.warehouse, 7, 100)
	job.moveAt(t, workshop_issue.Definition, day(12, 20), f.warehouse, job.part("goods", 0, 3))
	december := []string{"preliminary", "0", "3", "0", "0", "3", "0", "300", "0", "0", "300"}
	require.Equal(t, december, f.inWorkshop(t, "2026-12-01", "2026-12-31"))
	require.Empty(t, f.inWorkshop(t, "2026-12-01", "2026-12-19"), "nothing is there yet")
	closing, _ := f.closeMonth(t, 12)
	december[0] = "final"
	require.Equal(t, december, f.inWorkshop(t, "2026-12-01", "2026-12-31"))

	f.bought(t, day(13, 5), f.warehouse, 10, 200)
	job.moveAt(t, workshop_return.Definition, day(13, 10), f.warehouse, job.part("goods", 0, 1))
	require.Equal(t, []string{"preliminary", "3", "0", "1", "0", "2", "300", "0", "100", "0", "200"}, f.inWorkshop(t, "2027-01-01", "2027-01-31"))
	require.Equal(t, december, f.inWorkshop(t, "2026-12-01", "2026-12-31"), "January changes nothing in December")
	job.body["goods"].([]fields)[0]["quantity"] = 2
	job.closeAt(t, day(13, 15))
	sold := []string{"preliminary", "3", "0", "1", "2", "0", "300", "0", "100", "200", "0"}
	require.Equal(t, sold, f.inWorkshop(t, "2027-01-01", "2027-01-31"))
	reconciled := func(status, borne, taken string) {
		t.Helper()
		require.Equal(t, []map[string]any{{"month": "2027-01-01", "status": status, "written_off": "2", "consumed": "2", "direct": "0",
			"sales_cost": borne, "consumed_cost": taken, "direct_cost": "0", "difference": "0"}},
			f.reconciliation(t, "2027-01-10", "2027-01-20"))
	}
	reconciled("not_costed", "0", "0")
	january, _ := f.closeMonth(t, 13)
	sold[0] = "final"
	require.Equal(t, sold, f.inWorkshop(t, "2027-01-01", "2027-01-31"))
	reconciled("matches", "200", "200")
	require.Empty(t, f.inWorkshop(t, "2027-02-01", ""), "an empty workshop costs nothing")

	// December is reopened: what January's closing wrote is out of date.
	f.bought(t, day(12, 2), f.warehouse, 3, 200)
	reconciled("not_costed", "0", "0")
	require.Equal(t, []string{"preliminary", "0", "3", "1", "2", "0", "0", "495", "165", "330", "0"}, f.inWorkshop(t, "", ""), "10 pieces of December for 1300 and 10 of January for 2000")
	f.again(t, month_closing.Definition, closing, 200)
	require.Equal(t, []string{"preliminary", "3", "0", "1", "2", "0", "390", "0", "130", "260", "0"}, f.inWorkshop(t, "2027-01-01", "2027-01-31"))
	f.again(t, month_closing.Definition, january, 200)
	reconciled("matches", "260", "260")

	// What the prices do not tell is not shown as free of charge.
	other := f.repair(t, "ЗН-2", []fields{{"itemId": f.pads, "quantity": 1, "price": "50"}}, []fields{})
	f.call(t, http.MethodPost, documentPath(goods_receipt.Definition), withPosting(f.draft(day(14, 1), fields{"supplierId": f.supplier, "warehouseId": f.warehouse, "currencyId": f.currency},
		fields{"itemId": f.pads, "quantity": 1, "price": "50", "amount": "50"})), 201)
	f.exec(t, `DELETE FROM reg_purchases_movements WHERE item_id = $1`, f.pads)
	other.moveAt(t, workshop_issue.Definition, day(14, 3), f.warehouse, other.part("goods", 0, 1))
	require.Equal(t, []string{"unknown", "0", "1", "0", "0", "1", "0", "0", "0", "0", "0"}, f.inWorkshop(t, "2027-02-01", "2027-02-28"))

	for _, key := range []string{content.WorkshopCostReport, content.WorkshopReconciliationReport} {
		for role, want := range map[string]int{registry.RoleAccountant: 200, registry.RoleManager: 403, content.RoleStorekeeper: 403, content.RoleCashier: 403} {
			callReport(t, f.router, f.roleUser(t, role), http.MethodPost, "/reports/"+key, fields{}, want)
		}
		elsewhere := withSecurityProfile(f.roleUser(t, registry.RoleAccountant), map[string][]string{"organization": {f.addOrganization(t, "ORG-"+key[len(key)-4:]).String()}}, nil)
		require.Empty(t, reportItems(t, callReport(t, f.router, elsewhere, http.MethodPost, "/reports/"+key, fields{}, 200)))
		blind := withSecurityProfile(f.roleUser(t, registry.RoleAccountant), nil, map[string]*security.FieldPolicy{"inventory_cost:read": {AllowedFields: []string{"*", "-amount"}}})
		callReport(t, f.router, blind, http.MethodPost, "/reports/"+key, fields{}, 403)
	}
}

// Until the accounting currency is chosen the workshop shows its quantities.
func TestWorkshopReportsWithoutTheAccountingCurrency(t *testing.T) {
	f := newPlant(t)
	job := f.repair(t, "ЗН-1", []fields{f.line(3, "price", "400")}, []fields{})
	f.bought(t, day(12, 1), f.warehouse, 7, 100)
	job.moveAt(t, workshop_issue.Definition, day(12, 20), f.warehouse, job.part("goods", 0, 3))
	f.exec(t, `UPDATE cat_currencies SET is_base = FALSE`)
	require.Equal(t, []string{"unknown", "0", "3", "0", "0", "3", "0", "0", "0", "0", "0"}, f.inWorkshop(t, "2026-12-01", "2026-12-31"))
	job.closeAt(t, day(12, 21))
	compared := f.reconciliation(t, "2026-12-01", "2026-12-31")
	require.Len(t, compared, 1)
	require.Equal(t, "not_costed", compared[0]["status"])
	require.Equal(t, "3", compared[0]["consumed"])
	for _, key := range []string{content.WorkshopCostReport, content.WorkshopReconciliationReport} {
		require.Len(t, reportItems(t, callReport(t, f.router, f.roleUser(t, registry.RoleAccountant), http.MethodPost, "/reports/"+key, fields{}, 200)), 1, "with the columns shown at first")
	}
}

// TestWorkshopReconciliationDrillDown verifies that trade-workshop-reconciliation
// exposes drill-down metadata and explains both individual rows and grand totals
// down to source movements and recorder documents.
func TestWorkshopReconciliationDrillDown(t *testing.T) {
	f := newWorkshop(t)
	f.bought(t, day(12, 1), f.warehouse, 10, 100)

	// One work order takes 3 units directly from the warehouse (before workshop_stock),
	// and another consumes 2 units through workshop stock.
	directJob := f.repair(t, "ЗН-СВ-2", []fields{f.line(3, "price", "400")}, []fields{})
	f.setWorkshop(t, true)
	wipJob := f.repair(t, "ЗН-СВ-1", []fields{f.line(2, "price", "400")}, []fields{})
	wipJob.moveAt(t, workshop_issue.Definition, day(12, 5), f.warehouse, wipJob.part("goods", 0, 2))
	directJob.closeAt(t, day(12, 10))
	wipJob.closeAt(t, day(12, 12))

	f.closeMonth(t, 12)

	accountant := f.roleUser(t, registry.RoleAccountant)
	decodeObj := func(raw []byte) map[string]any {
		t.Helper()
		var out map[string]any
		require.NoError(t, json.Unmarshal(raw, &out), string(raw))
		return out
	}
	meta := decodeObj(callReport(t, f.router, accountant, http.MethodGet, "/reports/"+content.WorkshopReconciliationReport+"/metadata", nil, 200))
	drillMeta, ok := meta["drillDown"].(map[string]any)
	require.True(t, ok, "reconciliation metadata must declare drillDown")
	require.Contains(t, drillMeta["columns"], "written_off")
	require.Contains(t, drillMeta["columns"], "consumed")
	require.Contains(t, drillMeta["columns"], "sales_cost")
	require.Contains(t, drillMeta["columns"], "consumed_cost")
	require.Contains(t, drillMeta["columns"], "direct_cost")

	query := fields{
		"filters": fields{"from_date": "2026-12-01", "to_date": "2026-12-31"},
		"select": []string{
			"month", "work_order_id.number", "work_order_id", "organization_id.name", "organization_id",
			"written_off", "consumed", "direct", "sales_cost", "consumed_cost", "direct_cost", "difference",
		},
	}
	report := callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport, query, 200)
	rows := reportItems(t, report)
	require.Len(t, rows, 2)

	// Row-level drill-down for written_off and sales_cost.
	first := rows[0]
	rowPin := fields{
		"month":           first["month"],
		"work_order_id":   first["work_order_id"],
		"organization_id": first["organization_id"],
		"currency_id":     first["currency_id"],
	}
	rowDrillRaw := callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":  query,
		"column": "written_off",
		"row":    rowPin,
	}, 200)
	rowDrill := decodeObj(rowDrillRaw)
	require.Equal(t, first["written_off"], rowDrill["total"])
	rowItems := reportItems(t, rowDrillRaw)
	require.NotEmpty(t, rowItems)
	require.NotNil(t, rowItems[0]["recorderDisplay"], "drill-down row must resolve recorder document presentation")

	// Grand-total ("ИТОГО") aggregate drill-down across all work orders for quantity and money columns.
	totalQtyRaw := callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":     query,
		"column":    "written_off",
		"row":       fields{},
		"aggregate": true,
	}, 200)
	require.Equal(t, "5", decodeObj(totalQtyRaw)["total"])
	require.NotEmpty(t, reportItems(t, totalQtyRaw))

	totalConsumed := decodeObj(callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":     query,
		"column":    "consumed",
		"row":       fields{},
		"aggregate": true,
	}, 200))
	require.Equal(t, "2", totalConsumed["total"])

	totalDirect := decodeObj(callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":     query,
		"column":    "direct",
		"row":       fields{},
		"aggregate": true,
	}, 200))
	require.Equal(t, "3", totalDirect["total"])

	totalSalesCost := decodeObj(callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":     query,
		"column":    "sales_cost",
		"row":       fields{"currency_id": first["currency_id"]},
		"aggregate": true,
	}, 200))
	require.Equal(t, "500", totalSalesCost["total"])

	totalDirectCost := decodeObj(callReport(t, f.router, accountant, http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":     query,
		"column":    "direct_cost",
		"row":       fields{"currency_id": first["currency_id"]},
		"aggregate": true,
	}, 200))
	require.Equal(t, "300", totalDirectCost["total"])

	// Unauthorized role receives localized 403 error, never raw English "insufficient permissions".
	denied := decodeObj(callReport(t, f.router, f.roleUser(t, registry.RoleManager), http.MethodPost, "/reports/"+content.WorkshopReconciliationReport+"/drilldown", fields{
		"query":     query,
		"column":    "written_off",
		"row":       fields{},
		"aggregate": true,
	}, 403))
	require.NotContains(t, fmt.Sprint(denied["message"]), "insufficient")
}

func (f *workshop) reconciliation(t *testing.T, from, to string) []map[string]any {
	t.Helper()
	return f.report(t, content.WorkshopReconciliationReport, from, to,
		"month", "status", "written_off", "consumed", "direct", "sales_cost", "consumed_cost", "direct_cost", "difference")
}

type workshopTotals struct {
	quantity, cost int64
	estimated      bool
}

// reportTotals checks that every row of the cost report of a month explains what
// is left by what was there and moved, and sums what is left.
func (f *workshop) reportTotals(t *testing.T, month time.Month) (totals workshopTotals) {
	t.Helper()
	columns := []string{"work_order_id", "line_code", "warehouse_id", "status"}
	for _, part := range _workshopParts {
		columns = append(columns, part+"_quantity", part+"_cost")
	}
	from := monthStart(month)
	rows := f.report(t, content.WorkshopCostReport, from.Format(time.DateOnly), from.AddDate(0, 1, -1).Format(time.DateOnly), columns...)
	for _, row := range rows {
		sum := func(kind string) int64 {
			values := map[string]decimal.Decimal{}
			for _, part := range _workshopParts {
				value, err := decimal.NewFromString(fmt.Sprint(row[part+"_"+kind]))
				require.NoError(t, err, "%v", row)
				require.False(t, value.IsNegative(), "%v", row)
				values[part] = value
			}
			left := values["opening"].Add(values["issue"]).Sub(values["return"]).Sub(values["consumption"])
			require.True(t, left.Equal(values["closing"]), "%s: %v", kind, row)
			return left.IntPart()
		}
		quantity, cost := sum("quantity"), sum("cost")
		require.False(t, quantity == 0 && cost != 0, "%v", row)
		totals.quantity += quantity * int64(pieces(1))
		totals.cost += cost
		totals.estimated = totals.estimated || row["status"] != "final"
	}
	return totals
}
