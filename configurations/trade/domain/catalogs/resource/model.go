// Package resource defines schedulable resources: employees, workplaces,
// equipment and other bookable capacities.
package resource

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

var Definition = entity.Definition{
	Key: "resource", Name: "Resource", Route: "resources", Table: "cat_resources",
	Kind:          entity.CatalogKind, Code: entity.CodeRule{Prefix: "RES"},
	Hierarchy:     entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true},
	RLSDimensions: map[string]string{"organization": "organization_id"},
}

// Kind classifies what a schedulable resource represents.
type Kind string

const (
	KindEmployee  Kind = "employee"
	KindWorkplace Kind = "workplace"
	KindEquipment Kind = "equipment"
	KindOther     Kind = "other"
)

var KindValues = []struct{ Value, Label string }{
	{string(KindEmployee), "Сотрудник"},
	{string(KindWorkplace), "Рабочее место / пост"},
	{string(KindEquipment), "Оборудование"},
	{string(KindOther), "Прочий ресурс"},
}

// Color is a closed semantic token used by calendar views (P02).
type Color string

const (
	ColorBlue    Color = "blue"
	ColorEmerald Color = "emerald"
	ColorAmber   Color = "amber"
	ColorViolet  Color = "violet"
	ColorRose    Color = "rose"
	ColorSlate   Color = "slate"
)

var ColorValues = []struct{ Value, Label string }{
	{string(ColorBlue), "Синий"},
	{string(ColorEmerald), "Зелёный"},
	{string(ColorAmber), "Янтарный"},
	{string(ColorViolet), "Фиолетовый"},
	{string(ColorRose), "Коралловый"},
	{string(ColorSlate), "Серый"},
}

var (
	_validKinds  = []Kind{KindEmployee, KindWorkplace, KindEquipment, KindOther}
	_validColors = []Color{ColorBlue, ColorEmerald, ColorAmber, ColorViolet, ColorRose, ColorSlate}
)

type Resource struct {
	entity.Catalog
	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	Kind           Kind   `db:"kind" json:"kind" meta:"label:Вид ресурса,default:workplace"`
	EmployeeID     *id.ID `db:"employee_id" json:"employeeId,omitempty" meta:"label:Сотрудник,ref:employee,option:work_orders"`
	ScheduleID     *id.ID `db:"schedule_id" json:"scheduleId,omitempty" meta:"label:График смен,ref:work_schedule"`
	TimeZone       string `db:"time_zone" json:"timeZone" meta:"label:Часовой пояс (IANA)" binding:"omitempty,max=64"`
	Capacity       int    `db:"capacity" json:"capacity" meta:"label:Вместимость,default:1"`
	Active         bool   `db:"active" json:"active" meta:"label:Доступен для записи,default:true"`
	Color          Color  `db:"color" json:"color" meta:"label:Цвет,default:blue"`
}

func (Resource) EntityDefinition() entity.Definition { return Definition }

func (r *Resource) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(r.OrganizationID)
}

func (r *Resource) Validate(ctx context.Context) error {
	if err := r.Catalog.Validate(ctx); err != nil {
		return err
	}
	if r.Kind == "" {
		r.Kind = KindWorkplace
	}
	if !slices.Contains(_validKinds, r.Kind) {
		return apperror.NewValidation("Выберите допустимый вид ресурса").WithDetail("field", "kind")
	}
	if r.Color == "" {
		r.Color = ColorBlue
	}
	if !slices.Contains(_validColors, r.Color) {
		return apperror.NewValidation("Выберите допустимый цвет ресурса").WithDetail("field", "color")
	}
	r.TimeZone = strings.TrimSpace(r.TimeZone)
	if r.TimeZone != "" {
		if _, err := time.LoadLocation(r.TimeZone); err != nil {
			return apperror.NewValidation("Укажите корректный часовой пояс IANA (например, Europe/Moscow или UTC)").WithDetail("field", "timeZone")
		}
	}
	if !r.IsFolder {
		if r.Capacity == 0 {
			r.Capacity = 1
		}
		if r.Capacity < 1 {
			return apperror.NewValidation("Вместимость ресурса должна быть не меньше 1").WithDetail("field", "capacity")
		}
	}
	return nil
}
