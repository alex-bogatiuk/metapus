package retailcloud

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestSBPChannels(t *testing.T) {
	require.Equal(t, map[string]string{"shop": "one", "service": "two"}, channelMap("shop=one,service=two"))
	for _, raw := range []string{"", "shop=", "=tenant", "shop=one,shop=two", "shop=one,other"} {
		require.Empty(t, channelMap(raw))
	}
}

func TestSBPNotice(t *testing.T) {
	bank := SBP{&client{login: "123DEMO", secret: "fixture"}}
	request := billing.Request{ID: id.New(), Merchant: bank.Merchant(), Payment: "1234", Amount: 1234}
	f := scalars{"TerminalKey": request.Merchant, "OrderId": request.ID.String(), "PaymentId": "1234", "Amount": "1234", "Success": "true", "Status": "CONFIRMED"}
	raw := fmt.Sprintf(`{"OrderId":"%s","PaymentId":1234,"TerminalKey":"123DEMO","Amount":1234,"Success":true,"Status":"CONFIRMED","DATA":{"internal":"nested"},"Token":"%s"}`, request.ID, token(f, "fixture"))
	n, err := ParseNotice([]byte(raw))
	require.NoError(t, err)
	require.True(t, bank.Verify(n, request))
	for _, key := range []string{"Amount", "TerminalKey", "PaymentId", "Status", "Token"} {
		original := n.fields[key]
		n.fields[key] += "1"
		require.False(t, bank.Verify(n, request))
		n.fields[key] = original
	}
	for _, bad := range []string{strings.Replace(raw, `"PaymentId":`, `"PaymentId":999,"PaymentId":`, 1), strings.Replace(raw, `"Success":`, `"Password":"x","Success":`, 1), raw + "{}"} {
		_, err = ParseNotice([]byte(bad))
		require.Error(t, err)
	}
}
