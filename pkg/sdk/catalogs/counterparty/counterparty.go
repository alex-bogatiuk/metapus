// Package counterparty exposes the platform's counterparties catalog.
package counterparty

import core "github.com/alex-bogatiuk/metapus/internal/domain/catalogs/counterparty"

// Counterparty is a business partner; CounterpartyType and LegalForm classify it.
type (
	Counterparty     = core.Counterparty
	CounterpartyType = core.CounterpartyType
	LegalForm        = core.LegalForm
)

// Counterparty types.
const (
	TypeCustomer = core.TypeCustomer
	TypeSupplier = core.TypeSupplier
	TypeBoth     = core.TypeBoth
	TypeOther    = core.TypeOther
)

// Counterparty legal forms.
const (
	LegalIndividual = core.LegalIndividual
	LegalSoleTrader = core.LegalSoleTrader
	LegalCompany    = core.LegalCompany
	LegalGovernment = core.LegalGovernment
)
