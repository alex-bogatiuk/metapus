package platformcontent

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
)

// The exchange rate register names the key of its permissions, so an
// accumulation register cannot share register:exchange_rate:read.
func TestExchangeRateRegisterNamesItsKey(t *testing.T) {
	var route v1.KeyedRegisterRoute = &ExchangeRateRegisterRegistration{}
	require.Equal(t, "exchange_rate", route.RegisterKey())
	require.Equal(t, "register:"+route.RegisterKey()+":read", exchangeRateRead)
}
