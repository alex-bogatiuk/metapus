// Package work_order manages a service job independently of the trade in goods.
package work_order

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "work_order", Name: "WorkOrder", Route: "work-order", Table: "doc_work_orders",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{"organization": "organization_id"},
	Number: entity.NumberRule{Prefix: "ЗН"},
	// Only a closed work order moves goods: one that is opened in a month and
	// closed in the next leaves the closing of the first in force.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy, Statuses: []string{string(state.Closed)}},
	Parts:    []entity.Part{{Key: "works", Field: "works"}, {Key: "goods", Field: "goods"}, {Key: "materials", Field: "materials"}, {Key: "performers", Field: "performers"}},
	Statuses: entity.StatusModel{
		Column: "status", Initial: string(state.Draft), Values: state.Values,
		Transitions: []entity.StatusTransition{
			{From: []string{"draft", "completed"}, To: "in_progress"},
			{From: []string{"in_progress"}, To: "completed"},
			{From: []string{"completed"}, To: "closed"},
			{From: []string{"draft", "in_progress", "completed"}, To: "cancelled"},
			{From: []string{"closed", "cancelled"}, To: "in_progress", Permission: "reopen", Label: "Возобновление заказ-наряда"},
		},
	},
}

// UseQuotedTerms marks server-created lines whose hours and unit come from
// an accepted estimate: all of a new order, those added to a stored one. HTTP input cannot set this flag.
func (e *WorkOrder) UseQuotedTerms() { e.quoted = true }

type WorkOrder struct {
	quoted   bool
	consumed []work_in_progress.Movement
	entity.Document
	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	PayerID        *id.ID `db:"payer_id" json:"payerId,omitempty" meta:"label:Плательщик,ref:counterparty"`
	ContractID     *id.ID `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CustomerID     id.ID  `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" binding:"required"`
	WarehouseID    *id.ID `db:"warehouse_id" json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	CurrencyID     id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	PriceTypeID    *id.ID `db:"price_type_id" json:"priceTypeId,omitempty" meta:"label:Вид цен,ref:price_type"`
	// VATMode says whether the lines' amounts include VAT; empty takes the
	// default of the organization.
	VATMode vat.Mode `db:"vat_mode" json:"vatMode" meta:"label:НДС"`

	// CostCurrencyID is fixed on closing when materials leave the warehouse.
	CostCurrencyID *id.ID       `db:"cost_currency_id" json:"costCurrencyId,omitempty" meta:"label:Валюта учёта материалов,ref:currency,readOnly:true,copy:false"`
	ResponsibleID  *id.ID       `db:"responsible_id" json:"responsibleId,omitempty" meta:"label:Ответственный,ref:employee,copy:false"`
	StateID        *id.ID       `db:"state_id" json:"stateId,omitempty" meta:"label:Состояние,ref:work_order_state,copy:false"`
	Status         state.Status `db:"status" json:"status" meta:"label:Этап,readOnly:true,copy:false"`
	// WorkshopStock is set when the work begins with the option of the workshop: the
	// goods and materials are issued to it before the work order is closed
	// (package workshop). It stays until the work order is a draft again.
	WorkshopStock bool       `db:"workshop_stock" json:"workshopStock" meta:"label:Цеховой учёт,readOnly:true,copy:false,option:workshop_stock"`
	StartedAt     *time.Time `db:"started_at" json:"startedAt,omitempty" meta:"label:Начало работ,readOnly:true,copy:false"`
	CompletedAt   *time.Time `db:"completed_at" json:"completedAt,omitempty" meta:"label:Выполнение,readOnly:true,copy:false"`
	ClosedAt      *time.Time `db:"closed_at" json:"closedAt,omitempty" meta:"label:Закрытие,readOnly:true,copy:false"`
	// SupplyOrderID is the customer order whose goods the closed work order
	// has consumed: its lines say how much of them (OrderLine, Supplied, Reserve).
	SupplyOrderID  *id.ID           `db:"supply_order_id" json:"supplyOrderId,omitempty" meta:"label:Обеспечен заказом,ref:customer_order,readOnly:true,copy:false"`
	AppliedAdvance types.MinorUnits `db:"applied_advance" json:"appliedAdvance" meta:"label:Зачтено аванса,readOnly:true,copy:false"`
	TotalAmount    types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:К оплате,readOnly:true"`
	Works          []WorkLine       `db:"-" json:"works" meta:"label:Работы и услуги"`
	Goods          []GoodsLine      `db:"-" json:"goods" meta:"label:Товары"`
	Materials      []MaterialLine   `db:"-" json:"materials" meta:"label:Включённые материалы"`
	Performers     []PerformerLine  `db:"-" json:"performers" meta:"label:Исполнители,copy:false"`
}

type WorkLine struct {
	LineID      id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo      int              `db:"line_no" json:"lineNo" meta:"label:№"`
	WorkCode    int              `db:"work_code" json:"workCode" meta:"label:Код работы,total:false"`
	ItemID      id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	Quantity    types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество,default:1"`
	ItemKind    item.Kind        `db:"item_kind" json:"itemKind" meta:"label:Вид,readOnly:true,copy:false"`
	TimeNorm    types.Quantity   `db:"time_norm" json:"timeNorm" meta:"label:Норма (ч),readOnly:true,copy:false,total:false"`
	Coefficient types.Quantity   `db:"coefficient" json:"coefficient" meta:"label:Коэффициент,readOnly:true,copy:false,total:false"`
	Tariff      types.MinorUnits `db:"tariff" json:"tariff" meta:"label:Тариф за час,total:false,clearOn:itemId"`
	Unit        string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true,copy:false"`
	Price       types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId"`
	Amount      types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	VATRateID   *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount   types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total       types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
}

// StockLine is a line of goods or materials, which the warehouse gives alike.
//
// OrderLine, Supplied and Reserve are what closing the work order takes from
// the customer order that supplies it (package work_supply): Supplied of the
// quantity closes what the order's line OrderLine awaits, Reserve of that
// comes from the order's reserve, and the rest from the free stock. A work
// order that is not closed has taken nothing.
type StockLine struct {
	ItemID            id.ID
	CharacteristicID  *id.ID
	SeriesID          *id.ID
	Quantity          types.Quantity
	BinID             *id.ID
	Code              *int
	OrderLine         **int
	Supplied, Reserve *types.Quantity
}

// StockLines are the lines of goods, then those of materials.
func (e *WorkOrder) StockLines() []StockLine {
	lines := make([]StockLine, 0, len(e.Goods)+len(e.Materials))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines = append(lines, StockLine{l.ItemID, l.CharacteristicID, l.SeriesID, l.Quantity, l.BinID, &l.Code, &l.OrderLine, &l.Supplied, &l.Reserve})
	}
	for i := range e.Materials {
		l := &e.Materials[i]
		lines = append(lines, StockLine{l.ItemID, l.CharacteristicID, l.SeriesID, l.Quantity, l.BinID, &l.Code, &l.OrderLine, &l.Supplied, &l.Reserve})
	}
	return lines
}

// AnalyticsLines exposes goods and included material lines for characteristic
// and series validation. In direct mode (WorkshopStock == false), closing the
// work order expenses stock directly, so series are required on close.
func (e *WorkOrder) AnalyticsLines() []analytics.Line {
	requireSeries := !e.WorkshopStock && e.Status == state.Closed
	lines := make([]analytics.Line, 0, len(e.Goods)+len(e.Materials))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines = append(lines, analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  requireSeries,
			CheckSerialQty: true,
		})
	}
	for i := range e.Materials {
		l := &e.Materials[i]
		lines = append(lines, analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  requireSeries,
			CheckSerialQty: true,
		})
	}
	return lines
}

type GoodsLine struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo" meta:"label:№"`
	// Code names the line for the order that supplies it for as long as the
	// line exists; goods and materials share the tenant's sequence.
	Code             int              `db:"code" json:"code" meta:"label:Код строки,readOnly:true,total:false,copy:false"`
	ItemID           id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID           `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID           `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string           `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество,default:1"`
	Unit             string           `db:"unit" json:"unit" meta:"label:Ед.,readOnly:true,copy:false"`
	Price            types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId"`
	Amount           types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
	VATRateID        *id.ID           `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate,clearOn:itemId"`
	VATAmount        types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:Сумма НДС,readOnly:true"`
	Total            types.MinorUnits `db:"total" json:"total" meta:"label:Всего,readOnly:true"`
	BinID            *id.ID           `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	// See StockLine.
	OrderLine *int           `db:"order_line" json:"orderLine,omitempty" meta:"label:Строка заказа,readOnly:true,total:false,copy:false"`
	Supplied  types.Quantity `db:"supplied" json:"supplied" meta:"label:По заказу,readOnly:true,copy:false"`
	Reserve   types.Quantity `db:"reserve" json:"reserve" meta:"label:Из резерва,readOnly:true,copy:false"`
}

type MaterialLine struct {
	LineID           id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int            `db:"line_no" json:"lineNo" meta:"label:№"`
	Code             int            `db:"code" json:"code" meta:"label:Код строки,readOnly:true,total:false,copy:false"` // as GoodsLine.Code
	WorkCode         int            `db:"work_code" json:"workCode" meta:"label:Код работы,total:false"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество,default:1"`
	BinID            *id.ID         `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	// See StockLine.
	OrderLine *int           `db:"order_line" json:"orderLine,omitempty" meta:"label:Строка заказа,readOnly:true,total:false,copy:false"`
	Supplied  types.Quantity `db:"supplied" json:"supplied" meta:"label:По заказу,readOnly:true,copy:false"`
	Reserve   types.Quantity `db:"reserve" json:"reserve" meta:"label:Из резерва,readOnly:true,copy:false"`
}

type PerformerLine struct {
	LineID     id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo     int            `db:"line_no" json:"lineNo" meta:"label:№"`
	WorkCode   int            `db:"work_code" json:"workCode" meta:"label:Код работы,total:false"`
	EmployeeID *id.ID         `db:"employee_id" json:"employeeId,omitempty" meta:"label:Сотрудник,ref:employee"`
	CrewID     *id.ID         `db:"crew_id" json:"crewId,omitempty" meta:"label:Бригада,ref:crew"`
	Share      types.Quantity `db:"share" json:"share" meta:"label:Доля (%),default:100,total:false"`
}

func (e *WorkOrder) Warehouse() id.ID {
	if e.WarehouseID == nil {
		return id.Nil()
	}
	return *e.WarehouseID
}

func (WorkOrder) EntityDefinition() entity.Definition { return Definition }

func (e *WorkOrder) GetDocumentType() string { return Definition.Name }

func (e *WorkOrder) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// EffectivePayerID returns the customer when a separate payer is absent.
func (e *WorkOrder) EffectivePayerID() id.ID {
	if e.PayerID == nil || id.IsNil(*e.PayerID) {
		return e.CustomerID
	}
	return *e.PayerID
}

// SettlementParties returns the references used to validate settlements.
func (e *WorkOrder) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{
		OrganizationID: e.OrganizationID, PayerID: e.PayerID, ContractID: e.ContractID,
		CounterpartyID: e.EffectivePayerID(), CurrencyID: e.CurrencyID, ContractKind: settlement_parties.Sale,
	}
}

// SetOrganizationID assigns the default organization by value.
func (e *WorkOrder) SetOrganizationID(organization id.ID) {
	e.OrganizationID = &organization
}

// WorkCode is local to this order. A line keeps its code when moved. Codes
// supplied for a copy are valid in its new scope, without the old line IDs.
func (e *WorkOrder) assignCodes(stored *WorkOrder) error {
	previous := make(map[id.ID]int)
	used := make(map[int]bool, len(e.Works))
	if stored != nil {
		for _, w := range stored.Works {
			previous[w.LineID] = w.WorkCode
			used[w.WorkCode] = true
		}
	}
	for i := range e.Works {
		w := &e.Works[i]
		if old, ok := previous[w.LineID]; ok {
			if w.WorkCode != 0 && w.WorkCode != old {
				return apperror.NewValidation("Код сохранённой работы менять нельзя")
			}
			w.WorkCode = old
		} else if used[w.WorkCode] {
			return apperror.NewValidation("Код работы уже занят")
		}
		if w.WorkCode != 0 {
			used[w.WorkCode] = true
		}
	}
	next := 1
	for i := range e.Works {
		if e.Works[i].WorkCode == 0 {
			for used[next] {
				next++
			}
			e.Works[i].WorkCode = next
			next++
		}
	}
	if len(e.Works) == 1 {
		for i := range e.Materials {
			if e.Materials[i].WorkCode == 0 {
				e.Materials[i].WorkCode = e.Works[0].WorkCode
			}
		}
		for i := range e.Performers {
			if e.Performers[i].WorkCode == 0 {
				e.Performers[i].WorkCode = e.Works[0].WorkCode
			}
		}
	}
	return nil
}

func (e *WorkOrder) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateReferences(e.OrganizationID, e.PayerID, e.ContractID); err != nil {
		return err
	}
	if id.IsNil(e.CustomerID) || id.IsNil(e.CurrencyID) {
		return apperror.NewValidation("Укажите заказчика и валюту")
	}
	if e.Status != state.Draft && e.Status != state.Cancelled && len(e.Works) == 0 {
		return apperror.NewValidation("Добавьте работу или услугу")
	}
	if len(e.Goods)+len(e.Materials) > 0 && id.IsNil(e.Warehouse()) {
		return apperror.NewValidation("Для товаров и материалов укажите склад").WithDetail("field", "warehouseId")
	}
	if e.AppliedAdvance < 0 || e.AppliedAdvance > e.TotalAmount || e.Status != state.Closed && e.AppliedAdvance != 0 {
		return apperror.NewValidation("Проверьте сумму зачтённого аванса")
	}
	shares := make(map[int]types.Quantity, len(e.Works))
	for _, line := range e.Works {
		if _, ok := shares[line.WorkCode]; ok || line.WorkCode <= 0 || line.WorkCode > math.MaxInt32 {
			return apperror.NewValidation("Укажите для каждой работы уникальный код от 1 до 2147483647").WithDetail("field", "works.workCode")
		}
		if !line.Quantity.IsPositive() || line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Работа %d: проверьте количество, цену и сумму", line.WorkCode))
		}
		shares[line.WorkCode] = 0
	}
	for _, line := range e.Goods {
		if !line.Quantity.IsPositive() || line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation("Проверьте количество, цену и сумму товара")
		}
	}
	for _, m := range e.Materials {
		if _, ok := shares[m.WorkCode]; !ok {
			return apperror.NewValidation("Для материала укажите код работы из этого наряда")
		}
		if !m.Quantity.IsPositive() {
			return apperror.NewValidation("Количество материала должно быть больше нуля")
		}
	}
	const full = types.Quantity(100 * types.QuantityScale)
	type performer struct {
		work   int
		person id.ID
		crew   bool
	}
	seen := map[performer]bool{}
	for _, p := range e.Performers {
		if _, ok := shares[p.WorkCode]; !ok {
			return apperror.NewValidation("Для исполнителя укажите код работы из этого наряда")
		}
		if (p.EmployeeID == nil) == (p.CrewID == nil) {
			return apperror.NewValidation("В строке исполнителя выберите одного сотрудника или одну бригаду")
		}
		k := performer{work: p.WorkCode, crew: p.CrewID != nil}
		if k.crew {
			k.person = *p.CrewID
		} else {
			k.person = *p.EmployeeID
		}
		if id.IsNil(k.person) || seen[k] {
			return apperror.NewValidation("Укажите исполнителя один раз для каждой работы")
		}
		seen[k] = true
		if p.Share <= 0 || p.Share > full || shares[p.WorkCode] > full-p.Share {
			return apperror.NewValidation(fmt.Sprintf("Работа %d: доли должны быть положительными и в сумме не превышать 100%%", p.WorkCode))
		}
		shares[p.WorkCode] += p.Share
	}
	if e.Status == state.Completed || e.Status == state.Closed {
		for _, w := range e.Works {
			if shares[w.WorkCode] != full {
				return apperror.NewValidation(fmt.Sprintf("Работа %d: распределите между исполнителями ровно 100%%", w.WorkCode)).WithDetail("field", "performers.share")
			}
		}
	}
	return nil
}

func (e *WorkOrder) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	return e.Validate(ctx)
}

func (e *WorkOrder) CanUnpost(context.Context) error {
	if e.Status == state.Closed {
		return apperror.NewValidation("Для отмены закрытия возобновите заказ-наряд и перепроведите его")
	}
	return nil
}
