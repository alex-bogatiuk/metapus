// Package printforms prepares customer documents and the workshop's assignment.
package printforms

import (
	"context"
	"strconv"
	"strings"

	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	base "github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func form(name, label string) printing.PrintFormDef {
	return printing.PrintFormDef{Name: name, Label: label, Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard}
}

var (
	Full    = form("service_order", "Заказ-наряд автосервиса")
	Compact = form("service_compact", "Краткий заказ-наряд")
	Act     = form("service_act", "Акт с материалами")
	Sheet   = form("work_sheet", "Рабочий лист механика")
)

type Service struct {
	Visit func(*work_order.WorkOrder) service.Reception
}

type details struct {
	fields [][]printing.PrintHeaderField
	names  map[id.ID]string
}

func (d details) name(key id.ID) string {
	if name := d.names[key]; name != "" {
		return name
	}
	return "скрыто"
}

func (d *details) add(label, value string) {
	if value == "" {
		return
	}
	i := len(d.fields) - 1
	if i < 0 || len(d.fields[i]) == 2 {
		d.fields = append(d.fields, nil)
		i++
	}
	d.fields[i] = append(d.fields[i], printing.PrintHeaderField{Label: label, Value: value})
}

func (s Service) details(ctx context.Context, o *work_order.WorkOrder, form printing.PrintFormDef) (details, error) {
	var d details
	visit := s.Visit(o)
	if !visit.IsVisit() {
		return d, apperror.NewValidation("Укажите автомобиль или вид ремонта в приёмке")
	}
	reader, ok := readaccess.FromContext(ctx)
	if !ok {
		return d, apperror.NewForbidden("Нет доступа к справочникам автосервиса")
	}
	keys := map[string][]id.ID{}
	collect := func(entity string, key *id.ID) {
		if key != nil && !id.IsNil(*key) {
			keys[entity] = append(keys[entity], *key)
		}
	}
	collect("vehicle", visit.VehicleID)
	collect("repair_kind", visit.RepairKindID)
	if form != Compact {
		collect("employee", visit.AdvisorID)
	}
	if form == Sheet {
		collect("workshop", visit.WorkshopID)
		collect("service_bay", visit.ServiceBayID)
		for _, p := range o.Performers {
			collect("employee", p.EmployeeID)
			collect("crew", p.CrewID)
		}
		for _, w := range o.Works {
			collect("item", &w.ItemID)
		}
		for _, g := range o.Goods {
			collect("item", &g.ItemID)
		}
	}
	if form == Act || form == Sheet || form == Full {
		for _, m := range o.Materials {
			collect("item", &m.ItemID)
		}
	}
	d.names = make(map[id.ID]string)
	var plate, vin string
	for entity, ids := range keys {
		rows, err := reader.ReadIDs(ctx, entity, ids)
		if apperror.IsForbidden(err) {
			continue
		}
		if err != nil {
			return d, err
		}
		for _, row := range rows {
			d.names[row.ID], _ = row.Fields["name"].(string)
			if entity == "vehicle" {
				plate, _ = row.Fields["plate"].(string)
				vin, _ = row.Fields["vin"].(string)
			}
		}
	}
	add := func(label string, key *id.ID) {
		if key != nil {
			d.add(label, d.name(*key))
		}
	}
	add("Автомобиль", visit.VehicleID)
	d.add("Госномер", plate)
	if form != Compact {
		d.add("VIN", vin)
	}
	if visit.Mileage > 0 {
		d.add("Пробег при заезде", strconv.Itoa(visit.Mileage)+" км")
	}
	add("Вид ремонта", visit.RepairKindID)
	if form != Compact {
		add("Мастер-приёмщик", visit.AdvisorID)
	}
	if form == Sheet {
		add("Цех", visit.WorkshopID)
		add("Пост", visit.ServiceBayID)
	}
	return d, nil
}

func quantity(q types.Quantity) string {
	whole, fraction, _ := strings.Cut(q.String(), ".")
	if fraction = strings.TrimRight(fraction, "0"); fraction != "" {
		return whole + "," + fraction
	}
	return whole
}

func (s Service) Customer(form printing.PrintFormDef) func(context.Context, *work_order.WorkOrder, *security.FieldPolicy) (*printing.PrintData, error) {
	return func(ctx context.Context, o *work_order.WorkOrder, policy *security.FieldPolicy) (*printing.PrintData, error) {
		builder := base.WorkOrder
		if form == Act {
			builder = base.WorkAct
		}
		data, err := builder(ctx, o, policy)
		if err != nil {
			return nil, err
		}
		d, err := s.details(ctx, o, form)
		if err != nil {
			return nil, err
		}
		t := data.Table
		t.Title, data.FormLabel = form.Label, form.Label
		if form == Compact {
			// One row of parties, the vehicle and four customer-facing line fields.
			t.HeaderRows = append(t.HeaderRows[:1:1], d.fields...)
			t.Columns = []printing.PrintColumn{{Label: "Работа или товар"}, {Label: "Кол-во", Number: true}, {Label: "Цена", Number: true}, {Label: "Всего", Number: true}}
			for i, row := range t.Rows {
				v := row.Values
				t.Rows[i].Values = []string{v[1], v[2], v[3], v[len(v)-1]}
			}
			return data, nil
		}
		t.HeaderRows = append(t.HeaderRows, d.fields...)
		if len(o.Materials) > 0 {
			if policy != nil && (!policy.IsFieldAllowed("materials") || !policy.IsTablePartFieldAllowed("materials", "item_id") || !policy.IsTablePartFieldAllowed("materials", "quantity") || !policy.IsTablePartFieldAllowed("materials", "work_code") || !policy.IsTablePartFieldAllowed("works", "work_code")) {
				return nil, apperror.NewForbidden("Нет доступа к составу материалов заказ-наряда")
			}
			for i, w := range o.Works {
				t.Rows[i].Values[1] += " (код " + strconv.Itoa(w.WorkCode) + ")"
			}
			for _, m := range o.Materials {
				v := make([]string, len(t.Columns))
				v[1] = "Включено в работу " + strconv.Itoa(m.WorkCode) + " · " + d.name(m.ItemID)
				v[2] = quantity(m.Quantity)
				t.Rows = append(t.Rows, printing.PrintTableRow{Values: v})
			}
		}
		return data, nil
	}
}

// Workshop deliberately constructs a new table. Neither monetary fields nor
// parties, contracts and free-form customer comments enter the template.
func (s Service) Workshop(ctx context.Context, o *work_order.WorkOrder, policy *security.FieldPolicy) (*printing.PrintData, error) {
	if !o.IsPosted() || o.DeletionMark || o.Status != state.Working && o.Status != state.Completed && o.Status != state.Closed {
		return nil, apperror.NewValidation("Начните работы и проведите наряд перед печатью задания")
	}
	if policy != nil {
		for part, cols := range map[string][]string{"works": {"work_code", "item_id", "quantity"}, "materials": {"work_code", "item_id", "quantity"}, "goods": {"item_id", "quantity"}, "performers": {"work_code", "employee_id", "crew_id", "share"}} {
			if !policy.IsFieldAllowed(part) {
				return nil, apperror.NewForbidden("Нет доступа к составу задания")
			}
			for _, col := range cols {
				if !policy.IsTablePartFieldAllowed(part, col) {
					return nil, apperror.NewForbidden("Нет доступа к составу задания")
				}
			}
		}
	}
	d, err := s.details(ctx, o, Sheet)
	if err != nil {
		return nil, err
	}
	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	subtitle := "Заказ-наряд № " + o.Number
	if !o.Date.IsZero() {
		subtitle += " от " + o.Date.In(location).Format("02.01.2006")
	}
	t := &printing.PrintTable{Title: Sheet.Label, Subtitle: subtitle, HeaderRows: d.fields, Columns: []printing.PrintColumn{{Label: "Код"}, {Label: "Задание"}, {Label: "Кол-во", Number: true}, {Label: "Исполнитель и доля"}, {Label: "Отметка"}}, SignatureBlock: printing.HorizontalSignatures("Исполнитель", "Мастер-приёмщик")}
	people := map[int][]string{}
	for _, p := range o.Performers {
		key := p.EmployeeID
		if key == nil {
			key = p.CrewID
		}
		if key != nil {
			people[p.WorkCode] = append(people[p.WorkCode], d.name(*key)+" · "+quantity(p.Share)+" %")
		}
	}
	materials := map[int][]work_order.MaterialLine{}
	for _, m := range o.Materials {
		materials[m.WorkCode] = append(materials[m.WorkCode], m)
	}
	row := func(code, label string, q types.Quantity, person string) {
		t.Rows = append(t.Rows, printing.PrintTableRow{Values: []string{code, label, quantity(q), person, ""}})
	}
	for _, w := range o.Works {
		code := strconv.Itoa(w.WorkCode)
		row(code, d.name(w.ItemID), w.Quantity, strings.Join(people[w.WorkCode], ", "))
		for _, m := range materials[w.WorkCode] {
			row(code, "Материал · "+d.name(m.ItemID), m.Quantity, "")
		}
	}
	for _, g := range o.Goods {
		row("", "Товар · "+d.name(g.ItemID), g.Quantity, "")
	}
	return &printing.PrintData{FormLabel: Sheet.Label, Table: t}, nil
}
