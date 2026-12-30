package retailcloud

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// The provider accepts RUB only. Its scale is checked at checkout.
func rub(n types.MinorUnits) string {
	v := "00" + strconv.FormatInt(int64(n), 10)
	p := len(v) - 2
	whole := strings.TrimLeft(v[:p], "0")
	if whole == "" {
		whole = "0"
	}
	return whole + "." + v[p:]
}

type amount struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}
type method struct {
	Type string `json:"type"`
}
type redirect struct {
	Type      string `json:"type"`
	ReturnURL string `json:"return_url"`
}
type charge struct {
	Amount       amount   `json:"amount"`
	Description  string   `json:"description"`
	Capture      bool     `json:"capture"`
	Method       method   `json:"payment_method_data"`
	Confirmation redirect `json:"confirmation"`
}
type refund struct {
	Amount      amount `json:"amount"`
	Description string `json:"description"`
	Payment     string `json:"payment_id"`
}
type response struct {
	ID           string `json:"id"`
	Amount       amount `json:"amount"`
	Status       string `json:"status"`
	Test         bool   `json:"test"`
	Paid         bool   `json:"paid"`
	Description  string `json:"description"`
	Payment      string `json:"payment_id"`
	Method       method `json:"payment_method"`
	Confirmation struct {
		URL string `json:"confirmation_url"`
	} `json:"confirmation"`
}

func (c *client) payment(ctx context.Context, i fiscal.Intent, s fiscal.Step, ref string) fiscal.Evidence {
	const base = "https://api.yookassa.ru/v3/"
	path := base + "payments"
	if i.Operation.IsRefund() {
		path = base + "refunds"
	}
	key := i.Receipt.String() + "-" + string(s)
	description := "Metapus " + i.Receipt.String()
	a := amount{rub(i.Card), "RUB"}
	var res response
	var ok bool
	if ref == "" {
		ref = i.BankRef
	}
	switch s {
	case fiscal.Pay:
		if i.Operation.IsRefund() {
			ok = call(ctx, c, http.MethodPost, path, key, refund{a, description, i.OriginalPayment}, &res)
		} else {
			ok = call(ctx, c, http.MethodPost, path, key, charge{a, description, false, method{"bank_card"}, redirect{"redirect", c.returnURL}}, &res)
		}
	case fiscal.CheckPayment:
		if !fiscal.ValidRef(ref) {
			return uncertain("reference")
		}
		ok = call(ctx, c, http.MethodGet, path+"/"+ref, "", struct{}{}, &res)
	case fiscal.Cancel, fiscal.Capture:
		if !fiscal.ValidRef(i.BankRef) || i.Operation.IsRefund() {
			return uncertain("reference")
		}
		ok = call(ctx, c, http.MethodPost, path+"/"+i.BankRef+"/"+string(s), key, struct{}{}, &res)
	}
	if !ok {
		return uncertain("connection")
	}
	if !fiscal.ValidRef(res.ID) || ref != "" && ref != res.ID || res.Amount != a || res.Description != description ||
		i.Operation.IsRefund() && res.Payment != i.OriginalPayment || !i.Operation.IsRefund() && (!res.Test || res.Method.Type != "bank_card") {
		return uncertain("mismatch")
	}
	e := fiscal.Evidence{Ref: res.ID}
	switch res.Status {
	case "succeeded":
		if !res.Paid && !i.Operation.IsRefund() {
			return uncertain("mismatch")
		}
		e.State = fiscal.Confirmed
	case "waiting_for_capture":
		if !res.Paid || s == fiscal.Capture || s == fiscal.Cancel {
			return uncertain("mismatch")
		}
		e.State = fiscal.Held
	case "canceled":
		e.State = fiscal.Cancelled
	case "pending":
		e.State = fiscal.Pending
		u, err := url.Parse(res.Confirmation.URL)
		if err == nil && u.Scheme == "https" && u.User == nil && (u.Host == "yookassa.ru" || strings.HasSuffix(u.Host, ".yookassa.ru")) {
			e.Redirect = u.String()
		}
	default:
		return uncertain("status")
	}
	return e
}
