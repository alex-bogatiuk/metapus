// Package resource_qualifications maps resources to their active qualifications,
// proficiency levels, selection priorities, and optional expiry dates.
package resource_qualifications

import (
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Register is the independent editable register of resource qualifications.
var Register = information.New[Record](information.Definition{
	Key: "resource_qualifications", Label: "Квалификации ресурсов", Table: "reg_resource_qualifications",
	Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true,
})

// Record assigns QualificationID to ResourceID with a proficiency level (1..5),
// scheduling priority (lower is preferred), and optional ValidUntil date (YYYY-MM-DD).
type Record struct {
	information.RecordBase
	ResourceID      id.ID          `db:"resource_id" json:"resourceId" meta:"label:Ресурс,ref:resource" register:"dimension"`
	QualificationID id.ID          `db:"qualification_id" json:"qualificationId" meta:"label:Квалификация,ref:qualification" register:"dimension,index"`
	Level           types.Quantity `db:"level" json:"level" binding:"required" meta:"label:Уровень (1–5)" register:"resource"`
	Priority        types.Quantity `db:"priority" json:"priority" meta:"label:Приоритет" register:"resource"`
	ValidUntil      string         `db:"valid_until" json:"validUntil" meta:"label:Действует по (ГГГГ-ММ-ДД)" register:"resource"`
}

const (
	_qtyScale = types.Quantity(types.QuantityScale)
	_minLevel = types.Quantity(1 * types.QuantityScale)
	_maxLevel = types.Quantity(5 * types.QuantityScale)
)

// Validate checks level range (integer 1..5), non-negative priority, and optional date format.
func (r *Record) Validate() error {
	if r.Level < _minLevel || r.Level > _maxLevel || r.Level%_qtyScale != 0 {
		return apperror.NewValidation("Уровень квалификации должен быть целым числом от 1 до 5").WithDetail("field", "level")
	}
	if r.Priority < 0 || r.Priority%_qtyScale != 0 {
		return apperror.NewValidation("Приоритет должен быть целым неотрицательным числом").WithDetail("field", "priority")
	}
	r.ValidUntil = strings.TrimSpace(r.ValidUntil)
	if r.ValidUntil != "" {
		if _, err := types.ParseDate(r.ValidUntil); err != nil {
			return apperror.NewValidation("Укажите дату окончания допуска в формате ГГГГ-ММ-ДД или оставьте пустой").WithDetail("field", "validUntil")
		}
	}
	return nil
}
