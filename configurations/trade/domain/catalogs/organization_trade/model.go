// Package organization_trade is the trade base's extension of the platform's
// organizations (cat_organizations__trade): EDO account, EDO participant ID,
// sole-trader OGRNIP assignment date and closing document defaults.
package organization_trade

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// DefaultClosingFunction selects the default primary closing document kind for an organization.
type DefaultClosingFunction string

const (
	FuncSF   DefaultClosingFunction = "sf"
	FuncUPD1 DefaultClosingFunction = "upd_1"
	FuncUPD2 DefaultClosingFunction = "upd_2"
)

// OrganizationTrade holds the trade closing-document and EDO requisites of an organization.
type OrganizationTrade struct {
	EDOAccountID              *id.ID                 `db:"edo_account_id" json:"edoAccountId,omitempty" meta:"label:Аккаунт ЭДО,ref:integration_account"`
	EDOParticipantID          string                 `db:"edo_participant_id" json:"edoParticipantId" meta:"label:Идентификатор ЭДО"`
	OGRNIPDate                *types.Date            `db:"ogrnip_date" json:"ogrnipDate,omitempty" meta:"label:Дата присвоения ОГРНИП"`
	DefaultClosingFunction    DefaultClosingFunction `db:"default_closing_function" json:"defaultClosingFunction" meta:"label:Закрывающий документ по умолчанию"`
	AutoIssueOnWorkOrderClose bool                   `db:"auto_issue_on_work_order_close" json:"autoIssueOnWorkOrderClose" meta:"label:Оформлять УПД/СФ при закрытии заказ-наряда"`
}

// Validate checks the field formats before writing.
func (e *OrganizationTrade) Validate(_ context.Context) error {
	e.EDOParticipantID = strings.TrimSpace(e.EDOParticipantID)
	e.DefaultClosingFunction = DefaultClosingFunction(strings.TrimSpace(string(e.DefaultClosingFunction)))
	if e.EDOAccountID != nil && id.IsNil(*e.EDOAccountID) {
		return apperror.NewValidation("Выберите аккаунт ЭДО или оставьте поле пустым").WithDetail("field", "edoAccountId")
	}
	if len(e.EDOParticipantID) > 64 {
		return apperror.NewValidation("Идентификатор участника ЭДО не должен превышать 64 символа").WithDetail("field", "edoParticipantId")
	}
	if strings.ContainsAny(e.EDOParticipantID, " \t\r\n/\\") {
		return apperror.NewValidation("Идентификатор участника ЭДО не должен содержать пробелы или слеши").WithDetail("field", "edoParticipantId")
	}
	switch e.DefaultClosingFunction {
	case "", FuncSF, FuncUPD1, FuncUPD2:
	default:
		return apperror.NewValidation("Недопустимый вид закрывающего документа по умолчанию").WithDetail("field", "defaultClosingFunction")
	}
	return nil
}
