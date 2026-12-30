// Package counterparty_trade is the trade base's extension of the platform's
// counterparties (cat_counterparties__trade): EDO participant ID and sole-trader
// OGRNIP assignment date required by Government Decree 1137 (rev. 26 of 23.01.2026).
package counterparty_trade

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CounterpartyTrade holds EDO and sole-trader requisites of a counterparty.
type CounterpartyTrade struct {
	EDOParticipantID string      `db:"edo_participant_id" json:"edoParticipantId" meta:"label:Идентификатор ЭДО"`
	OGRNIPDate       *types.Date `db:"ogrnip_date" json:"ogrnipDate,omitempty" meta:"label:Дата присвоения ОГРНИП"`
}

// Validate checks the field formats before writing.
func (e *CounterpartyTrade) Validate(_ context.Context) error {
	e.EDOParticipantID = strings.TrimSpace(e.EDOParticipantID)
	if len(e.EDOParticipantID) > 64 {
		return apperror.NewValidation("Идентификатор участника ЭДО не должен превышать 64 символа").WithDetail("field", "edoParticipantId")
	}
	if strings.ContainsAny(e.EDOParticipantID, " \t\r\n/\\") {
		return apperror.NewValidation("Идентификатор участника ЭДО не должен содержать пробелы или слеши").WithDetail("field", "edoParticipantId")
	}
	return nil
}
