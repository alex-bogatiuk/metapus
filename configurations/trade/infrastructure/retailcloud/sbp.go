package retailcloud

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
)

const SBPProvider integrations.Provider = "tbank_sbp"

var _demo = regexp.MustCompile("^[0-9]{1,60}DEMO$")

type SBP struct{ c *client }

func (s SBP) Merchant() string { return s.c.login }
func ConnectSBP(ctx context.Context, account id.ID) (SBP, error) {
	return connect(ctx, account, true)
}

// CheckSBPBinding also runs during a read-only preview. Never disclose a
// previously issued QR after the integration account changed terminals.
func CheckSBPBinding(ctx context.Context, r billing.Request, lock bool) error {
	bank, err := connect(ctx, r.Account, lock)
	if err != nil || bank.Merchant() != r.Merchant {
		return billing.Conflict()
	}
	return nil
}

func connect(ctx context.Context, account id.ID, lock bool) (SBP, error) {
	fail := apperror.NewValidation("Проверьте тестовое подключение СБП Т-Банка")
	check := catalog_repo.RequireUsableAccount
	if lock {
		check = catalog_repo.LockUsableAccount
	}
	if check(ctx, account, SBPProvider) != nil {
		return SBP{}, fail
	}
	creds, err := catalog_repo.AccountCredentials(ctx, account)
	if err != nil {
		return SBP{}, fail
	}
	login, _ := creds.Key("login")
	secret, _ := creds.Key("secret")
	if !_demo.MatchString(login) || secret == "" {
		return SBP{}, fail
	}
	return SBP{&client{http: transport(), login: login, secret: secret}}, nil
}

// T-Bank signs the lexical values of top-level scalars, sorted by key.
func token(values map[string]string, password string) string {
	fields := maps.Clone(values)
	delete(fields, "Token")
	fields["Password"] = password
	h := sha256.New()
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		h.Write([]byte(fields[k]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

type scalars map[string]string

func decodeScalars(data []byte) (scalars, error) {
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) != nil {
		return nil, billing.Conflict()
	}
	values := make(scalars, len(raw))
	for k, v := range raw {
		if len(v) == 0 || k == "Password" {
			return nil, billing.Conflict()
		}
		switch v[0] {
		case '[', '{':
			continue
		case '"':
			var str string
			if json.Unmarshal(v, &str) != nil {
				return nil, billing.Conflict()
			}
			values[k] = str
		default:
			values[k] = string(v)
		}
	}
	return values, nil
}

type Notice struct {
	fields  scalars
	Request id.ID
}

func ParseNotice(data []byte) (Notice, error) {
	f, err := decodeScalars(data)
	if err != nil {
		return Notice{}, err
	}
	uid, err := id.Parse(f["OrderId"])
	if err != nil || !billing.ValidPayment(f["PaymentId"]) || len(f["Token"]) != 64 {
		return Notice{}, billing.Conflict()
	}
	return Notice{f, uid}, nil
}
func (s SBP) Verify(n Notice, r billing.Request) bool {
	f := n.fields
	return r.ID == n.Request && r.Merchant == s.Merchant() && f["TerminalKey"] == r.Merchant && f["PaymentId"] == r.Payment && f["Amount"] == strconv.FormatInt(int64(r.Amount), 10) && subtle.ConstantTimeCompare([]byte(token(f, s.c.secret)), []byte(f["Token"])) == 1
}
func (s SBP) post(ctx context.Context, path string, fields scalars) (scalars, []byte, error) {
	fields["TerminalKey"] = s.Merchant()
	fields["Token"] = token(fields, s.c.secret)
	body := make(map[string]any, len(fields))
	for k, v := range fields {
		body[k] = v
	}
	if amount, ok := fields["Amount"]; ok {
		n, err := strconv.ParseInt(amount, 10, 64)
		if err != nil || n < 1000 {
			return nil, nil, billing.Conflict()
		}
		body["Amount"] = n
	}
	var raw json.RawMessage
	// The terminal password is used only for Token, never as HTTP credentials.
	if !call(ctx, &client{http: s.c.http}, http.MethodPost, "https://securepay.tinkoff.ru/v2/"+path, "", body, &raw) {
		return nil, nil, apperror.NewValidation("Нет ответа банка. Проверьте исходную операцию")
	}
	f, err := decodeScalars(raw)
	if err != nil || f["Success"] != "true" || f["ErrorCode"] != "0" || f["TerminalKey"] != s.Merchant() {
		return nil, nil, billing.Conflict()
	}
	return f, raw, nil
}
func (s SBP) lookup(ctx context.Context, r billing.Request) (string, error) {
	f, raw, err := s.post(ctx, "CheckOrder", scalars{"OrderId": r.ID.String()})
	if err != nil {
		return "", err
	}
	var res struct {
		Payments []json.RawMessage `json:"Payments"`
	}
	if f["OrderId"] != r.ID.String() || json.Unmarshal(raw, &res) != nil || len(res.Payments) != 1 {
		return "", billing.Conflict()
	}
	p, err := decodeScalars(res.Payments[0])
	if err != nil || !billing.ValidPayment(p["PaymentId"]) {
		return "", billing.Conflict()
	}
	return p["PaymentId"], nil
}

// Execute runs outside transactions. Only the transaction which inserted the
// request can call Init. A lost Init response is recovered via CheckOrder.
func (s SBP) Execute(ctx context.Context, r billing.Request, create bool) (billing.Request, error) {
	if r.Merchant != s.Merchant() {
		return r, billing.Conflict()
	}
	amount := strconv.FormatInt(int64(r.Amount), 10)
	if create {
		f, _, err := s.post(ctx, "Init", scalars{"OrderId": r.ID.String(), "Amount": amount, "PayType": "O", "RedirectDueDate": r.Expires.Format("2006-01-02T15:04:05-07:00")})
		if err != nil {
			return r, err
		}
		if f["OrderId"] != r.ID.String() || f["Amount"] != amount || !billing.ValidPayment(f["PaymentId"]) || f["Status"] != "NEW" {
			return r, billing.Conflict()
		}
		r.Payment = f["PaymentId"]
	} else {
		if r.Payment == "" {
			payment, err := s.lookup(ctx, r)
			if err != nil {
				return r, err
			}
			r.Payment = payment
		}
		f, _, err := s.post(ctx, "GetState", scalars{"PaymentId": r.Payment})
		if err != nil {
			return r, err
		}
		if f["OrderId"] != r.ID.String() || f["Amount"] != amount || f["PaymentId"] != r.Payment {
			return r, billing.Conflict()
		}
		switch f["Status"] {
		case "CONFIRMED":
			if r.Payload == "" || f["Pan"] != "" || f["CardId"] != "" && f["CardId"] != "0" {
				return r, billing.Conflict()
			}
			r.State = billing.Confirmed
		case "CANCELED", "REJECTED", "AUTH_FAIL":
			r.State = billing.Canceled
		case "DEADLINE_EXPIRED":
			r.State = billing.Expired
		case "NEW", "FORM_SHOWED", "AUTHORIZING", "AUTHORIZED", "CONFIRMING":
			r.State = billing.Pending
		default:
			return r, billing.Conflict()
		}
		if r.Terminal() || r.Payload != "" || !time.Now().Before(r.Expires) {
			return r, nil
		}
	}
	f, _, err := s.post(ctx, "GetQr", scalars{"PaymentId": r.Payment, "DataType": "PAYLOAD", "PaymentMethod": "SBP"})
	if err != nil {
		return r, err
	}
	payload := f["Data"]
	if !billing.ValidLink(payload, r.Amount) || f["PaymentId"] != r.Payment || f["OrderId"] != "" && f["OrderId"] != r.ID.String() {
		return r, billing.Conflict()
	}
	r.State, r.Payload = billing.Pending, payload
	return r, nil
}
