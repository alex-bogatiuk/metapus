package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/checkout"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto"
)

// Services are crypto-configuration dependencies that some document
// registrations need beyond the platform v1.DocumentDeps. A zero value is
// valid: checkout indexing is skipped and approvals have no signer provider.
type Services struct {
	// CheckoutRefs owns customer-facing public checkout references.
	CheckoutRefs *checkout.Service
	// MoneyMovementSigners signs and verifies withdrawal approval artifacts.
	MoneyMovementSigners crypto.MoneyMovementApprovalSignerProvider
	// PolicyServer decides who approves money movements at stage 2 (P001).
	PolicyServer cryptoapp.PolicyServerLink
}
