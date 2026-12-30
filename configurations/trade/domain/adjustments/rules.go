package adjustments

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/open_items"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Save completes a document by its invoice before it is written: the parties,
// the lines and the sums. stored is the document as it is stored, nil for a
// new one; the invoice cannot be another one later.
func (r Rules) Save(ctx context.Context, doc, stored Document) error {
	op := doc.Operation()
	var before Operation
	if stored != nil {
		before = stored.Operation()
		if before.Invoice != op.Invoice {
			return apperror.NewValidation("Накладную в сохранённом документе сменить нельзя. Создайте новый документ").WithDetail("field", op.Field)
		}
	}
	invoice, err := r.invoice(ctx, op, true)
	if err != nil {
		return err
	}
	if stored != nil && stored.IsPosted() {
		// Moved to another date, the document would leave the ones after its old one without a ground.
		if err := inOrder(ctx, invoice, op, before.Date); err != nil {
			return err
		}
	}
	if err := inOrder(ctx, invoice, op, op.Date); err != nil {
		return err
	}
	head(invoice, op)
	if op.correction() {
		err = r.correct(ctx, invoice, op)
	} else {
		err = giveBack(ctx, invoice, op)
	}
	if err != nil {
		return err
	}
	return split(ctx, op)
}

// Check runs in the posting transaction before the movements are collected.
// The invoice is locked, so of two documents that take the same goods back the
// second sees the first. The sums must be the ones the document was saved with;
// where they go is decided anew, as the debt changes with every payment.
func (r Rules) Check(ctx context.Context, doc Document) error {
	op := doc.Operation()
	invoice, err := r.locked(ctx, op, true)
	if err != nil {
		return err
	}
	if err := inOrder(ctx, invoice, op, op.Date); err != nil {
		return err
	}
	stale := apperror.NewBusinessRule(CodeStale, "Накладная или другие документы по ней изменились. Запишите документ ещё раз, чтобы пересчитать его")
	saved := partiesOf(op)
	head(invoice, op)
	if saved != partiesOf(op) {
		return stale
	}
	if op.correction() {
		lines := invoice.current()
		for i, line := range *op.Corrections {
			if line.SourceLine == nil || lines[*line.SourceLine] == nil {
				return stale
			}
			left := lines[*line.SourceLine]
			if line.Quantity > left.Quantity {
				return exceeded(ctx, invoice, left, i, line.Quantity, true)
			}
			if !line.old().same(left.State) || !sameRef(line.CharacteristicID, left.CharacteristicID) || !sameRef(line.SeriesID, left.SeriesID) {
				return stale
			}
		}
		return split(ctx, op)
	}
	lines := slices.Clone(*op.Returns)
	again := op
	again.Returns = &lines
	if err := giveBack(ctx, invoice, again); err != nil {
		return err
	}
	for i, line := range *op.Returns {
		if line.Amount != lines[i].Amount || line.VATAmount != lines[i].VATAmount || line.Total != lines[i].Total ||
			!sameRef(line.VATRateID, lines[i].VATRateID) || !sameRef(line.CharacteristicID, lines[i].CharacteristicID) || !sameRef(line.SeriesID, lines[i].SeriesID) {
			return stale
		}
	}
	return split(ctx, op)
}

// CheckUnpost keeps the documents that were counted from this one.
func (r Rules) CheckUnpost(ctx context.Context, doc Document) error {
	op := doc.Operation()
	invoice, err := r.Reader.Invoice(ctx, op.Invoice, op.Document.ID, true)
	if err != nil || invoice == nil {
		return err
	}
	return inOrder(ctx, invoice, op, op.Date)
}

// GuardInvoice refuses to change what the posted adjustments of an invoice
// were counted from. The comment, the bins and the terms of payment may change.
func (r Rules) GuardInvoice(ctx context.Context, edited Invoice) error {
	stored, err := r.Reader.Invoice(ctx, edited.Ref, id.Nil(), true)
	if err != nil || stored == nil || len(stored.Adjustments) == 0 || stored.same(edited) {
		return err
	}
	return refuse(ctx, CodeInvoiceAdjusted, "Дату, стороны, склад, валюту и строки накладной изменить нельзя: по ней проведены возвраты или корректировки. Изменения внесите корректировкой или сначала отмените проведение документов", stored.Adjustments)
}

// GuardReversal refuses to unpost an invoice with posted adjustments.
func (r Rules) GuardReversal(ctx context.Context, invoice entity.TypedRef) error {
	stored, err := r.Reader.Invoice(ctx, invoice, id.Nil(), true)
	if err != nil || stored == nil || len(stored.Adjustments) == 0 {
		return err
	}
	return refuse(ctx, CodeInvoiceAdjusted, "Накладную нельзя отменить: по ней проведены возвраты или корректировки. Сначала отмените проведение документов", stored.Adjustments)
}

// Fill puts everything that is left of the invoice into the document: a
// return gives all the goods back, a correction starts from the lines as they
// are now.
func (r Rules) Fill(ctx context.Context, doc Document) error {
	op := doc.Operation()
	invoice, err := r.invoice(ctx, op, false)
	if err != nil {
		return err
	}
	head(invoice, op)
	current := invoice.current()
	var returns []ReturnLine
	var corrections []CorrectionLine
	for _, line := range invoice.Lines {
		left := current[line.Number]
		if left.Quantity.IsZero() || !op.correction() && !pricing.Stocked(left.Kind) {
			continue
		}
		if op.correction() {
			corrections = append(corrections, CorrectionLine{
				LineID: id.New(), LineNo: len(corrections) + 1, SourceLine: new(line.Number),
				ItemID: line.ItemID, CharacteristicID: clone(line.CharacteristicID), SeriesID: clone(line.SeriesID), BinID: clone(line.BinID),
			})
			continue
		}
		returns = append(returns, ReturnLine{
			LineID: id.New(), LineNo: len(returns) + 1, SourceLine: new(line.Number),
			ItemID: line.ItemID, CharacteristicID: clone(line.CharacteristicID), SeriesID: clone(line.SeriesID), Quantity: left.Quantity, BinID: clone(line.BinID),
		})
	}
	if op.correction() {
		if len(corrections) == 0 {
			return refuse(ctx, CodeExceeded, "Корректировать нечего: все строки накладной уже возвращены или отменены", invoice.Adjustments)
		}
		*op.Corrections = corrections
		return r.correct(ctx, invoice, op)
	}
	if len(returns) == 0 {
		return refuse(ctx, CodeExceeded, "Возвращать нечего: в накладной не осталось товаров", invoice.Adjustments)
	}
	*op.Returns = returns
	return giveBack(ctx, invoice, op)
}

// invoice reads the invoice of a document the user is filling.
func (r Rules) invoice(ctx context.Context, op Operation, lock bool) (*Invoice, error) {
	if op.Invoice.IsZero() {
		return nil, apperror.NewValidation("Выберите накладную").WithDetail("field", op.Field)
	}
	may, err := r.Access.MayReadInvoice(ctx, op.Invoice)
	if err != nil {
		return nil, err
	}
	if !may {
		return nil, apperror.NewForbidden("Нет прав видеть накладную, по которой оформляется документ")
	}
	return r.locked(ctx, op, lock)
}

func (r Rules) locked(ctx context.Context, op Operation, lock bool) (*Invoice, error) {
	invoice, err := r.Reader.Invoice(ctx, op.Invoice, op.Document.ID, lock)
	if err != nil {
		return nil, err
	}
	if invoice == nil || !invoice.Posted {
		return nil, apperror.NewBusinessRule(CodeSourceUnfit, "Возврат и корректировку оформляют только по проведённой накладной").WithDetail("field", op.Field)
	}
	if op.Date.Before(invoice.Date) {
		return nil, apperror.NewValidation("Дата документа не может быть раньше даты накладной").WithDetail("field", "date")
	}
	return invoice, nil
}

func inOrder(ctx context.Context, invoice *Invoice, op Operation, date time.Time) error {
	later := invoice.after(date, op.Document.ID, op.correction())
	if len(later) == 0 {
		return nil
	}
	return refuse(ctx, CodeOutOfOrder, "По накладной уже проведены более поздние документы, которые посчитаны от текущего состояния строк. Сначала отмените их проведение", later)
}

// head gives the document what it has in common with the invoice. A return
// may use another warehouse, a correction restates the invoice's one.
func head(invoice *Invoice, op Operation) {
	h := op.Header
	h.OrganizationID, h.ContractID = new(invoice.OrganizationID), clone(invoice.ContractID)
	h.CurrencyID, h.VATMode = invoice.CurrencyID, invoice.Mode
	*op.Party = invoice.PartyID
	if op.Payer != nil {
		*op.Payer = clone(invoice.PayerID)
	}
	if op.Input != nil {
		*op.Input = invoice.Input
	}
	if op.correction() || *op.Warehouse == nil || id.IsNil(**op.Warehouse) {
		*op.Warehouse = clone(invoice.Warehouse)
	}
}

type parties struct {
	organization, party, payer, contract, warehouse, currency id.ID
	mode                                                      vat.Mode
	input                                                     vat.Input
}

func partiesOf(op Operation) parties {
	value := func(ref *id.ID) id.ID {
		if ref == nil {
			return id.Nil()
		}
		return *ref
	}
	p := parties{
		organization: value(op.Header.OrganizationID), party: *op.Party, contract: value(op.Header.ContractID), warehouse: value(*op.Warehouse),
		currency: op.Header.CurrencyID, mode: op.Header.VATMode,
	}
	if op.Payer != nil {
		p.payer = value(*op.Payer)
	}
	if op.Input != nil {
		p.input = *op.Input
	}
	return p
}

// giveBack prices the lines of a return by the invoice.
func giveBack(ctx context.Context, invoice *Invoice, op Operation) error {
	lines := invoice.current()
	var sum int64
	for i := range *op.Returns {
		line := &(*op.Returns)[i]
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", i+1)).WithDetail("field", fmt.Sprintf("goods[%d].quantity", i))
		}
		left, err := find(lines, i, line.SourceLine, line.ItemID, line.CharacteristicID, line.SeriesID, func(l *InvoiceLine) bool { return pricing.Stocked(l.Kind) })
		if err != nil {
			return err
		}
		if !pricing.Stocked(left.Kind) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: услуги и работы не возвращают. Чтобы отменить их или изменить сумму, оформите корректировку реализации", i+1)).
				WithDetail("field", fmt.Sprintf("goods[%d].itemId", i))
		}
		if line.Quantity > left.Quantity {
			return exceeded(ctx, invoice, left, i, line.Quantity, false)
		}
		part, err := left.share(line.Quantity, invoice.Mode)
		if err != nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: сумма превышает допустимое значение", i+1))
		}
		left.State = left.less(part)
		line.SourceLine, line.Unit = new(left.Number), left.Unit
		line.CharacteristicID, line.SeriesID = clone(left.CharacteristicID), clone(left.SeriesID)
		line.Price, line.Amount, line.VATRateID, line.VATAmount, line.Total = part.Price, part.Amount, clone(part.RateID), part.VATAmount, part.Total
		if sum, err = types.CheckedAddInt64(sum, int64(part.Total)); err != nil {
			return apperror.NewValidation("Сумма документа превышает допустимое значение")
		}
	}
	op.Header.TotalAmount = types.MinorUnits(sum)
	return nil
}

// correct completes the lines of a correction: what each line of the invoice
// is now and what it will be. A line nobody has filled yet starts as it is.
func (r Rules) correct(ctx context.Context, invoice *Invoice, op Operation) error {
	lines := invoice.current()
	rows := *op.Corrections
	taken := map[int]bool{}
	unchanged := make([]bool, len(rows))
	var priced []pricing.PricedLine
	for i := range rows {
		line := &rows[i]
		left, err := find(lines, i, line.SourceLine, line.ItemID, line.CharacteristicID, line.SeriesID, func(*InvoiceLine) bool { return true })
		if err != nil {
			return err
		}
		if taken[left.Number] {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: строка %d накладной уже есть в документе", i+1, left.Number)).WithDetail("field", fmt.Sprintf("goods[%d].sourceLine", i))
		}
		taken[left.Number] = true
		if line.Quantity.IsNegative() || line.Price.IsNegative() || line.Amount.IsNegative() || line.VATAmount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество, цена и суммы не могут быть отрицательными", i+1))
		}
		if left.Quantity.IsZero() || line.Quantity > left.Quantity {
			return exceeded(ctx, invoice, left, i, line.Quantity, true)
		}
		if id.IsNil(line.LineID) {
			line.LineID = id.New()
		}
		blank := line.OldQuantity.IsZero() && line.Quantity.IsZero() && line.Price.IsZero() && line.Amount.IsZero()
		line.SourceLine, line.ItemKind, line.Unit = new(left.Number), left.Kind, left.Unit
		line.CharacteristicID, line.SeriesID = clone(left.CharacteristicID), clone(left.SeriesID)
		line.OldQuantity, line.OldPrice, line.OldAmount = left.Quantity, left.Price, left.Amount
		line.OldVATRateID, line.OldVATAmount, line.OldTotal = clone(left.RateID), left.VATAmount, left.Total
		if blank {
			line.Quantity, line.Price, line.Amount, line.VATRateID, line.VATAmount = left.Quantity, left.Price, left.Amount, clone(left.RateID), left.VATAmount
		}
		if line.VATRateID == nil || invoice.Mode == vat.None {
			line.VATRateID = clone(left.RateID)
		}
		if line.Quantity.IsZero() {
			line.Amount, line.VATAmount = 0, 0
		}
		priced = append(priced, pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount})
	}
	if err := pricing.FillAmounts(priced); err != nil {
		return err
	}

	var total types.MinorUnits
	mode := invoice.Mode
	terms := vat.Terms{Mode: &mode, SupplierTax: true, DocumentTotal: &total, Lines: make([]vat.Line, len(rows)), Stored: map[id.ID]vat.StoredLine{}}
	var used []id.ID
	spare := make([]types.MinorUnits, len(rows))
	for i := range rows {
		line := &rows[i]
		// The tax of an untouched line is the invoice's, however it was rounded.
		unchanged[i] = line.Quantity == line.OldQuantity && line.Amount == line.OldAmount && sameRef(line.VATRateID, line.OldVATRateID) &&
			(line.VATAmount.IsZero() || line.VATAmount == line.OldVATAmount)
		tax := &line.VATAmount
		if unchanged[i] {
			tax = &spare[i]
		}
		terms.Lines[i] = vat.Line{LineID: line.LineID, Quantity: line.Quantity, ItemID: line.ItemID, Amount: line.Amount, RateID: &line.VATRateID, VATAmount: tax, Total: &line.Total}
		if line.Amount != line.OldAmount || !sameRef(line.VATRateID, line.OldVATRateID) {
			terms.Stored[line.LineID] = vat.StoredLine{Mode: mode, RateID: line.OldVATRateID, Amount: line.OldAmount, VATAmount: line.OldVATAmount}
		}
		if line.VATRateID != nil {
			used = append(used, *line.VATRateID)
		}
	}
	rates := vat.Rates{}
	if mode != vat.None {
		if slices.ContainsFunc(rows, func(line CorrectionLine) bool { return line.VATRateID == nil }) {
			return apperror.NewBusinessRule(vat.CodeNoRate, "Укажите ставку НДС в каждой строке")
		}
		if len(used) > 0 {
			var err error
			if rates, err = r.Rates.Percents(ctx, used); err != nil {
				return err
			}
		}
	}
	if err := vat.Calculate(terms, rates); err != nil {
		return err
	}
	var difference int64
	for i := range rows {
		line := &rows[i]
		if unchanged[i] {
			line.VATAmount, line.Total = line.OldVATAmount, line.OldTotal
		}
		line.Difference = line.Total - line.OldTotal
		var err error
		if difference, err = types.CheckedAddInt64(difference, int64(line.Difference)); err != nil {
			return apperror.NewValidation("Сумма документа превышает допустимое значение")
		}
	}
	op.Header.TotalAmount = types.MinorUnits(difference)
	return nil
}

// reduction is by how much the document lowers what is owed.
func (o Operation) reduction() types.MinorUnits {
	if o.correction() {
		return -o.Header.TotalAmount
	}
	return o.Header.TotalAmount
}

// split decides where the sum taken off goes: what is still owed for the
// invoice is not owed any more, and what was paid already is to be paid back.
func split(ctx context.Context, op Operation) error {
	op.Header.DebtAmount, op.Header.RefundAmount = 0, 0
	reduction := op.reduction()
	if reduction <= 0 {
		return nil
	}
	debt, err := open_items.InvoiceDebt(ctx, op.Side, op.Invoice, op.Document.ID)
	if err != nil {
		return err
	}
	op.Header.DebtAmount = min(reduction, max(debt, 0))
	op.Header.RefundAmount = reduction - op.Header.DebtAmount
	return nil
}

// ForRefund fills a payment that pays back what the document left to refund:
// less what earlier payments on its basis did, and no more than the advance the
// parties still have.
func ForRefund[S any, D interface {
	*S
	Document
}, T any, P open_items.Settling[T]](r Rules, readers open_items.SourceReaders, key string) func(context.Context, D, P) error {
	return func(ctx context.Context, doc D, payment P) error {
		op := doc.Operation()
		if !doc.IsPosted() {
			return apperror.NewValidation("Возврат денег вводят по проведённому документу")
		}
		refunded, err := r.Reader.Refunded(ctx, op.Document)
		if err != nil {
			return err
		}
		party := []string{"customer_id", "payer_id", "refund_amount"}
		if op.Side == settlements.Suppliers {
			party = []string{"supplier_id", "refund_amount"}
		}
		return open_items.RefundFree(ctx, readers, op.Side, key, doc.SettlementParties(), op.Header.RefundAmount-refunded, payment, party...)
	}
}

// changed reports whether a correction changes anything.
func changed(lines []CorrectionLine) bool {
	return slices.ContainsFunc(lines, func(line CorrectionLine) bool { return !line.old().same(line.now()) })
}

// CanPost checks what a document needs to be posted.
func CanPost(doc Document) error {
	op := doc.Operation()
	switch {
	case op.Invoice.IsZero():
		return apperror.NewValidation("Выберите накладную").WithDetail("field", op.Field)
	case !op.correction() && len(*op.Returns) == 0:
		return apperror.NewValidation("Добавьте в документ хотя бы одну строку")
	case op.correction() && !changed(*op.Corrections):
		return apperror.NewValidation("В корректировке ничего не изменено. Укажите новое количество, цену или НДС")
	}
	return nil
}
