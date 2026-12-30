// Package bank_account defines the банковский счёт catalog.
package bank_account

import (
	"context"
	"regexp"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "bank_account", Name: payments.BankAccount, Route: "bank-accounts", Table: "cat_bank_accounts",
	Kind: entity.CatalogKind, Owner: "organization", Code: entity.CodeRule{Prefix: "БС"},
	RLSDimensions: map[string]string{"organization": "owner_id"},
}

type BankAccount struct {
	entity.Catalog
	entity.Owned
	SBPAccountID         *id.ID  `db:"sbp_account_id" json:"sbpAccountId,omitempty" meta:"label:СБП (Т-Банк DEMO),ref:integration_account,copy:false"`
	CurrencyID           id.ID   `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	AccountNumber        string  `db:"account_number" json:"accountNumber" meta:"label:Номер счёта" binding:"required"`
	BIC                  *string `db:"bic" json:"bic,omitempty" meta:"label:БИК"`
	BankName             *string `db:"bank_name" json:"bankName,omitempty" meta:"label:Банк"`
	CorrespondentAccount *string `db:"correspondent_account" json:"correspondentAccount,omitempty" meta:"label:Корреспондентский счёт"`
}

func (BankAccount) EntityDefinition() entity.Definition { return Definition }
func (a *BankAccount) GetRLSDimensions() map[string]string {
	return map[string]string{"organization": a.OwnerID.String()}
}

func (a *BankAccount) Identity() payments.Identity {
	return payments.Identity{Owner: a.OwnerID, Currency: a.CurrencyID, Number: a.AccountNumber, BIC: a.BIC}
}

func (a *BankAccount) Validate(ctx context.Context) error {
	if err := a.Catalog.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(a.CurrencyID) {
		return apperror.NewValidation("Укажите валюту").WithDetail("field", "currencyId")
	}
	if len(a.AccountNumber) > 34 || !_identifier.MatchString(a.AccountNumber) {
		return apperror.NewValidation("Укажите номер счёта из 1–34 латинских букв и цифр").WithDetail("field", "accountNumber")
	}
	if a.BIC != nil && (len(*a.BIC) > 11 || !_identifier.MatchString(*a.BIC)) {
		return apperror.NewValidation("Укажите БИК из 1–11 латинских букв и цифр").WithDetail("field", "bic")
	}
	return nil
}

var _identifier = regexp.MustCompile("^[A-Z0-9]+$")

func normalize(value string) string { return strings.ToUpper(strings.ReplaceAll(value, " ", "")) }
func (a *BankAccount) Normalize() {
	a.AccountNumber = normalize(a.AccountNumber)
	if a.BIC != nil {
		value := normalize(*a.BIC)
		a.BIC = nil
		if value != "" {
			a.BIC = &value
		}
	}
}
