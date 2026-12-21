package printing

import (
	"context"
	"errors"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// TemplateOverride is a tenant's own template of a registered print form. It
// replaces the built-in page in HTML and PDF; DOCX keeps the prepared table.
// Removing it brings the built-in template back.
type TemplateOverride struct {
	EntityKey string
	FormName  string
	Body      string
	// Version grows with every save; a save names the version it replaces.
	Version   int
	UpdatedBy *id.ID
	UpdatedAt time.Time
}

// ErrTemplateChanged means someone saved or removed the template since it
// was read.
var ErrTemplateChanged = errors.New("print template changed since it was read")

// TemplateOverrides finds the tenant's template of a form while printing.
type TemplateOverrides interface {
	// Get returns nil when the form has no template of the tenant.
	Get(ctx context.Context, entityKey, formName string) (*TemplateOverride, error)
}

// TemplateOverrideStore keeps the tenant's templates of print forms.
type TemplateOverrideStore interface {
	TemplateOverrides
	List(ctx context.Context) ([]TemplateOverride, error)
	// Save writes the template if the stored version is still expected (0 for
	// none) and returns the version written; otherwise ErrTemplateChanged.
	Save(ctx context.Context, override TemplateOverride, expected int) (int, error)
	// Delete removes the template if the stored version is still expected.
	Delete(ctx context.Context, entityKey, formName string, expected int) error
}
