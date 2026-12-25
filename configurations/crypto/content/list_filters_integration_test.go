//go:build integration

package content

import (
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

type listSigners struct {
	crypto.MoneyMovementApprovalSignerProvider
}

func TestEveryOfferedFilterApplies(t *testing.T) {
	sdktest.CheckFilters(t, Crypto(Services{MoneyMovementSigners: listSigners{}}))
}
