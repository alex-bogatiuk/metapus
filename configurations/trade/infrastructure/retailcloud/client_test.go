package retailcloud

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/stretchr/testify/require"
)

type testResponse string

func (r testResponse) RoundTrip(_ *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(r)))}, nil
}

func TestBankEvidence(t *testing.T) {
	i := fiscal.Intent{Request: fiscal.Request{Receipt: id.New(), Card: 123}}
	c := client{http: &http.Client{}}
	for _, tc := range []struct {
		value, redirect string
		test            bool
		state           fiscal.State
		allowed         bool
	}{
		{"1.23", "https://yookassa.ru/pay", true, fiscal.Pending, true},
		{"1.23", "https://yookassa.ru.attacker.test/pay", true, fiscal.Pending, false},
		{"1.23", "https://yookassa.ru/pay", false, fiscal.Unknown, false},
		{"1.24", "https://yookassa.ru/pay", true, fiscal.Unknown, false},
	} {
		c.http.Transport = testResponse(fmt.Sprintf(`{"test":%t,"id":"bank-1","amount":{"value":"%s","currency":"RUB"},"status":"pending","description":"Metapus %s","payment_method":{"type":"bank_card"},"confirmation":{"confirmation_url":"%s"}}`, tc.test, tc.value, i.Receipt, tc.redirect))
		e := c.payment(t.Context(), i, fiscal.CheckPayment, "bank-1")
		require.Equal(t, tc.state, e.State)
		require.Equal(t, tc.allowed, e.Redirect != "")
	}
}
func TestUnpinnedRefusalNeverAuthorizesRetry(t *testing.T) {
	i := fiscal.Intent{Request: fiscal.Request{Receipt: id.New(), Cash: 1}, Result: fiscal.Result{Payment: fiscal.Confirmed, Fiscal: fiscal.Unknown}}
	c := client{http: &http.Client{Transport: testResponse(`{"Success":true,"Model":"Error"}`)}}
	e := c.receipt(t.Context(), i, fiscal.CheckReceipt, "wrong-ticket")
	require.Equal(t, fiscal.Unknown, e.State)
	i.Complete(fiscal.CheckReceipt, e)
	require.Error(t, i.RetryReceipt())
	require.Error(t, i.Begin(fiscal.Register, ""))
	require.False(t, equal([]byte("1.11"), []byte("1.10")))
	require.True(t, equal([]byte("0.10"), []byte(`"0.1"`)))
}
