// Package work_schedule defines cyclic shift templates with an optional IANA time zone.
package work_schedule

import (
	"context"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "work_schedule", Name: "WorkSchedule", Route: "work-schedules", Table: "cat_work_schedules",
	Kind: entity.CatalogKind, Code: entity.CodeRule{Prefix: "SCH"},
}

// _defaultAnchor is a Monday used when a schedule omits AnchorDate.
var _defaultAnchor = types.DateOf(time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.UTC)

type WorkSchedule struct {
	entity.Catalog
	// TimeZone is an optional IANA time zone name (e.g. "Europe/Moscow").
	// Empty inherits the tenant's time zone.
	TimeZone   string     `db:"time_zone" json:"timeZone" meta:"label:Часовой пояс (IANA)" binding:"omitempty,max=64"`
	CycleDays  int        `db:"cycle_days" json:"cycleDays" meta:"label:Дней в цикле,default:7"`
	AnchorDate types.Date `db:"anchor_date" json:"anchorDate" meta:"label:Опорная дата цикла"`
}

func (WorkSchedule) EntityDefinition() entity.Definition { return Definition }

func (s *WorkSchedule) Validate(ctx context.Context) error {
	if err := s.Catalog.Validate(ctx); err != nil {
		return err
	}
	s.TimeZone = strings.TrimSpace(s.TimeZone)
	if s.TimeZone != "" {
		if _, err := time.LoadLocation(s.TimeZone); err != nil {
			return apperror.NewValidation("Укажите корректный часовой пояс IANA (например, Europe/Moscow или UTC)").WithDetail("field", "timeZone")
		}
	}
	if s.CycleDays == 0 {
		s.CycleDays = 7
	}
	if s.CycleDays < 1 || s.CycleDays > 366 {
		return apperror.NewValidation("Длина цикла должна быть от 1 до 366 дней").WithDetail("field", "cycleDays")
	}
	if s.AnchorDate.IsZero() {
		s.AnchorDate = _defaultAnchor
	}
	return nil
}
