// Package fiscal governs the irreversible steps of one retail receipt.
// No transition from an uncertain effect ever authorizes another submission.
package fiscal

import (
	"regexp"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Connection struct {
	Account, Bank   *id.ID
	Drive, INN, Tax string
}

var (
	_fn        = regexp.MustCompile("^[0-9]{16}$")
	_inn       = regexp.MustCompile("^([0-9]{10}|[0-9]{12})$")
	_number    = regexp.MustCompile("^[1-9][0-9]{0,9}$")
	_pan       = regexp.MustCompile("^[0-9]{12,19}$")
	_reference = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
)

func ValidRef(s string) bool       { return _reference.MatchString(s) && !_pan.MatchString(s) }
func (c Connection) Enabled() bool { return c.Drive != "" }
func (c Connection) Validate() error {
	if c == (Connection{}) {
		return nil
	}
	if !_fn.MatchString(c.Drive) || !_inn.MatchString(c.INN) || len(c.Tax) != 1 || c.Tax < "0" || c.Tax > "5" || c.Account == nil || id.IsNil(*c.Account) || c.Bank != nil && id.IsNil(*c.Bank) {
		return apperror.NewValidation("Проверьте аккаунт CloudKassir, номер ФН, ИНН и код системы налогообложения")
	}
	return nil
}

type Line struct {
	Label, Unit    string
	Price, Amount  types.MinorUnits
	Quantity       types.Quantity
	VAT            *int
	Method, Object int
}
type Request struct {
	Connection
	Intent, Receipt, Register, Shift id.ID
	Warehouse, WorkOrder             *id.ID
	Cashier                          string
	Operation                        retail.ReceiptOperation
	Cash, Card                       types.MinorUnits
	OriginalPayment                  string
	Lines                            []Line
}
type Document struct {
	Drive  string `json:"drive"`
	Number string `json:"number"`
	Sign   string `json:"sign"`
	Device string `json:"device"`
	Date   string `json:"date"`
}

func (d Document) Valid(drive string) bool {
	return d.Drive == drive && _fn.MatchString(drive) && _number.MatchString(d.Number) && _number.MatchString(d.Sign) && _reference.MatchString(d.Device) && d.Date != "" && len(d.Date) <= 40
}

type State string

const (
	Ready     State = "ready"
	Unknown   State = "unknown"
	Pending   State = "pending"
	Held      State = "held"
	Confirmed State = "confirmed"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

type Result struct {
	Attempt         int       `json:"attempt"`
	Payment         State     `json:"payment"`
	Fiscal          State     `json:"fiscal"`
	BankRef         string    `json:"bankRef,omitempty"`
	FiscalRef       string    `json:"fiscalRef,omitempty"`
	Redirect        string    `json:"redirect,omitempty"`
	Document        *Document `json:"document,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	BankDecision    Step      `json:"bankDecision,omitempty"`
	CancelRequested bool      `json:"cancelRequested,omitempty"`
	External        bool      `json:"external,omitempty"`
	Applied         bool      `json:"applied"`
	Voided          bool      `json:"voided"`
}
type Intent struct {
	Request
	Result
	Revision int64
}

func (i Intent) Finished() bool { return i.Applied || i.Voided }
func (i Intent) CanApply() bool {
	return !i.Finished() && i.Payment == Confirmed && i.Fiscal == Confirmed && i.Document != nil && i.Document.Valid(i.Drive)
}
func (i Intent) CanVoid() bool {
	return !i.Finished() && (i.Fiscal == Ready || i.Fiscal == Failed) && (i.Card == 0 || i.Payment == Ready || i.Payment == Failed || i.Payment == Cancelled)
}
func Blocked() error {
	return apperror.NewBusinessRule("TRADE_RETAIL_RECONCILE", "Действие заблокировано. Обновите состояние чека и проверьте оплату и фискализацию в РМК")
}

type Step string

const (
	Pay          Step = "pay"
	CheckPayment Step = "check_payment"
	Capture      Step = "capture"
	Cancel       Step = "cancel"
	Register     Step = "register"
	CheckReceipt Step = "check_receipt"
)

// Begin consumes permission for a single call before the transaction commits.
// Only a verified hold may be captured or cancelled. A late hold after a
// cancel request can never turn into a capture.
func (i *Intent) Begin(step Step, reference string) error {
	if i.Finished() || i.External {
		return Blocked()
	}
	switch step {
	case Pay:
		if i.Payment != Ready || i.CancelRequested || i.Card <= 0 {
			return Blocked()
		}
		i.Payment = Unknown
	case Capture, Cancel:
		if i.Payment != Held || i.BankDecision != "" || step == Capture && i.CancelRequested {
			return Blocked()
		}
		i.BankDecision = step
		i.CancelRequested = step == Cancel
		i.Payment = Unknown
	case CheckPayment:
		if i.Payment != Pending && i.Payment != Unknown {
			return Blocked()
		}
		if !validLookup(i.BankRef, reference) {
			return Blocked()
		}
	case Register:
		if i.Payment != Confirmed || i.Fiscal != Ready {
			return Blocked()
		}
		i.Fiscal = Unknown
	case CheckReceipt:
		if i.Fiscal != Unknown && i.Fiscal != Pending {
			return Blocked()
		}
		if !validLookup(i.FiscalRef, reference) {
			return Blocked()
		}
	default:
		return Blocked()
	}
	i.Reason = ""
	return nil
}
func validLookup(stored, ref string) bool {
	if stored != "" {
		return ref == "" || stored == ref
	}
	return ValidRef(ref)
}

// Evidence is the adapter's allowlisted, validated projection. Failed is
// reserved for a definitive negative outcome. Transport failures are unknown.
type Evidence struct {
	State         State
	Ref, Redirect string
	Document      *Document
	Reason        string
}

func (i *Intent) Complete(step Step, e Evidence) {
	if step == Register || step == CheckReceipt {
		if i.Fiscal != Unknown && i.Fiscal != Pending {
			return
		}
		i.Reason = e.Reason
		if e.State == Confirmed && (e.Document == nil || !e.Document.Valid(i.Drive)) || e.Ref != "" && (!ValidRef(e.Ref) || i.FiscalRef != "" && e.Ref != i.FiscalRef) {
			i.Reason = "mismatch"
			i.Fiscal = Unknown
			return
		}
		if ValidRef(e.Ref) {
			i.FiscalRef = e.Ref
		}
		switch e.State {
		case Confirmed:
			if i.FiscalRef != "" {
				d := *e.Document
				i.Document = &d
				i.Fiscal = Confirmed
			}
		case Pending, Failed:
			i.Fiscal = e.State
		default:
			i.Fiscal = Unknown
		}
		return
	}
	if i.Payment != Unknown && i.Payment != Pending {
		return
	}
	i.Reason = e.Reason
	if e.Ref != "" && (!ValidRef(e.Ref) || i.BankRef != "" && e.Ref != i.BankRef) {
		i.Payment = Unknown
		i.Reason = "mismatch"
		return
	}
	if ValidRef(e.Ref) {
		i.BankRef = e.Ref
	}
	i.Redirect = ""
	switch e.State {
	case Confirmed, Held, Pending:
		if i.BankRef == "" || (i.Operation.IsRefund() || i.BankDecision != "") && e.State == Held {
			i.Payment = Unknown
			return
		}
		i.Payment = e.State
		if e.State == Pending && !i.CancelRequested {
			i.Redirect = e.Redirect
		}
	case Failed, Cancelled:
		i.Payment = e.State
	default:
		i.Payment = Unknown
	}
}

// RetryReceipt is a separate, audited decision. Only the negative status of
// the provider's own pinned request can authorize it.
func (i *Intent) RetryReceipt() error {
	if i.Finished() || i.External || i.Fiscal != Failed || i.Payment != Confirmed || i.FiscalRef == "" || i.Reason != "not_registered" {
		return Blocked()
	}
	i.Attempt++
	i.FiscalRef = ""
	i.Reason = ""
	i.Fiscal = Ready
	return nil
}
