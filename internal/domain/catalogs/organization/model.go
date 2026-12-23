// Package organization provides the Organization catalog.
package organization

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

// Organization represents a legal entity or business unit.
type Organization struct {
	entity.Catalog

	// ── Requisites ──────────────────────────────────────────────────────
	FullName *string `db:"full_name" json:"fullName,omitempty" meta:"label:Полное наименование"`
	INN      *string `db:"inn" json:"inn,omitempty" meta:"label:ИНН,group:Реквизиты"`
	KPP      *string `db:"kpp" json:"kpp,omitempty" meta:"label:КПП,group:Реквизиты"`
	OGRN     *string `db:"ogrn" json:"ogrn,omitempty" meta:"label:ОГРН,group:Реквизиты"`

	// ── Addresses ──────────────────────────────────────────────────────
	LegalAddress  *string `db:"legal_address" json:"legalAddress,omitempty" meta:"label:Юридический адрес,group:Реквизиты"`
	ActualAddress *string `db:"actual_address" json:"actualAddress,omitempty" meta:"label:Фактический адрес,group:Реквизиты"`

	// ── Contacts ────────────────────────────────────────────────────────
	Phone   *string `db:"phone" json:"phone,omitempty" meta:"label:Телефон,group:Контакты"`
	Email   *string `db:"email" json:"email,omitempty" meta:"label:Email,group:Контакты"`
	Website *string `db:"website" json:"website,omitempty" meta:"label:Вебсайт,group:Контакты"`

	IsDefault bool `db:"is_default" json:"isDefault" meta:"label:Основная"`

	// ── Responsible persons ─────────────────────────────────────────────
	Director   *string `db:"director" json:"director,omitempty" meta:"label:Руководитель,group:Ответственные"`
	Accountant *string `db:"accountant" json:"accountant,omitempty" meta:"label:Главный бухгалтер,group:Ответственные"`

	// ── Accounting policy ───────────────────────────────────────────────
	VatPayer bool `db:"vat_payer" json:"vatPayer" meta:"label:Плательщик НДС,group:Учётная политика"`
}

// NewOrganization creates a new Organization with required fields.
func NewOrganization(code, name string) *Organization {
	return &Organization{
		Catalog: entity.NewCatalog(code, name),
	}
}

// normalize stores empty optional requisites as absent.
func (o *Organization) normalize() {
	for _, field := range []**string{&o.FullName, &o.INN, &o.KPP, &o.OGRN, &o.LegalAddress, &o.ActualAddress,
		&o.Phone, &o.Email, &o.Website, &o.Director, &o.Accountant} {
		if *field != nil && **field == "" {
			*field = nil
		}
	}
}

// Validate implements entity.Validatable interface.
func (o *Organization) Validate(ctx context.Context) error {
	return o.Catalog.Validate(ctx)
}
