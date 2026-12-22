package variants

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

// Visibility defines who can see a report variant.
type Visibility string

const (
	VisibilityPersonal Visibility = "personal"
	VisibilityShared   Visibility = "shared"
	VisibilitySystem   Visibility = "system"
)

// ReportVariant represents a saved configuration for a report.
type ReportVariant struct {
	ID         uuid.UUID     `json:"id" db:"id"`
	DatasetKey string        `json:"datasetKey" db:"dataset_key"`
	Name       string        `json:"name" db:"name"`
	AuthorID   *uuid.UUID    `json:"authorId" db:"author_id"` // NULL if system
	Visibility Visibility    `json:"visibility" db:"visibility"`
	IsDefault  bool          `json:"isDefault" db:"is_default"`
	Config     VariantConfig `json:"config" db:"config"`

	DeletionMark bool      `json:"deletionMark" db:"deletion_mark"`
	Version      int       `json:"version" db:"version"`
	CreatedAt    time.Time `json:"createdAt" db:"created_at"`
	UpdatedAt    time.Time `json:"updatedAt" db:"updated_at"`
}

// VariantConfig holds the JSON configuration of the variant.
type VariantConfig struct {
	SelectedFields  []string       `json:"selectedFields"`
	VisibleColumns  []string       `json:"visibleColumns"`
	GroupBy         []string       `json:"groupBy"`
	SortColumn      *string        `json:"sortColumn"`
	SortDirection   string         `json:"sortDirection"`
	Filters         map[string]any `json:"filters"`
	AdvancedFilters []filter.Item  `json:"advancedFilters"`
	// View is how the report is shown: a table (the default), a pivot or a chart.
	View View `json:"view,omitempty"`
	// Pivot lays out the pivot; without it the pivot takes the report's first columns.
	Pivot *PivotLayout `json:"pivot,omitempty"`
	// Period makes the report open on a period that moves with the calendar;
	// without it the dates among Filters stay as they were saved.
	Period Period `json:"period,omitempty"`
}

// Period is a report period told by its meaning, not by its dates.
type Period string

// PeriodCurrentMonth is the month in which the variant is opened.
const PeriodCurrentMonth Period = "current_month"

// View is how a report variant is shown.
type View string

const (
	ViewTable View = "table"
	ViewPivot View = "pivot"
	ViewChart View = "chart"
)

// PivotLayout is what a pivot is laid out by: the column of its rows, the
// one it is split by (none without Columns) and the total it shows. The
// keys are the report's columns, checked by the page as it shows the pivot.
type PivotLayout struct {
	Rows    string `json:"rows"`
	Columns string `json:"columns,omitempty"`
	Measure string `json:"measure"`
}

// Validate checks the basic integrity of the report variant.
func (r *ReportVariant) Validate(ctx context.Context) error {
	var err *apperror.AppError

	if r.DatasetKey == "" {
		err = apperror.NewValidation("validation failed").WithDetail("datasetKey", "required")
	}
	if r.Name == "" {
		if err == nil {
			err = apperror.NewValidation("validation failed")
		}
		err = err.WithDetail("name", "required")
	}
	if r.Visibility != VisibilityPersonal && r.Visibility != VisibilityShared && r.Visibility != VisibilitySystem {
		if err == nil {
			err = apperror.NewValidation("validation failed")
		}
		err = err.WithDetail("visibility", "invalid visibility type")
	}

	switch r.Config.View {
	case "", ViewTable, ViewPivot, ViewChart:
	default:
		if err == nil {
			err = apperror.NewValidation("validation failed")
		}
		err = err.WithDetail("config.view", "unknown view")
	}
	if r.Config.Period != "" && r.Config.Period != PeriodCurrentMonth {
		if err == nil {
			err = apperror.NewValidation("validation failed")
		}
		err = err.WithDetail("config.period", "unknown period")
	}
	if p := r.Config.Pivot; p != nil && (p.Rows == "" || p.Measure == "" || p.Columns == p.Rows) {
		if err == nil {
			err = apperror.NewValidation("validation failed")
		}
		err = err.WithDetail("config.pivot", "rows and measure are required, columns differ from rows")
	}

	if r.Visibility == VisibilityPersonal && r.AuthorID == nil {
		if err == nil {
			err = apperror.NewValidation("validation failed")
		}
		err = err.WithDetail("authorId", "personal variants must have an author")
	}

	if err != nil {
		return err
	}
	return nil
}
