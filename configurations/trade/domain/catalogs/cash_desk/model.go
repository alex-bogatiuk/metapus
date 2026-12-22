// Package cash_desk defines the касса catalog.
package cash_desk

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "cash_desk", Name: payments.CashDesk, Route: "cash-desks", Table: "cat_cash_desks",
	Kind: entity.CatalogKind, Owner: "organization", Code: entity.CodeRule{Prefix: "К"},
	RLSDimensions: map[string]string{"organization": "owner_id"},
}

type CashDesk struct {
	entity.Catalog
	entity.Owned
	CurrencyID id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
}

func (CashDesk) EntityDefinition() entity.Definition { return Definition }
func (a *CashDesk) GetRLSDimensions() map[string]string {
	return map[string]string{"organization": a.OwnerID.String()}
}

func (a *CashDesk) Identity() payments.Identity {
	return payments.Identity{Owner: a.OwnerID, Currency: a.CurrencyID}
}

func (a *CashDesk) Validate(ctx context.Context) error {
	if err := a.Catalog.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(a.CurrencyID) {
		return apperror.NewValidation("Укажите валюту").WithDetail("field", "currencyId")
	}
	return nil
}
