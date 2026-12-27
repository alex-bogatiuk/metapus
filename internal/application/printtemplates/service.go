// Package printtemplates lets a tenant's administrator replace the page of a
// registered print form with a template of their own, check it on a sample
// or on a real document, and return to the built-in page.
package printtemplates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

// Renderer checks and runs a tenant's template.
type Renderer interface {
	ValidateCustom(body string) error
	RenderCustom(body string, data *printing.PrintData) ([]byte, error)
	// Sample is a filled form for a preview without a document.
	Sample(label string) *printing.PrintData
}

// Form is a registered print form and the tenant's template of it, if any.
type Form struct {
	EntityKey   string
	EntityLabel string
	Name        string
	Label       string
	PaperSize   string
	Customized  bool
	Version     int
	UpdatedBy   *id.ID
	UpdatedAt   *time.Time
}

// Service manages the templates. Each save and reset is one transaction with
// its record in the event log: without the record there is no change.
type Service struct {
	forms       *printing.PrintFormRegistry
	store       printing.TemplateOverrideStore
	txm         tx.Manager
	events      eventlog.Writer
	render      Renderer
	labels      func(entityKey string) string
	defaultBody string
}

// New creates the service. labels names a document type for people;
// defaultBody is the built-in page written as a template.
func New(forms *printing.PrintFormRegistry, store printing.TemplateOverrideStore, txm tx.Manager, events eventlog.Writer, render Renderer, labels func(string) string, defaultBody string) *Service {
	return &Service{forms: forms, store: store, txm: txm, events: events, render: render, labels: labels, defaultBody: defaultBody}
}

// List returns every registered form with the tenant's template state.
func (s *Service) List(ctx context.Context) ([]Form, error) {
	stored, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	byForm := make(map[string]printing.TemplateOverride, len(stored))
	for _, t := range stored {
		byForm[t.EntityKey+"/"+t.FormName] = t
	}
	registered := s.forms.All()
	out := make([]Form, 0, len(registered))
	for _, r := range registered {
		form := Form{EntityKey: r.DocType, EntityLabel: s.labels(r.DocType), Name: r.Def.Name, Label: r.Def.Label, PaperSize: r.Def.PaperSize}
		if t, ok := byForm[r.DocType+"/"+r.Def.Name]; ok {
			form.Customized, form.Version, form.UpdatedBy = true, t.Version, t.UpdatedBy
			at := t.UpdatedAt
			form.UpdatedAt = &at
		}
		out = append(out, form)
	}
	return out, nil
}

// Get returns a form and the text to edit: the tenant's template, or the
// built-in page written as one.
func (s *Service) Get(ctx context.Context, entityKey, formName string) (Form, string, error) {
	def, err := s.form(entityKey, formName)
	if err != nil {
		return Form{}, "", err
	}
	form := Form{EntityKey: entityKey, EntityLabel: s.labels(entityKey), Name: def.Name, Label: def.Label, PaperSize: def.PaperSize}
	t, err := s.store.Get(ctx, entityKey, formName)
	if err != nil {
		return Form{}, "", err
	}
	if t == nil {
		return form, s.defaultBody, nil
	}
	form.Customized, form.Version, form.UpdatedBy = true, t.Version, t.UpdatedBy
	at := t.UpdatedAt
	form.UpdatedAt = &at
	return form, t.Body, nil
}

// Save checks the template and stores it in place of version expected (0 when
// the form has none yet). It returns the new version.
func (s *Service) Save(ctx context.Context, entityKey, formName, body string, expected int, clientIP string) (int, error) {
	def, err := s.form(entityKey, formName)
	if err != nil {
		return 0, err
	}
	if err := s.render.ValidateCustom(body); err != nil {
		return 0, err
	}
	var userID *id.ID
	if raw := appctx.GetUserID(ctx); raw != "" {
		if parsed, err := id.Parse(raw); err == nil {
			userID = &parsed
		}
	}
	var version int
	err = s.txm.RunInTransaction(ctx, func(ctx context.Context) error {
		var err error
		version, err = s.store.Save(ctx, printing.TemplateOverride{EntityKey: entityKey, FormName: formName, Body: body, UpdatedBy: userID}, expected)
		if err != nil {
			return err
		}
		return s.record(ctx, entityKey, def, clientIP, fmt.Sprintf("Изменён шаблон печатной формы «%s» (%s)", def.Label, s.labels(entityKey)),
			map[string]any{"formName": formName, "version": version, "bytes": len(body)})
	})
	if err != nil {
		return 0, changed(err, def)
	}
	return version, nil
}

// Reset removes the tenant's template of version expected: the form prints
// the built-in page again.
func (s *Service) Reset(ctx context.Context, entityKey, formName string, expected int, clientIP string) error {
	def, err := s.form(entityKey, formName)
	if err != nil {
		return err
	}
	err = s.txm.RunInTransaction(ctx, func(ctx context.Context) error {
		if err := s.store.Delete(ctx, entityKey, formName, expected); err != nil {
			return err
		}
		return s.record(ctx, entityKey, def, clientIP, fmt.Sprintf("Печатная форма «%s» (%s) возвращена к стандартному шаблону", def.Label, s.labels(entityKey)),
			map[string]any{"formName": formName, "version": expected})
	})
	return changed(err, def)
}

// Preview runs a template that is not saved yet on a real document, read with
// the caller's rights, or on a sample form when documentID is nil.
func (s *Service) Preview(ctx context.Context, entityKey, formName, body string, documentID *id.ID) ([]byte, error) {
	def, err := s.form(entityKey, formName)
	if err != nil {
		return nil, err
	}
	data := (*printing.PrintData)(nil)
	if documentID != nil {
		source, ok := s.forms.Source(entityKey)
		if !ok {
			return nil, apperror.NewNotFound("print data", entityKey)
		}
		if data, err = source(ctx, *documentID, def.Name); err != nil {
			return nil, err
		}
	}
	if data == nil {
		data = s.render.Sample(def.Label)
	}
	if data.FormLabel == "" {
		data.FormLabel = def.Label
	}
	return s.render.RenderCustom(body, data)
}

func (s *Service) form(entityKey, formName string) (printing.PrintFormDef, error) {
	def, ok := s.forms.GetForm(entityKey, formName)
	if !ok || formName == "" {
		return printing.PrintFormDef{}, apperror.NewNotFound("печатная форма", entityKey+"/"+formName)
	}
	return def, nil
}

func (s *Service) record(ctx context.Context, entityKey string, def printing.PrintFormDef, clientIP, message string, details map[string]any) error {
	return s.events.Write(ctx, eventlog.Event{
		Category: eventlog.CategorySystem, Severity: eventlog.SeverityWarning, EventType: eventlog.EventSystemPrintTemplateChanged,
		ClientIP: clientIP, EntityType: entityKey, Message: message, Details: details,
	})
}

func changed(err error, def printing.PrintFormDef) error {
	if errors.Is(err, printing.ErrTemplateChanged) {
		return apperror.NewConflict(fmt.Sprintf("Шаблон формы «%s» уже изменили. Откройте его заново", def.Label)).WithCause(err)
	}
	return err
}
