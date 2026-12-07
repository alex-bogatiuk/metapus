// Package contract exposes the platform's counterparty contracts.
package contract

import core "github.com/alex-bogatiuk/metapus/internal/domain/catalogs/contract"

// Contract is the platform's contract with a counterparty; ContractType is
// its kind.
type (
	Contract     = core.Contract
	ContractType = core.ContractType
)

// Contract kinds.
const (
	TypeSupply = core.TypeSupply
	TypeSale   = core.TypeSale
	TypeOther  = core.TypeOther
)
