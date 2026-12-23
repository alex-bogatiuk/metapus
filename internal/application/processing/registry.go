package processing

import (
	"context"
	"slices"
	"sort"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Registry is assembled once per configuration stack. Native administration
// pages have no generic executor and retain their existing route policies.
type Registry struct {
	entries  map[string]*entry
	keys     []string
	validate validator
}

func NewRegistry(validate func(any) *Violation) *Registry {
	r := &Registry{entries: map[string]*entry{}, validate: validate}
	for _, item := range []Summary{
		{Key: "find_references", Label: "Поиск ссылок на объект", Description: "Показать документы и справочники, в которых используется объект.", URL: "/admin/find-references"},
		{Key: "marked_objects", Label: "Удаление помеченных объектов", Description: "Проверить ссылки и удалить объекты с пометкой удаления.", URL: "/admin/marked-objects"},
	} {
		item.Subsystem = "Администрирование"
		item.Permission = auth.PermissionSystemAdmin
		r.add(&entry{summary: item})
	}
	return r
}

func (r *Registry) add(e *entry) {
	key := e.summary.Key
	if _, exists := r.entries[key]; exists {
		panic("duplicate processing: " + key)
	}
	r.entries[key] = e
	r.keys = append(r.keys, key)
	sort.Strings(r.keys)
}

func (r *Registry) Register(d Declaration) { r.add(d.compile(r.validate)) }

func (r *Registry) Actions() []*Action {
	var actions []*Action
	for _, key := range r.keys {
		actions = append(actions, r.entries[key].commands...)
	}
	return actions
}

func allowed(ctx context.Context, code string) bool {
	user := appctx.GetUser(ctx)
	return user != nil && (user.IsAdmin || slices.Contains(user.Permissions, code) ||
		(code == auth.PermissionSystemAdmin && appctx.IsSystemAdmin(user)))
}

func (r *Registry) Metadata(ctx context.Context, key string) (Metadata, error) {
	e, ok := r.entries[key]
	if !ok {
		return Metadata{}, apperror.NewNotFound("processing", key)
	}
	if !allowed(ctx, e.summary.Permission) {
		return Metadata{}, denied()
	}
	m := Metadata{Summary: e.summary, Type: metadata.TypeProcessing, Fields: e.fields, TableParts: e.parts}
	for _, a := range e.commands {
		if a.Authorize(ctx) == nil {
			m.Commands = append(m.Commands, a.Info)
		}
	}
	if len(e.commands) > 0 && len(m.Commands) == 0 {
		return Metadata{}, denied()
	}
	return m, nil
}

// BackgroundActions lists the commands of a processing that run as jobs and that
// the user may start.
func (r *Registry) BackgroundActions(ctx context.Context, key string) ([]*Action, error) {
	if _, err := r.Metadata(ctx, key); err != nil {
		return nil, err
	}
	var actions []*Action
	for _, a := range r.entries[key].commands {
		if a.Background() && a.Authorize(ctx) == nil {
			actions = append(actions, a)
		}
	}
	return actions, nil
}

func (r *Registry) Tree(ctx context.Context) []Metadata {
	result := make([]Metadata, 0, len(r.keys))
	for _, key := range r.keys {
		if m, err := r.Metadata(ctx, key); err == nil {
			result = append(result, m)
		}
	}
	return result
}

func (r *Registry) List(ctx context.Context) []Summary {
	tree := r.Tree(ctx)
	result := make([]Summary, 0, len(tree))
	for _, m := range tree {
		result = append(result, m.Summary)
	}
	return result
}

func (r *Registry) Lookup(ctx context.Context, key, name string) (*Action, error) {
	if e := r.entries[key]; e != nil {
		for _, a := range e.commands {
			if a.Info.Key == name {
				return a, a.Authorize(ctx)
			}
		}
	}
	return nil, apperror.NewNotFound("processing command", name)
}

func denied() error { return apperror.NewForbidden("Нет доступа к обработке") }

// AcceptsFile checks that the user may run the processing and that one of its
// parameters is a file, before anything is uploaded for it.
func (r *Registry) AcceptsFile(ctx context.Context, key string) error {
	e := r.entries[key]
	if e == nil || !e.file {
		return apperror.NewNotFound("processing file", key)
	}
	if !allowed(ctx, e.summary.Permission) {
		return denied()
	}
	return nil
}
