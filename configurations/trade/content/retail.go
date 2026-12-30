package content

import (
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/employee"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_barcode"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/pos_register"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/vat_rate"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/pos_cash_operation"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_shift"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/retail_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Retail is the functional option «Розничные продажи».
var Retail = registry.NewOption(pos_register.Option, "Розничные продажи", registry.OptionCanDisable(retail_repo.CanDisable))

// RetailPOS is the key of the cashier workplace processing (РМК).
const RetailPOS = "retail_pos"

func registerRetail(reg *registry.Registry, priceTypes price_type.Reader, pricer func() pricing.LinePricer, binsEnabled bins.Enabled, analyticsOpts analyticsOptions) {
	registry.DeclareOption(reg, Retail)
	hold := registry.HoldOption(reg, Retail)
	enabled := func(ctx context.Context) (bool, error) {
		txm, err := tenant.GetTxManager(ctx)
		if err != nil {
			return false, err
		}
		var on bool
		err = txm.RunInTransaction(ctx, func(ctx context.Context) error {
			var e error
			on, e = hold(ctx)
			return e
		})
		return on, err
	}

	metadata.RegisterEnum[retail.ShiftStatus]([]metadata.EnumValue{
		{Value: string(retail.ShiftOpen), Label: "Открыта"},
		{Value: string(retail.ShiftClosed), Label: "Закрыта"},
	})
	metadata.RegisterEnum[retail.ReceiptOperation]([]metadata.EnumValue{
		{Value: string(retail.OperationSale), Label: "Продажа"},
		{Value: string(retail.OperationReturn), Label: "Возврат"},
		{Value: string(retail.OperationWorkOrderPayment), Label: "Оплата заказ-наряда"},
		{Value: string(retail.OperationWorkOrderRefund), Label: "Возврат по заказ-наряду"},
	})
	metadata.RegisterEnum[retail.PaymentMethod]([]metadata.EnumValue{
		{Value: string(retail.PaymentCash), Label: "Наличные"},
		{Value: string(retail.PaymentCard), Label: "Карта"},
		{Value: string(retail.PaymentSBP), Label: "СБП"},
	})
	metadata.RegisterEnum[retail.CashOperationKind]([]metadata.EnumValue{
		{Value: string(retail.CashDeposit), Label: "Внесение наличных"},
		{Value: string(retail.CashWithdrawal), Label: "Выемка наличных"},
	})

	reg.RegisterCatalog(registry.Catalog[pos_register.PosRegister](registry.Presentation{
		Singular: "Касса ККМ", Plural: "Кассы ККМ", NewLabel: "Новая касса ККМ", Genitive: "кассу ККМ",
		GenitivePlural: "касс ККМ",
		Description:    "Розничные кассы ККМ организаций: валюта, склад, основная касса для инкассации и вид розничных цен.",
	}).Option(Retail).Configure(func(s *domain.CatalogService[*pos_register.PosRegister]) {
		s.Hooks().OnBeforeCreate(func(ctx context.Context, p *pos_register.PosRegister) error {
			if err := checkConnection(ctx, p); err != nil {
				return err
			}
			return retail.CheckPosRegister(ctx, retail_repo.Reader{}, p)
		})
		s.Hooks().OnBeforeUpdate(payments.BeforeUpdate(s.GetByID))
		s.Hooks().OnBeforeUpdate((retail_repo.Reader{}).ProtectRegister)
		s.Hooks().On(domain.TransactionSetDeletionMark, (retail_repo.Reader{}).ProtectRegister)
		s.Hooks().OnBeforeUpdate(func(ctx context.Context, p *pos_register.PosRegister) error {
			if err := checkConnection(ctx, p); err != nil {
				return err
			}
			return retail.CheckPosRegister(ctx, retail_repo.Reader{}, p)
		})
	}))

	shifts := registry.Document[retail_shift.RetailShift](registry.Presentation{
		Singular: "Кассовая смена", Plural: "Кассовые смены", NewLabel: "Новая кассовая смена", Genitive: "кассовую смену",
		GenitivePlural: "кассовых смен",
		Description:    "Смена по кассе ККМ: открытие, учёт чеков и наличных, закрытие со сверкой по способам оплаты.",
	}).Option(Retail).
		Print(printforms.RetailShift, printforms.RetailShiftForm).
		Configure(func(s *domain.BaseDocumentService[*retail_shift.RetailShift]) {
			s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc *retail_shift.RetailShift) error {
				if err := retail_shift.PrepareCreate(ctx, retail_repo.Reader{}, enabled, doc, time.Now()); err != nil {
					return err
				}
				c, err := (retail_repo.Reader{}).Connection(ctx, doc.PosRegisterID)
				if err == nil && c.Enabled() && doc.CashierID == nil {
					return apperror.NewValidation("Для подключённой кассы укажите кассира")
				}
				return err
			})
			s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc *retail_shift.RetailShift) error {
				stored, err := s.GetByIDForUpdate(ctx, doc.ID)
				if err != nil {
					return err
				}
				if err := (retail_repo.Reader{}).GuardShift(ctx, doc.ID); err != nil {
					return err
				}
				return retail_shift.PrepareUpdate(ctx, retail_repo.Reader{}, enabled, doc, stored, time.Now())
			})
			s.GetHooks().On(domain.TransactionUnpost, func(ctx context.Context, doc *retail_shift.RetailShift) error {
				c, err := (retail_repo.Reader{}).Connection(ctx, doc.PosRegisterID)
				if err == nil && c.Enabled() {
					return apperror.NewValidation("Проведение смены подключённой кассы отменить нельзя")
				}
				return err
			})
			s.GetHooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, doc *retail_shift.RetailShift) error {
				return retail_shift.GuardDelete(ctx, retail_repo.Reader{}, doc)
			})
			s.GetHooks().On(domain.TransactionClearDeletionMark, func(ctx context.Context, doc *retail_shift.RetailShift) error {
				return retail_shift.GuardRestore(ctx, retail_repo.Reader{}, doc)
			})
		})
	reg.RegisterDocument(shifts)

	receiptHeader := func(r *retail_receipt.RetailReceipt) *customer_order.CustomerOrder {
		return &customer_order.CustomerOrder{
			Document:       r.Document,
			OrganizationID: r.OrganizationID,
			CustomerID:     r.CustomerID,
			ContractID:     r.ContractID,
			WarehouseID:    r.WarehouseID,
			CurrencyID:     r.CurrencyID,
			VATMode:        r.VATMode,
		}
	}
	receipts := registry.Document[retail_receipt.RetailReceipt](registry.Presentation{
		Singular: "Чек ККМ", Plural: "Чеки ККМ", NewLabel: "Новый чек ККМ", Genitive: "чек ККМ",
		GenitivePlural: "чеков ККМ",
		Description:    "Розничная продажа, возврат, а также оплата и возврат по заказ-наряду без повторной реализации.",
	}).Option(Retail).
		PickColumns("goods", item.Definition.Key, SalePickColumns(priceTypes, pricer, retail_receipt.Definition.Key, "goods", receiptHeader)).
		Print(printforms.RetailReceipt, printforms.RetailReceiptForm).
		Configure(func(s *domain.BaseDocumentService[*retail_receipt.RetailReceipt]) {
			s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc *retail_receipt.RetailReceipt) error {
				if err := retail_receipt.Prepare(ctx, retail_repo.Reader{}, item_repo.Reader{}, enabled, doc, nil); err != nil {
					return err
				}
				return guardFiscal(ctx, doc)
			})
			s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc *retail_receipt.RetailReceipt) error {
				stored, err := s.GetByIDForUpdate(ctx, doc.ID)
				if err != nil {
					return err
				}
				if err := guardFiscal(ctx, stored); err != nil {
					return err
				}
				if err := retail_receipt.Prepare(ctx, retail_repo.Reader{}, item_repo.Reader{}, enabled, doc, stored); err != nil {
					return err
				}
				return guardFiscal(ctx, doc)
			})
			configureVAT(s)
			configureBins(s, storage_bin_repo.StoredIn("doc_retail_receipts__goods", "bin_id"), binsEnabled)
			configureAnalytics(s, analytics_repo.StoredIn("doc_retail_receipts__goods", true, true), analyticsOpts)
			guard := func(ctx context.Context, doc *retail_receipt.RetailReceipt) error {
				if err := guardFiscal(ctx, doc); err != nil {
					return err
				}
				return retail_receipt.GuardShiftAndReturns(ctx, retail_repo.Reader{}, doc)
			}
			s.GetHooks().On(domain.TransactionUnpost, guard)
			s.GetHooks().On(domain.TransactionSetDeletionMark, guard)
		})
	reg.RegisterDocument(retailReceiptRegistration{receipts})

	cashOps := registry.Document[pos_cash_operation.PosCashOperation](registry.Presentation{
		Singular: "Операция по кассе ККМ", Plural: "Операции по кассам ККМ", NewLabel: "Новая операция по кассе ККМ", Genitive: "операцию по кассе ККМ",
		GenitivePlural: "операций по кассам ККМ",
		Description:    "Внесение размена и выемка (инкассация) наличных по кассе ККМ в открытой смене.",
	}).Option(Retail).Configure(func(s *domain.BaseDocumentService[*pos_cash_operation.PosCashOperation]) {
		s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc *pos_cash_operation.PosCashOperation) error {
			return pos_cash_operation.Prepare(ctx, retail_repo.Reader{}, enabled, doc, nil)
		})
		s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc *pos_cash_operation.PosCashOperation) error {
			stored, err := s.GetByIDForUpdate(ctx, doc.ID)
			if err != nil {
				return err
			}
			return pos_cash_operation.Prepare(ctx, retail_repo.Reader{}, enabled, doc, stored)
		})
		guard := func(ctx context.Context, doc *pos_cash_operation.PosCashOperation) error {
			return pos_cash_operation.GuardShiftOpen(ctx, retail_repo.Reader{}, doc)
		}
		s.GetHooks().On(domain.TransactionUnpost, guard)
		s.GetHooks().On(domain.TransactionSetDeletionMark, guard)
	})
	reg.RegisterDocument(posCashOpRegistration{cashOps})

	// Basis entry: pay a work order via KKM receipt without duplicating realization.
	reg.RegisterBasis(registry.Basis("Чек оплаты (ККМ)", retail_receipt.FromWorkOrder(enabled, retail_repo.Reader{}, false)))

	reg.RegisterDatasetExecutor(RetailSalesReport, retail_repo.SalesReport{Enabled: enabled})

	posDesk := retailPOSDesk{
		enabled:  enabled,
		shifts:   shifts,
		receipts: receipts,
		cashOps:  cashOps,
		pricer:   pricer,
	}
	reg.RegisterProcessing(registry.Processing[retailPOSParams]{
		Key: RetailPOS, Label: "Рабочее место кассира", Subsystem: "Продажи", Option: Retail.Key(),
		Description: "Кассовые смены, розничные продажи и возвраты, расчёты по нарядам, эквайринг и сверка фискальных чеков.",
		Commands: []processing.Command[retailPOSParams]{
			{Key: "state", Label: "Загрузить состояние кассы", Preview: posDesk.state},
			{Key: "open_shift", Label: "Открыть смену", Run: posDesk.openShift},
			{Key: "close_shift", Label: "Закрыть смену", Run: posDesk.closeShift},
			{Key: "checkout", Label: "Пробить чек", Run: posDesk.checkout, Recheck: posDesk.recheck},
			{Key: "dispatch", Label: "Выполнить этап расчёта", Validate: validateDispatch, Background: posDesk.dispatch, Mode: operation.External, QueueKey: func(_ context.Context, p retailPOSParams) string {
				if p.ReceiptID == nil {
					return RetailPOS
				}
				return p.ReceiptID.String()
			}},
			{Key: "finish", Label: "Завершить расчёт", Run: posDesk.finish},
			{Key: "reconcile", Label: "История сверки", Restricted: true, Preview: posDesk.history},
			{Key: "outside", Label: "Чек пробит вне системы", Restricted: true, Sensitive: true, Run: posDesk.external, Recheck: posDesk.recheck},
			{Key: "cash_op", Label: "Операция с наличными", Run: posDesk.cashOp},
		},
	})

	retailDocs := []entity.Definition{retail_shift.Definition, retail_receipt.Definition, pos_cash_operation.Definition}
	registry.DeclareRole(reg, registry.Role{
		Code: RoleCashier,
		Grants: slices.Concat(
			allow(_read, pos_register.Definition, item.Definition, item_characteristic.Definition, item_series.Definition, item_barcode.Definition, warehouse.Definition, storage_bin.Definition, price_type.Definition, vat_rate.Definition, employee.Definition),
			allow(_process, retailDocs...),
			readRegisters(funds.Register, stock.Register, sales.Register),
			readReports(RetailSalesReport, FundsReport),
			[]string{"processing:" + RetailPOS + ":run", "processing:" + SeriesTrace + ":run"},
		),
	})
	registry.DeclareRole(reg, registry.Role{
		Code: registry.RoleManager,
		Grants: slices.Concat(
			allow(_edit, pos_register.Definition),
			allow(_full, retailDocs...),
			readRegisters(funds.Register),
			readReports(RetailSalesReport, FundsReport),
			[]string{"processing:" + RetailPOS + ":run", "processing:retail_pos:reconcile", "processing:retail_pos:outside"},
		),
	})
	registry.DeclareRole(reg, registry.Role{
		Code: registry.RoleAccountant,
		Grants: slices.Concat(
			allow(_edit, pos_register.Definition),
			allow(_full, retailDocs...),
			readReports(RetailSalesReport, FundsReport),
			[]string{"processing:" + RetailPOS + ":run", "processing:retail_pos:reconcile", "processing:retail_pos:outside"},
		),
	})
}

type retailReceiptRegistration struct {
	*registry.AutoDocument[retail_receipt.RetailReceipt, *retail_receipt.RetailReceipt]
}

func (retailReceiptRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"warehouse_id"}, "item_id": {"goods.item_id"},
		"characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity"}, "customer_order_id": {}, "work_order_id": {"work_order_id"}, "work_code": {},
		"bin_id": {"goods.bin_id"}, "customer_id": {"customer_id"}, "counterparty_id": {"customer_id"},
		"contract_id": {"contract_id"}, "currency_id": {"currency_id"}, "account": {"pos_register_id"},
		"amount": {"total_amount", "cash_amount", "payments.amount"}, "kind": {"settlement_kind"},
		"settlement_document": {"work_order_id"}, "source_document": {"original_receipt_id"},
		"revenue": {"goods.amount", "goods.vat_amount", "goods.total"}, "vat_amount": {"goods.vat_amount"}, "cost": {},
	}
}

var _ registry.MovementSourceProvider = retailReceiptRegistration{}

type posCashOpRegistration struct {
	*registry.AutoDocument[pos_cash_operation.PosCashOperation, *pos_cash_operation.PosCashOperation]
}

func (posCashOpRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"},
		"account":         {"pos_register_id", "cash_desk_id"},
		"currency_id":     {"currency_id"},
		"amount":          {"amount"},
	}
}

var _ registry.MovementSourceProvider = posCashOpRegistration{}

func retailSalesReport() *schema.Dataset {
	access := func(fields ...string) []schema.FieldAccess {
		return []schema.FieldAccess{{Entity: "retail_shift", Fields: fields}}
	}
	ref := func(name, label, target string, fields ...string) schema.Field {
		return schema.Field{Name: name, Label: label, Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: target, Access: access(fields...), Sortable: true}
	}
	amount := func(name, label string, fields ...string) schema.Field {
		return schema.Field{
			Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeMoney, Agg: schema.AggSum, Sortable: true, Access: access(fields...),
			Money: &contract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency", DecimalPlaces: "currency_decimal_places"},
		}
	}
	return &schema.Dataset{
		Key: RetailSalesReport, ExecutorKey: RetailSalesReport, Name: "Отчёт о розничных продажах", Permission: "report:" + RetailSalesReport + ":read",
		Sources: []schema.Source{{
			Key: "retail_shift", Entity: "retail_shift", Alias: "d",
			Relations: []schema.SourceRelation{{Entity: "currency", Alias: "cur", Column: "currency_id", Required: true}},
		}},
		ImplicitAccess: []schema.FieldAccess{
			{Entity: "retail_shift", Fields: []string{"deletion_mark", "currency_id", "status"}},
			{Entity: "currency", Fields: []string{"iso_code", "decimal_places"}},
		},
		Fields: []schema.Field{
			{Name: "fiscal_count", Label: "Зарегистрировано чеков", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: access("receipt_count")},
			{Name: "pending_count", Label: "Незавершённые расчёты", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: access("receipt_count")},
			amount("confirmed_card", "Карта по подтверждениям", "total_card"),
			ref("shift_id", "Кассовая смена", "retail_shift", "id", "number"),
			{Name: "date", Label: "Дата смены", Kind: schema.FieldDimension, Type: schema.TypeDate, Access: access("date"), Sortable: true},
			{Name: "opened_at", Label: "Открыта", Kind: schema.FieldDimension, Type: schema.TypeDate, Access: access("opened_at"), Sortable: true, Hidden: true},
			{Name: "closed_at", Label: "Закрыта", Kind: schema.FieldDimension, Type: schema.TypeDate, Access: access("closed_at"), Sortable: true, Hidden: true},
			{Name: "status", Label: "Состояние", Kind: schema.FieldDimension, Type: schema.TypeString, Access: access("status"), Sortable: true},
			ref("organization_id", "Организация", "organization", "organization_id"),
			ref("pos_register_id", "Касса ККМ", "pos_register", "pos_register_id"),
			ref("cashier_id", "Кассир", "employee", "cashier_id"),
			{Name: "currency_id", Label: "Валюта документа", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "currency", Access: access("currency_id"), Hidden: true},
			{Name: "currency", Label: "Валюта", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: access("currency_id")},
			{Name: "currency_decimal_places", Label: "Точность валюты", Kind: schema.FieldDimension, Type: schema.TypeInteger, Access: access("currency_id"), Hidden: true},
			{Name: "receipt_count", Label: "Чеков", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Access: access("receipt_count"), Sortable: true},
			amount("sales_cash", "Продажи наличные", "sales_cash"),
			amount("sales_card", "Продажи карта", "sales_card"),
			amount("sales_sbp", "Продажи СБП", "sales_sbp"),
			amount("returns_cash", "Возвраты наличные", "returns_cash"),
			amount("returns_card", "Возвраты карта", "returns_card"),
			amount("returns_sbp", "Возвраты СБП", "returns_sbp"),
			amount("work_order_cash", "Оплата нарядов наличные", "work_order_cash"),
			amount("work_order_card", "Оплата нарядов карта", "work_order_card"),
			amount("work_order_sbp", "Оплата нарядов СБП", "work_order_sbp"),
			amount("work_order_refund_cash", "Возврат нарядов наличные", "work_order_refund_cash"),
			amount("work_order_refund_card", "Возврат нарядов карта", "work_order_refund_card"),
			amount("work_order_refund_sbp", "Возврат нарядов СБП", "work_order_refund_sbp"),
			amount("total_cash", "Итого наличные", "total_cash"),
			amount("total_card", "Итого карта", "total_card"),
			amount("total_sbp", "Итого СБП", "total_sbp"),
			amount("total_amount", "Итого за смену", "total_amount"),
			amount("cash_in", "Внесения", "cash_in"),
			amount("cash_out", "Выемки", "cash_out"),
			amount("opening_cash", "Наличные на начало", "opening_cash"),
			amount("closing_cash", "Наличные на конец", "closing_cash"),
		},
		DefaultSort: &schema.SortDef{Column: "date", Direction: "desc"}, ExportFormats: []string{"csv", "xlsx"},
	}
}

// retailPOSParams are the input parameters for the RetailPOS processing commands.
type retailPOSParams struct {
	IntentID          *id.ID                   `json:"intentId,omitempty" meta:"label:Идентификатор расчёта,type:id"`
	ReceiptID         *id.ID                   `json:"receiptId,omitempty" meta:"label:Чек,ref:retail_receipt"`
	Revision          int64                    `json:"revision,omitempty" meta:"label:Версия расчёта"`
	Step              string                   `json:"step,omitempty" meta:"label:Этап расчёта"`
	Reference         string                   `json:"reference,omitempty" meta:"label:Идентификатор провайдера" binding:"omitempty,max=64"`
	Reason            string                   `json:"reason,omitempty" meta:"label:Основание сверки"`
	Drive             string                   `json:"drive,omitempty" meta:"label:ФН"`
	FD                string                   `json:"fd,omitempty" meta:"label:ФД"`
	Sign              string                   `json:"sign,omitempty" meta:"label:ФП"`
	Device            string                   `json:"device,omitempty" meta:"label:ККТ"`
	FiscalDate        string                   `json:"fiscalDate,omitempty" meta:"label:Дата регистрации"`
	PosRegisterID     *id.ID                   `json:"posRegisterId,omitempty" meta:"label:Касса ККМ,ref:pos_register"`
	ShiftID           *id.ID                   `json:"shiftId,omitempty" meta:"label:Кассовая смена,ref:retail_shift"`
	CashierID         *id.ID                   `json:"cashierId,omitempty" meta:"label:Кассир,ref:employee"`
	Operation         retail.ReceiptOperation  `json:"operation,omitempty" meta:"label:Вид операции"`
	CashOperation     retail.CashOperationKind `json:"cashOperation,omitempty" meta:"label:Кассовая операция"`
	CustomerID        *id.ID                   `json:"customerId,omitempty" meta:"label:Покупатель,ref:counterparty"`
	WarehouseID       *id.ID                   `json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	OriginalReceiptID *id.ID                   `json:"originalReceiptId,omitempty" meta:"label:Чек продажи,ref:retail_receipt"`
	WorkOrderID       *id.ID                   `json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order"`
	CashDeskID        *id.ID                   `json:"cashDeskId,omitempty" meta:"label:Основная касса,ref:cash_desk"`
	Amount            types.MinorUnits         `json:"amount,omitempty" meta:"label:Сумма"`
	Description       string                   `json:"description,omitempty" meta:"label:Комментарий" binding:"omitempty,max=300"`
	Goods             []retailPOSGoodsInput    `json:"goods,omitempty" meta:"label:Товары"`
	Payments          []retailPOSPaymentInput  `json:"payments,omitempty" meta:"label:Оплата"`
}

type retailPOSGoodsInput struct {
	MarkingCodes     string           `json:"markingCodes,omitempty" meta:"label:Коды Data Matrix"`
	ItemID           id.ID            `json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID           `json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic"`
	SeriesID         *id.ID           `json:"seriesId,omitempty" meta:"label:Серия (партия),ref:item_series"`
	Quantity         types.Quantity   `json:"quantity" meta:"label:Количество"`
	Price            types.MinorUnits `json:"price" meta:"label:Цена"`
	VATRateID        *id.ID           `json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate"`
	BinID            *id.ID           `json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin"`
}

type retailPOSPaymentInput struct {
	Method retail.PaymentMethod `json:"method" meta:"label:Способ оплаты"`
	Amount types.MinorUnits     `json:"amount" meta:"label:Сумма"`
}

type retailPOSState struct {
	Connected          bool                                `json:"connected"`
	Settlements        []retail_repo.Entry                 `json:"settlements,omitempty"`
	Registers          []retail_repo.PosRegisterSummary    `json:"registers"`
	SelectedID         *id.ID                              `json:"selectedRegisterId,omitempty"`
	OpenShift          *retail_repo.OpenShiftSummary       `json:"openShift,omitempty"`
	Receipts           []retail_repo.ShiftReceiptRow       `json:"receipts"`
	CashOperations     []retail_repo.ShiftCashOpRow        `json:"cashOperations"`
	OriginalCustomerID *id.ID                              `json:"originalCustomerId,omitempty"`
	ReturnableLines    []retail_repo.ReceiptReturnableLine `json:"returnableLines,omitempty"`
}

type retailPOSDesk struct {
	enabled  func(context.Context) (bool, error)
	shifts   *registry.AutoDocument[retail_shift.RetailShift, *retail_shift.RetailShift]
	receipts *registry.AutoDocument[retail_receipt.RetailReceipt, *retail_receipt.RetailReceipt]
	cashOps  *registry.AutoDocument[pos_cash_operation.PosCashOperation, *pos_cash_operation.PosCashOperation]
	pricer   func() pricing.LinePricer
}

func (d retailPOSDesk) requireEnabled(ctx context.Context) error {
	on, err := d.enabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Включите опцию «Розничные продажи» в настройках")
	}
	return nil
}

func (d retailPOSDesk) state(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	if err := d.requireEnabled(ctx); err != nil {
		return processing.Result{}, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет прав на чтение касс ККМ")
	}
	// List accessible active POS registers via platform readaccess (RLS-aware).
	allIDs, err := (retail_repo.Reader{}).ActivePosRegisterIDs(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	rows, err := reads.ReadIDs(ctx, pos_register.Definition.Key, allIDs)
	if err != nil {
		return processing.Result{}, err
	}
	var currencyIDs, warehouseIDs, customerIDs []id.ID
	var summaries []retail_repo.PosRegisterSummary
	for _, r := range rows {
		if del, _ := r.Fields["deletionMark"].(bool); del {
			continue
		}
		active, _ := r.Fields["active"].(bool)
		if !active {
			continue
		}
		s := retail_repo.PosRegisterSummary{
			ID:     r.ID,
			Code:   stringField(r.Fields, "code"),
			Name:   stringField(r.Fields, "name"),
			Active: active,
		}
		if v, ok := uuidField(r.Fields, "ownerId"); ok {
			s.OrganizationID = v
		}
		if v, ok := uuidField(r.Fields, "currencyId"); ok {
			s.CurrencyID = v
			currencyIDs = append(currencyIDs, v)
		}
		if v, ok := uuidField(r.Fields, "warehouseId"); ok {
			s.WarehouseID = v
			warehouseIDs = append(warehouseIDs, v)
		}
		if v, ok := uuidField(r.Fields, "cashDeskId"); ok {
			s.CashDeskID = &v
		}
		if v, ok := uuidField(r.Fields, "priceTypeId"); ok {
			s.PriceTypeID = &v
		}
		if v, ok := uuidField(r.Fields, "retailCustomerId"); ok {
			s.RetailCustomerID = &v
			customerIDs = append(customerIDs, v)
		}
		summaries = append(summaries, s)
	}
	units, err := postgres.CurrencyUnits(ctx, currencyIDs)
	if err != nil {
		return processing.Result{}, err
	}
	whNames, _ := readableNames(ctx, "warehouse", warehouseIDs)
	custNames, _ := readableNames(ctx, "counterparty", customerIDs)
	for i := range summaries {
		if u, ok := units[summaries[i].CurrencyID]; ok {
			summaries[i].CurrencyCode = u.Code
			summaries[i].CurrencyDecimals = u.DecimalPlaces
		}
		summaries[i].WarehouseName = whNames[summaries[i].WarehouseID]
		if summaries[i].RetailCustomerID != nil {
			summaries[i].RetailCustomerName = custNames[*summaries[i].RetailCustomerID]
		}
	}

	out := retailPOSState{
		Registers:      summaries,
		Receipts:       []retail_repo.ShiftReceiptRow{},
		CashOperations: []retail_repo.ShiftCashOpRow{},
	}
	var selected *id.ID
	if p.PosRegisterID != nil {
		for i := range summaries {
			if summaries[i].ID == *p.PosRegisterID {
				selected = &summaries[i].ID
				break
			}
		}
	}
	if selected == nil && p.PosRegisterID != nil {
		return processing.Result{}, apperror.NewForbidden("Касса недоступна")
	}
	if selected == nil && len(summaries) > 0 {
		selected = &summaries[0].ID
	}
	out.SelectedID = selected
	if selected != nil {
		reader := retail_repo.Reader{}
		c, err := reader.Connection(ctx, *selected)
		if err != nil {
			return processing.Result{}, err
		}
		out.Connected = c.Enabled()
		shift, err := reader.OpenShiftForRegister(ctx, *selected)
		if err != nil {
			return processing.Result{}, err
		}
		out.OpenShift = shift
		if shift != nil {
			if err = accessRecord(ctx, "retail_shift", shift.ID, "status", "totalAmount", "totalCash", "totalCard"); err != nil {
				return processing.Result{}, err
			}
			if c.Enabled() {
				out.Settlements, err = reader.Entries(ctx, shift.ID, id.Nil())
				if err != nil {
					return processing.Result{}, err
				}
			}
			recs, err := reader.ShiftReceipts(ctx, shift.ID)
			if err != nil {
				return processing.Result{}, err
			}
			if c.Enabled() {
				seen := make(map[id.ID]bool, len(recs))
				for _, row := range recs {
					seen[row.ID] = true
				}
				out.Settlements = slices.DeleteFunc(out.Settlements, func(e retail_repo.Entry) bool { return !seen[e.ReceiptID] })
			}
			if recs != nil {
				if err = checkRetailRows(ctx, recs); err != nil {
					return processing.Result{}, err
				}
				out.Receipts = recs
			}
			ops, err := reader.ShiftCashOperations(ctx, shift.ID)
			if err != nil {
				return processing.Result{}, err
			}
			if ops != nil {
				out.CashOperations = ops
			}
		}
	}
	if p.OriginalReceiptID != nil {
		source, err := reads.ReadOne(ctx, "retail_receipt", *p.OriginalReceiptID)
		if err != nil {
			return processing.Result{}, err
		}
		customer, ok := uuidField(source.Fields, "customerId")
		if !ok {
			return processing.Result{}, apperror.NewForbidden("Проверьте доступ к покупателю исходного чека")
		}
		out.OriginalCustomerID = &customer
		if err = accessReceipt(ctx, *p.OriginalReceiptID); err != nil {
			return processing.Result{}, err
		}
		lines, err := (retail_repo.Reader{}).ReturnableLines(ctx, *p.OriginalReceiptID)
		if err != nil {
			return processing.Result{}, err
		}
		binIDs := make([]id.ID, 0, len(lines))
		for i := range lines {
			if lines[i].BinID != nil {
				binIDs = append(binIDs, *lines[i].BinID)
			}
		}
		if len(binIDs) > 0 {
			binNames, _ := readableNames(ctx, storage_bin.Definition.Key, binIDs)
			for i := range lines {
				if lines[i].BinID != nil {
					lines[i].BinName = binNames[*lines[i].BinID]
				}
			}
		}
		out.ReturnableLines = lines
	}
	return processing.Output("Состояние рабочего места кассира", out)
}

func (d retailPOSDesk) openShift(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	if err := d.requireEnabled(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.PosRegisterID == nil || id.IsNil(*p.PosRegisterID) {
		return processing.Result{}, apperror.NewValidation("Выберите кассу ККМ").WithDetail("field", "posRegisterId")
	}
	doc := &retail_shift.RetailShift{
		Document:      entity.NewDocument(),
		PosRegisterID: *p.PosRegisterID,
		CashierID:     p.CashierID,
		Status:        retail.ShiftOpen,
	}
	doc.Description = p.Description
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
	if err := d.shifts.CreateAndPostForProcessing(ctx, RetailPOS, doc); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Кассовая смена открыта", doc)
}

func (d retailPOSDesk) closeShift(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	if err := d.requireEnabled(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.ShiftID == nil || id.IsNil(*p.ShiftID) {
		return processing.Result{}, apperror.NewValidation("Укажите открытую кассовую смену").WithDetail("field", "shiftId")
	}
	var closed *retail_shift.RetailShift
	if err := d.shifts.UpdateForProcessing(ctx, RetailPOS, *p.ShiftID, func(doc *retail_shift.RetailShift) error {
		doc.Status = retail.ShiftClosed
		audit.EnrichUpdatedByDirect(ctx, &doc.UpdatedBy)
		closed = doc
		return nil
	}); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Кассовая смена закрыта и сверена", closed)
}

func (d retailPOSDesk) checkout(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	return d.prepareCheckout(ctx, p, false)
}
func (d retailPOSDesk) saveCheckout(ctx context.Context, p retailPOSParams, plan *staging) (processing.Result, error) {
	op := p.Operation
	if op == "" {
		op = retail.OperationSale
	}
	doc := &retail_receipt.RetailReceipt{
		Document:          entity.NewDocument(),
		Operation:         op,
		ShiftID:           *p.ShiftID,
		WarehouseID:       p.WarehouseID,
		OriginalReceiptID: p.OriginalReceiptID,
		WorkOrderID:       p.WorkOrderID,
	}
	doc.Description = p.Description
	if p.CustomerID != nil {
		doc.CustomerID = *p.CustomerID
	}
	for i, g := range p.Goods {
		doc.Goods = append(doc.Goods, retail_receipt.GoodsLine{
			LineID:           id.New(),
			LineNo:           i + 1,
			ItemID:           g.ItemID,
			MarkingCodes:     g.MarkingCodes,
			CharacteristicID: g.CharacteristicID,
			SeriesID:         g.SeriesID,
			Quantity:         g.Quantity,
			BinID:            g.BinID,
			Price:            g.Price,
			VATRateID:        g.VATRateID,
		})
	}
	for i, pay := range p.Payments {
		doc.Payments = append(doc.Payments, retail_receipt.PaymentLine{
			LineID: id.New(),
			LineNo: i + 1,
			Method: pay.Method,
			Amount: pay.Amount,
		})
	}
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
	if plan != nil {
		return d.stage(ctx, p, doc, *plan)
	}
	if err := d.receipts.CreateAndPostForProcessing(ctx, RetailPOS, doc); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Чек проведён", doc)
}

func (d retailPOSDesk) cashOp(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	if err := d.requireEnabled(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.ShiftID == nil || id.IsNil(*p.ShiftID) {
		return processing.Result{}, apperror.NewValidation("Укажите открытую кассовую смену").WithDetail("field", "shiftId")
	}
	doc := &pos_cash_operation.PosCashOperation{
		Document:   entity.NewDocument(),
		Operation:  p.CashOperation,
		ShiftID:    *p.ShiftID,
		CashDeskID: p.CashDeskID,
		Amount:     p.Amount,
	}
	doc.Description = p.Description
	audit.EnrichCreatedByDirect(ctx, &doc.CreatedBy, &doc.UpdatedBy)
	if err := d.cashOps.CreateAndPostForProcessing(ctx, RetailPOS, doc); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Кассовая операция проведена", doc)
}

func stringField(fields map[string]any, key string) string {
	v, ok := fields[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return ""
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.String {
		return rv.String()
	}
	return ""
}

func uuidField(fields map[string]any, key string) (id.ID, bool) {
	switch v := fields[key].(type) {
	case id.ID:
		if !id.IsNil(v) {
			return v, true
		}
	case *id.ID:
		if v != nil && !id.IsNil(*v) {
			return *v, true
		}
	case string:
		if parsed, err := id.Parse(v); err == nil && !id.IsNil(parsed) {
			return parsed, true
		}
	}
	return id.Nil(), false
}
