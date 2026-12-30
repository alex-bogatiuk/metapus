// Package billing matches independent evidence against an issued invoice.
package billing

import (
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	Unknown   = "unknown"
	Pending   = "pending"
	Confirmed = "confirmed"
	Canceled  = "canceled"
	Expired   = "expired"
)

type Request struct {
	Invoice, ID, Account              id.ID
	Merchant, Payment, Payload, State string
	Amount                            types.MinorUnits
	Expires                           time.Time
	ConfirmedAt                       *time.Time
	Notified                          bool
}

func (r Request) Link(now time.Time) string {
	if r.State == Pending && now.Before(r.Expires) && ValidLink(r.Payload, r.Amount) {
		return r.Payload
	}
	return ""
}

var _qrPath = regexp.MustCompile("^/[a-zA-Z0-9_-]{8,128}$")
var _bank = regexp.MustCompile("^[0-9]{12}$")
var _crc = regexp.MustCompile("^[a-fA-F0-9]{4}$")
var _payment = regexp.MustCompile("^[1-9][0-9]{0,19}$")

func ValidPayment(s string) bool { return _payment.MatchString(s) }
func ValidLink(raw string, amount types.MinorUnits) bool {
	u, err := url.Parse(raw)
	if err != nil || amount <= 0 || len(raw) > 1024 || u.Scheme != "https" || u.Host != "qr.nspk.ru" || u.User != nil || u.Fragment != "" || u.RawPath != "" || !_qrPath.MatchString(u.Path) {
		return false
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil || values.Get("type") != "02" || values.Get("cur") != "RUB" || values.Get("sum") != strconv.FormatInt(int64(amount), 10) || !_bank.MatchString(values.Get("bank")) || !_crc.MatchString(values.Get("crc")) {
		return false
	}
	for k, v := range values {
		switch k {
		case "type", "bank", "sum", "cur", "crc":
			if len(v) != 1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
func (r Request) Terminal() bool {
	return r.State == Confirmed || r.State == Canceled || r.State == Expired
}
func Conflict() error {
	return apperror.NewValidation("Проверьте реквизиты, сумму, основание и идентификаторы операции. Зачёт остановлен")
}
func Locked() error {
	return apperror.NewValidation("Документ связан со сверкой. Изменение или отмена недоступны")
}

type Line struct {
	Key, Digest, Account, RecipientINN, PayerINN, Payment, Invoice, Number string
	Date                                                                   time.Time
	Amount                                                                 types.MinorUnits
}
type Match struct {
	Receipt    id.ID            `json:"receiptId"`
	Amount     types.MinorUnits `json:"amount"`
	Number     string           `json:"number"`
	Request    *id.ID           `json:"-"`
	Key        string           `json:"-"`
	Digest     string           `json:"-"`
	Reconciled bool             `json:"reconciled"`
	Manual     bool             `json:"manual"`
}
type Snapshot struct {
	Request *Request
	Matches []Match
}

func (s Snapshot) Paid() types.MinorUnits {
	var paid types.MinorUnits
	for _, m := range s.Matches {
		paid += m.Amount
	}
	return paid
}

// Resolve never treats amount alone as identity. Once an SBP request has
// been issued, an unidentified transfer requires explicit pairing with it.
func (s Snapshot) Resolve(line *Line, manual bool, invoice, account, inn, payer string) (*Match, error) {
	r := s.Request
	if line != nil {
		if payer == "" || line.PayerINN != payer || line.Account != account || inn == "" || line.RecipientINN != inn || line.Invoice != "" && line.Invoice != invoice {
			return nil, Conflict()
		}
		for _, m := range s.Matches {
			if m.Key == line.Key {
				if m.Digest != line.Digest {
					return nil, Conflict()
				}
				return &m, nil
			}
		}
		if r == nil {
			if line.Payment != "" || line.Invoice == "" && !manual {
				return nil, Conflict()
			}
			return nil, nil
		}
		if line.Amount != r.Amount || line.Payment != r.Payment && (line.Payment != "" || !manual || line.Invoice == "") {
			return nil, Conflict()
		}
	}
	if r == nil || r.State != Confirmed || r.ConfirmedAt == nil || !ValidPayment(r.Payment) {
		return nil, apperror.NewValidation("Сначала проверьте подтверждение платежа в банке")
	}
	for _, m := range s.Matches {
		if m.Request != nil && *m.Request == r.ID {
			if line != nil && m.Key != "" {
				return nil, Conflict()
			}
			return &m, nil
		}
	}
	return nil, nil
}
