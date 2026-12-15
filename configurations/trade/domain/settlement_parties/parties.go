// Package settlement_parties checks the parties and contract a trade document uses.
package settlement_parties

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

const (
	CodeMultipleDefaultOrganizations = "TRADE_MULTIPLE_DEFAULT_ORGANIZATIONS"
	CodeInvalidOrganization          = "TRADE_INVALID_ORGANIZATION"
	CodeInvalidContract              = "TRADE_INVALID_CONTRACT"
)

const (
	Sale   = "sale"
	Supply = "supply"
	_other = "other"
)

// Reader holds the selected organizations and contract stable until the
// caller's document transaction completes.
type Reader interface {
	DefaultOrganizations(ctx context.Context) ([]id.ID, error)
	HasActiveOrganization(ctx context.Context, organization id.ID) (bool, error)
	ActiveContract(ctx context.Context, contract id.ID) (*Contract, error)
}

// Contract is the part of an active contract relevant to settlements.
type Contract struct {
	CounterpartyID id.ID
	CurrencyID     *id.ID
	Kind           string
}

// Parties holds the references used to validate a document's settlements.
type Parties struct {
	OrganizationID *id.ID
	PayerID        *id.ID
	ContractID     *id.ID
	CounterpartyID id.ID
	CurrencyID     id.ID
	ContractKind   string
}

// Document opts into settlement checks when posted. A base or add-on document
// implements it to have its organization and contract checked in the posting
// transaction.
type Document interface {
	SettlementParties() Parties
}

// DefaultOrganizationDocument is a Document that takes the default
// organization when created without one. SetOrganizationID assigns it by value.
type DefaultOrganizationDocument interface {
	Document
	SetOrganizationID(id.ID)
}

// OrganizationDimension is the security dimension of an organization: a
// profile limits the documents and the settlement and money registers of the
// organizations it lists.
const OrganizationDimension = "organization"

// OrganizationDimensions leaves the organization unscoped until the document
// service has a value, including when a hidden field is restored on update.
func OrganizationDimensions(organization *id.ID) map[string]string {
	if organization == nil || id.IsNil(*organization) {
		return map[string]string{}
	}
	return map[string]string{OrganizationDimension: organization.String()}
}

// ValidateReferences checks the document's references without reading storage.
func ValidateReferences(organization, payer, contract *id.ID) error {
	if err := ValidateOrganizationReference(organization); err != nil {
		return err
	}
	return ValidateOptionalReferences(payer, contract)
}

// ValidateOrganizationReference requires a nonzero organization reference.
func ValidateOrganizationReference(organization *id.ID) error {
	if organization == nil || id.IsNil(*organization) {
		return organizationRequired()
	}
	return nil
}

// ValidateOptionalReferences rejects zero IDs before a default is resolved.
func ValidateOptionalReferences(payer, contract *id.ID) error {
	if payer != nil && id.IsNil(*payer) {
		return apperror.NewValidation("Укажите плательщика или очистите поле").WithDetail("field", "payer_id")
	}
	if contract != nil && id.IsNil(*contract) {
		return apperror.NewValidation("Укажите договор или очистите поле").WithDetail("field", "contract_id")
	}
	return nil
}

func organizationRequired() *apperror.AppError {
	return apperror.NewValidation("Укажите организацию").WithDetail("field", "organization_id")
}

// DefaultOrganization finds the organization for a new document.
func DefaultOrganization(ctx context.Context, reader Reader) (*id.ID, error) {
	organizations, err := reader.DefaultOrganizations(ctx)
	if err != nil {
		return nil, err
	}
	switch len(organizations) {
	case 0:
		return nil, organizationRequired()
	case 1:
		return &organizations[0], nil
	default:
		return nil, apperror.NewBusinessRule(CodeMultipleDefaultOrganizations, "Основных организаций несколько — укажите организацию")
	}
}

// Check validates the references, then reads the organization and contract
// in that order. The contract, if present, must suit the settlement party.
func Check(ctx context.Context, reader Reader, parties Parties) error {
	if err := ValidateReferences(parties.OrganizationID, parties.PayerID, parties.ContractID); err != nil {
		return err
	}

	active, err := reader.HasActiveOrganization(ctx, *parties.OrganizationID)
	if err != nil {
		return err
	}
	if !active {
		return apperror.NewBusinessRule(CodeInvalidOrganization, "Выберите действующую организацию")
	}
	return CheckContract(ctx, reader, parties)
}

// CheckContract checks the contract after the references are validated and
// an active organization has been locked in the document transaction.
func CheckContract(ctx context.Context, reader Reader, parties Parties) error {
	if parties.ContractID == nil {
		return nil
	}
	if err := ValidateOptionalReferences(nil, parties.ContractID); err != nil {
		return err
	}

	contract, err := reader.ActiveContract(ctx, *parties.ContractID)
	if err != nil {
		return err
	}
	if contract == nil ||
		contract.CounterpartyID != parties.CounterpartyID ||
		(contract.Kind != parties.ContractKind && contract.Kind != _other) ||
		(contract.CurrencyID != nil && *contract.CurrencyID != parties.CurrencyID) {
		return apperror.NewBusinessRule(CodeInvalidContract, "Договор не подходит для расчётов по документу")
	}
	return nil
}
