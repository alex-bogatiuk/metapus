// Package contract provides the Contract catalog.
// Contracts represent agreements between the organization and counterparties.
package contract

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// ContractType defines the type of contract.
type ContractType string

const (
	TypeSupply ContractType = "supply" // Supply contract (with supplier)
	TypeSale   ContractType = "sale"   // Sale contract (with customer)
	TypeOther  ContractType = "other"  // Other
)

// Contract represents a contract/agreement with a counterparty.
type Contract struct {
	entity.Catalog

	// CounterpartyID is the reference to the counterparty
	CounterpartyID id.ID `db:"counterparty_id" json:"counterpartyId" meta:"label:Контрагент,ref:counterparty" binding:"required"`

	// Type defines the contract type
	Type ContractType `db:"type" json:"type" meta:"label:Тип" binding:"required"`

	// CurrencyID is the optional currency for this contract
	CurrencyID *id.ID `db:"currency_id" json:"currencyId,omitempty" meta:"label:Валюта,ref:currency"`

	// ValidFrom is the first day of the contract
	ValidFrom *types.Date `db:"valid_from" json:"validFrom,omitempty" meta:"label:Дата начала"`

	// ValidTo is the last day of the contract, inclusive
	ValidTo *types.Date `db:"valid_to" json:"validTo,omitempty" meta:"label:Дата окончания"`

	// PaymentTermDays is the payment term in days
	PaymentTermDays int `db:"payment_term_days" json:"paymentTermDays" meta:"label:Срок оплаты (дн.)"`

	// Description is a detailed description
	Description *string `db:"description" json:"description,omitempty" meta:"label:Описание"`
}

// Validate implements entity.Validatable interface.
func (c *Contract) Validate(ctx context.Context) error {
	// Base catalog validation
	if err := c.Catalog.Validate(ctx); err != nil {
		return err
	}

	// CounterpartyID is required
	if id.IsNil(c.CounterpartyID) {
		return apperror.NewValidation("counterparty is required").
			WithDetail("field", "counterpartyId")
	}

	// Type validation
	if !isValidContractType(c.Type) {
		return apperror.NewValidation("invalid contract type").
			WithDetail("field", "type").
			WithDetail("value", string(c.Type))
	}

	// PaymentTermDays must be non-negative
	if c.PaymentTermDays < 0 {
		return apperror.NewValidation("payment term days must be non-negative").
			WithDetail("field", "paymentTermDays")
	}

	// ValidTo must be after ValidFrom
	if c.ValidFrom != nil && c.ValidTo != nil && c.ValidTo.Before(*c.ValidFrom) {
		return apperror.NewValidation("valid_to must be after valid_from").
			WithDetail("field", "validTo")
	}

	return nil
}

// --- Validation Helpers ---

func isValidContractType(t ContractType) bool {
	switch t {
	case TypeSupply, TypeSale, TypeOther:
		return true
	}
	return false
}
