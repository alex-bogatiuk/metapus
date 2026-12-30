package content

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/application/checkout"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/pos_register"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/retail_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/retailcloud"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/retail_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/command"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type fiscalWrite struct{}

func guardFiscal(ctx context.Context, d *retail_receipt.RetailReceipt) error {
	if uid, ok := ctx.Value(fiscalWrite{}).(id.ID); ok && uid == d.ID {
		return nil
	}
	return (retail_repo.Reader{}).GuardLocal(ctx, d)
}
func checkConnection(ctx context.Context, p *pos_register.PosRegister) error {
	c := fiscal.Connection{Account: p.FiscalAccountID, Bank: p.AcquiringAccountID, Drive: p.FiscalDrive, INN: p.FiscalINN, Tax: p.TaxSystem}
	if err := c.Validate(); err != nil {
		return err
	}
	if !c.Enabled() {
		return nil
	}
	if !permitted(ctx, "processing:retail_pos:reconcile") {
		return apperror.NewForbidden("Нет доступа к настройке кассы")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Проверьте доступ к организации")
	}
	owner, err := reads.ReadOne(ctx, "organization", p.OwnerID)
	if err != nil {
		return err
	}
	if stringField(owner.Fields, "inn") != c.INN {
		return apperror.NewValidation("ИНН кассы должен совпадать с ИНН организации")
	}
	if err := catalog_repo.RequireUsableAccount(ctx, *c.Account, "cloudkassir"); err != nil {
		return err
	}
	if c.Bank != nil {
		return catalog_repo.RequireUsableAccount(ctx, *c.Bank, "yookassa")
	}
	return nil
}
func permitted(ctx context.Context, permission string) bool {
	u := appctx.GetUser(ctx)
	return u != nil && (u.IsAdmin || slices.Contains(u.Permissions, permission))
}
func accessRecord(ctx context.Context, key string, uid id.ID, fields ...string) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || id.IsNil(uid) {
		return apperror.NewForbidden("Запись недоступна")
	}
	row, err := reads.ReadOne(ctx, key, uid)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if _, ok := row.Fields[f]; !ok {
			return apperror.NewForbidden("Недостаточно прав на поля расчёта")
		}
	}
	return nil
}
func accessReceipt(ctx context.Context, uid id.ID) error {
	return accessRecord(ctx, "retail_receipt", uid, "totalAmount", "cashAmount", "cardAmount", "operation", "posRegisterId")
}
func (d retailPOSDesk) authorize(ctx context.Context, i fiscal.Intent) error {
	if err := d.requireEnabled(ctx); err != nil {
		return err
	}
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return err
	}
	if !permitted(ctx, "document:retail_receipt:post") {
		return apperror.NewForbidden("Нет права проведения чека")
	}
	if err := accessRecord(ctx, "pos_register", i.Register, "ownerId", "active"); err != nil {
		return err
	}
	if err := accessRecord(ctx, "retail_shift", i.Shift, "status"); err != nil {
		return err
	}
	if i.Warehouse != nil {
		if err := accessRecord(ctx, "warehouse", *i.Warehouse, "name"); err != nil {
			return err
		}
	}
	if i.WorkOrder != nil {
		if err := accessRecord(ctx, "work_order", *i.WorkOrder, "totalAmount"); err != nil {
			return err
		}
	}
	return accessReceipt(ctx, i.Receipt)
}
func (d retailPOSDesk) external(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	return d.prepareCheckout(ctx, p, true)
}
func (d retailPOSDesk) prepareCheckout(ctx context.Context, p retailPOSParams, external bool) (processing.Result, error) {
	if err := d.requireEnabled(ctx); err != nil {
		return processing.Result{}, err
	}
	for _, line := range p.Goods {
		if line.MarkingCodes != "" {
			return processing.Result{}, marking.Blocked()
		}
	}
	if p.ShiftID == nil {
		return processing.Result{}, apperror.NewValidation("Укажите смену")
	}
	if err := accessRecord(ctx, "retail_shift", *p.ShiftID, "status"); err != nil {
		return processing.Result{}, err
	}
	r := retail_repo.Reader{}
	shift, err := r.LockShift(ctx, *p.ShiftID)
	if err != nil {
		return processing.Result{}, err
	}
	if shift == nil || shift.DeletionMark || shift.Status != "open" {
		return processing.Result{}, fiscal.Blocked()
	}
	if err = accessRecord(ctx, "pos_register", shift.PosRegisterID, "ownerId", "active"); err != nil {
		return processing.Result{}, err
	}
	c, err := r.Connection(ctx, shift.PosRegisterID)
	if err != nil {
		return processing.Result{}, err
	}
	if !c.Enabled() {
		if external || p.IntentID != nil {
			return processing.Result{}, fiscal.Blocked()
		}
		return d.saveCheckout(ctx, p, nil)
	}
	if p.IntentID == nil || id.IsNil(*p.IntentID) || p.PosRegisterID == nil || *p.PosRegisterID != shift.PosRegisterID {
		return processing.Result{}, apperror.NewValidation("Подтвердите кассу и идентификатор расчёта")
	}
	hash, err := command.Fingerprint(struct {
		P        retailPOSParams
		External bool
	}{p, external})
	if err != nil {
		return processing.Result{}, err
	}
	prev, err := r.Existing(ctx, *p.IntentID, hash)
	if err != nil {
		return processing.Result{}, err
	}
	if prev != nil {
		if err = accessReceipt(ctx, *prev); err != nil {
			return processing.Result{}, err
		}
		return processing.Output("Расчёт уже сохранён", receiptRef{*prev})
	}
	return d.saveCheckout(ctx, p, &staging{c, hash, external})
}

type staging struct {
	connection fiscal.Connection
	hash       string
	external   bool
}
type receiptRef struct {
	ID id.ID `json:"id"`
}

func (d retailPOSDesk) stage(ctx context.Context, p retailPOSParams, doc *retail_receipt.RetailReceipt, plan staging) (processing.Result, error) {
	var empty processing.Result
	r := retail_repo.Reader{}
	ctx = context.WithValue(ctx, fiscalWrite{}, doc.ID)
	if doc.OriginalReceiptID != nil {
		if err := accessReceipt(ctx, *doc.OriginalReceiptID); err != nil {
			return empty, err
		}
	}
	if doc.WorkOrderID != nil {
		if err := accessRecord(ctx, "work_order", *doc.WorkOrderID, "totalAmount"); err != nil {
			return empty, err
		}
	}
	if !externalFieldsAllowed(p, plan.external) {
		return empty, apperror.NewValidation("Для ввода реквизитов выберите «Чек пробит вне системы»")
	}
	if err := d.receipts.CreateDraftForProcessing(ctx, RetailPOS, doc); err != nil {
		return empty, err
	}
	if err := accessReceipt(ctx, doc.ID); err != nil {
		return empty, err
	}
	if err := doc.CanPost(ctx); err != nil {
		return empty, err
	}
	if doc.WarehouseID != nil {
		if err := accessRecord(ctx, "warehouse", *doc.WarehouseID, "name"); err != nil {
			return empty, err
		}
	}
	if doc.SBPAmount != 0 || doc.CardAmount > 0 && plan.connection.Bank == nil && !plan.external {
		return empty, apperror.NewValidation("Выберите наличные или настройте эквайринг. СБП здесь недоступен")
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{doc.CurrencyID})
	if err != nil {
		return empty, err
	}
	if u := units[doc.CurrencyID]; u.Code != "RUB" || u.DecimalPlaces != 2 {
		return empty, apperror.NewValidation("Для этого подключения нужна валюта RUB с двумя знаками")
	}
	i := fiscal.Intent{Request: fiscal.Request{Connection: plan.connection, Receipt: doc.ID, Register: doc.PosRegisterID, Intent: *p.IntentID, Shift: doc.ShiftID, Operation: doc.Operation, Cash: doc.CashAmount, Card: doc.CardAmount}, Result: fiscal.Result{Payment: fiscal.Ready, Fiscal: fiscal.Ready}}
	if doc.CashAmount == doc.TotalAmount {
		i.Payment = fiscal.Confirmed
	}
	if !plan.external && doc.Operation.IsRefund() && doc.CardAmount > 0 && doc.OriginalReceiptID != nil {
		orig, err := r.Load(ctx, *doc.OriginalReceiptID)
		if err != nil {
			return empty, err
		}
		if orig.External {
			return empty, apperror.NewValidation("Возврат по внешней оплате введите по чеку, пробитому вне системы")
		}
	}
	if err := r.Snapshot(ctx, doc, &i.Request); err != nil {
		return empty, err
	}
	// Exercise the real posting validators (stock, settlement limits, period,
	// CEL) without committing movements, audit or posted events.
	rollback := errors.New("posting preflight")
	err = postgres.MustGetTxManager(ctx).RunInSavepoint(ctx, func(ctx context.Context) error {
		if e := d.receipts.PostForProcessing(ctx, RetailPOS, doc.ID); e != nil {
			return e
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		return empty, err
	}
	action := "checkout"
	if plan.external {
		date, err := time.Parse(time.RFC3339, p.FiscalDate)
		proof := fiscal.Document{Drive: p.Drive, Number: p.FD, Sign: p.Sign, Device: p.Device, Date: p.FiscalDate}
		if err != nil || date.After(time.Now()) || !proof.Valid(i.Drive) || p.Reason != "outside" || i.Card > 0 && !fiscal.ValidRef(p.Reference) || i.Card == 0 && p.Reference != "" {
			return empty, apperror.NewValidation("Сверьте реквизиты чека и подтверждение оплаты")
		}
		i.Payment, i.Fiscal, i.Document, i.External, i.BankRef = fiscal.Confirmed, fiscal.Confirmed, &proof, true, p.Reference
		action = "outside"
	}
	if err := r.Save(ctx, i, action, plan.hash); err != nil {
		return empty, err
	}
	if plan.external {
		i.Revision = 1
		if err := d.apply(ctx, i); err != nil {
			return empty, err
		}
	}
	return processing.Output("Расчёт сохранён", receiptRef{doc.ID})
}
func (d retailPOSDesk) apply(ctx context.Context, i fiscal.Intent) error {
	if !i.CanApply() {
		return fiscal.Blocked()
	}
	ctx = context.WithValue(ctx, fiscalWrite{}, i.Receipt)
	if err := d.receipts.PostForProcessing(ctx, RetailPOS, i.Receipt); err != nil {
		return err
	}
	i.Applied = true
	return (retail_repo.Reader{}).Save(ctx, i, "apply", "")
}
func (d retailPOSDesk) finish(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	if p.ReceiptID == nil {
		return processing.Result{}, fiscal.Blocked()
	}
	i, err := (retail_repo.Reader{}).Load(ctx, *p.ReceiptID)
	if err != nil {
		return processing.Result{}, err
	}
	if err = d.authorize(ctx, i); err != nil {
		return processing.Result{}, err
	}
	if i.Applied && p.Step == "apply" || i.Voided && p.Step == "void" {
		return processing.Result{Message: "Расчёт завершён"}, nil
	}
	if i.Revision != p.Revision {
		return processing.Result{}, fiscal.Blocked()
	}
	switch p.Step {
	case "apply":
		err = d.apply(ctx, i)
	case "retry_receipt":
		if !permitted(ctx, "processing:retail_pos:reconcile") {
			return processing.Result{}, apperror.NewForbidden("Требуется право сверки")
		}
		if err = i.RetryReceipt(); err != nil {
			return processing.Result{}, err
		}
		err = (retail_repo.Reader{}).Save(ctx, i, "retry_receipt", "")
	case "void":
		if !i.CanVoid() {
			return processing.Result{}, fiscal.Blocked()
		}
		i.Voided = true
		err = (retail_repo.Reader{}).Save(ctx, i, "void", "")
	case "stop":
		if i.Payment != fiscal.Unknown && i.Payment != fiscal.Pending || i.Operation.IsRefund() {
			return processing.Result{}, fiscal.Blocked()
		}
		i.CancelRequested = true
		i.Redirect = ""
		err = (retail_repo.Reader{}).Save(ctx, i, "stop", "")
	default:
		err = fiscal.Blocked()
	}
	return processing.Result{Message: "Состояние расчёта обновлено"}, err
}
func (d retailPOSDesk) history(ctx context.Context, p retailPOSParams) (processing.Result, error) {
	if p.ReceiptID == nil {
		return processing.Result{}, fiscal.Blocked()
	}
	if err := d.requireEnabled(ctx); err != nil {
		return processing.Result{}, err
	}
	if err := accessReceipt(ctx, *p.ReceiptID); err != nil {
		return processing.Result{}, err
	}
	rows, err := (retail_repo.Reader{}).Entries(ctx, id.Nil(), *p.ReceiptID)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("История сверки", rows)
}
func (d retailPOSDesk) dispatch(ctx context.Context, run operation.Run[retailPOSParams]) (processing.Result, error) {
	p := run.Options
	if err := validateDispatch(ctx, p); err != nil {
		return processing.Result{}, err
	}
	service := checkout.Service{Store: retail_repo.Reader{}, Authorize: d.authorize, Connect: retailcloud.Connect}
	err := service.Run(ctx, *p.ReceiptID, p.Revision, fiscal.Step(p.Step), p.Reference)
	return processing.Result{Message: "Проверка расчёта завершена"}, err
}

func (d retailPOSDesk) recheck(ctx context.Context, p retailPOSParams, result processing.Result) error {
	if err := d.requireEnabled(ctx); err != nil {
		return err
	}
	var ref receiptRef
	if err := json.Unmarshal(result.Data, &ref); err != nil {
		return err
	}
	return accessReceipt(ctx, ref.ID)
}
func checkRetailRows(ctx context.Context, rows []retail_repo.ShiftReceiptRow) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return fiscal.Blocked()
	}
	ids := make([]id.ID, len(rows))
	for n, r := range rows {
		ids[n] = r.ID
	}
	permitted, err := reads.ReadIDs(ctx, "retail_receipt", ids)
	if err != nil {
		return err
	}
	if len(permitted) != len(ids) {
		return apperror.NewForbidden("Нет доступа к чекам смены")
	}
	for _, row := range permitted {
		for _, key := range []string{"totalAmount", "cashAmount", "cardAmount", "operation", "posRegisterId"} {
			if _, ok := row.Fields[key]; !ok {
				return apperror.NewForbidden("Нет доступа к полям чека")
			}
		}
	}
	return nil
}

func externalFieldsAllowed(p retailPOSParams, outside bool) bool {
	return outside || p.Reference == "" && p.Drive == "" && p.FD == "" && p.Sign == "" && p.Device == "" && p.FiscalDate == "" && p.Reason == ""
}

func validateDispatch(ctx context.Context, p retailPOSParams) error {
	if p.ReceiptID == nil || id.IsNil(*p.ReceiptID) || p.Revision < 1 || p.Description != "" || p.Operation != "" || p.CashOperation != "" || p.Drive != "" || p.FD != "" || p.Sign != "" || p.Device != "" || p.FiscalDate != "" || len(p.Goods)+len(p.Payments) != 0 {
		return fiscal.Blocked()
	}
	switch fiscal.Step(p.Step) {
	case fiscal.CheckPayment, fiscal.CheckReceipt:
		if p.Reference != "" {
			if !permitted(ctx, "processing:retail_pos:reconcile") || p.Reason != "provider" || !fiscal.ValidRef(p.Reference) {
				return apperror.NewForbidden("Сверка по идентификатору доступна ответственному")
			}
			return nil
		}
	case fiscal.Pay, fiscal.Capture, fiscal.Cancel, fiscal.Register:
	default:
		return fiscal.Blocked()
	}
	if p.Reference != "" || p.Reason != "" {
		return fiscal.Blocked()
	}
	return nil
}
