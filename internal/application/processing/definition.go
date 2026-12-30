// Package processing describes interactive commands without entity storage or CRUD.
package processing

import (
	"bytes"
	"context"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Definition shares a parameter schema between commands. Use explicit JSON
// names, meta tags and binding rules on P and any temporary rows. One id.ID
// parameter with meta:"type:file" may hold a temporary file the form uploads;
// a background command then reads it from Run.File.
type Definition[P any] struct {
	Key, Label, Subsystem string
	Description           string
	// Option names the functional option that gates this processing in UI navigation.
	Option   string
	Commands []Command[P]
	// Validate checks business access and invariants on preview, start and retry.
	Validate func(context.Context, P) error
}

type Handler[P any] func(context.Context, P) (Result, error)

type Command[P any] struct {
	Key, Label string
	Restricted bool // additionally require processing:<key>:<command>
	Sensitive  bool // require fresh action-specific step-up on execution
	// Validate adds the checks of this command to those of the definition: what
	// it needs and the other commands do not.
	Validate func(context.Context, P) error
	// Preview answers in a read-only transaction and stores nothing. A command
	// with neither Run nor Background only shows its Preview: a page to print,
	// a calculation.
	Preview Handler[P]
	Run     Handler[P]
	// Recheck authorizes disclosure of a stored synchronous result against
	// current record permissions. It never runs the mutation again.
	Recheck func(context.Context, P, Result) error
	// Background and Run are mutually exclusive. Mode defaults to Atomic.
	Background func(context.Context, operation.Run[P]) (Result, error)
	Mode       operation.Mode
	// QueueKey splits the background runs of the command into queues: runs with
	// the same key execute one after another, different keys in parallel. Derive
	// it from the parameters or the user, so that a repeated request gets the
	// same key. Without it, or for a blank key, the command has a single queue.
	QueueKey func(context.Context, P) string
}

type Result struct {
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitzero"`
	// Page is a self-contained HTML page the form shows and prints, such as
	// labels. It is shown in a frame that runs no scripts.
	Page string `json:"page,omitzero"`
}

// ModeView marks a command that only shows its Preview.
const ModeView = "view"

// Output serializes a typed, already authorized result for a custom form.
func Output[T any](message string, data T) (Result, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Result{}, err
	}
	return Result{Message: message, Data: raw}, nil
}

type Summary struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Subsystem   string `json:"subsystem"`
	Description string `json:"description"`
	Option      string `json:"option,omitempty"`
	URL         string `json:"url"`
	Permission  string `json:"permission"`
}

type Metadata struct {
	Summary
	Type       metadata.EntityType     `json:"type"`
	Fields     []metadata.FieldDef     `json:"fields"`
	TableParts []metadata.TablePartDef `json:"tableParts"`
	Commands   []CommandInfo           `json:"commands"`
}

type CommandInfo struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Permission string `json:"permission"`
	Sensitive  bool   `json:"sensitive"`
	Preview    bool   `json:"preview"`
	Mode       string `json:"mode"`
}

type Declaration interface{ compile(validator) *entry }
type validator func(any) *Violation
type entry struct {
	summary  Summary
	fields   []metadata.FieldDef
	parts    []metadata.TablePartDef
	commands []*Action
	file     bool // a parameter holds a temporary file
}

var identifier = regexp.MustCompile("^[a-z][a-z0-9_]{0,37}$")

func (d Definition[P]) compile(check validator) *entry {
	t := reflect.TypeFor[P]()
	if !identifier.MatchString(d.Key) || strings.TrimSpace(d.Label) == "" || strings.TrimSpace(d.Subsystem) == "" || len(d.Commands) == 0 || t.Kind() != reflect.Struct {
		panic("invalid processing definition: " + d.Key)
	}
	rows := checkFields(t, d.Key, true)
	file := fileParameter(t, d.Key)
	schema := metadata.Inspect(new(P), d.Key, metadata.TypeProcessing)
	e := &entry{summary: Summary{Key: d.Key, Label: d.Label, Subsystem: d.Subsystem, Description: d.Description, Option: d.Option,
		URL: "/processings/" + d.Key, Permission: "processing:" + d.Key + ":run"}, fields: schema.Fields, parts: schema.TableParts, file: file != nil}
	decode := func(ctx context.Context, raw json.RawMessage) (P, error) {
		var params P
		if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
			return params, e.invalid(location{}, false)
		}
		if err := json.UnmarshalStrict(raw, &params); err != nil {
			return params, e.invalidJSON(err)
		}
		if v := check(&params); v != nil {
			return params, e.violated(t, location{}, v)
		}
		// The validator descends into a slice only with binding:"dive".
		// Column constraints must hold even when the form declares no slice rules.
		for _, index := range rows {
			values := reflect.ValueOf(&params).Elem().Field(index)
			for i := 0; i < values.Len(); i++ {
				if v := check(values.Index(i).Addr().Interface()); v != nil {
					name, _, _ := strings.Cut(t.Field(index).Tag.Get("json"), ",")
					return params, e.violated(values.Type().Elem(), location{part: name, row: i + 1}, v)
				}
			}
		}
		if d.Validate != nil {
			return params, d.Validate(ctx, params)
		}
		return params, nil
	}
	seen := map[string]bool{}
	for _, cmd := range d.Commands {
		view := cmd.Run == nil && cmd.Background == nil
		if (cmd.Recheck != nil && cmd.Run == nil) || !identifier.MatchString(cmd.Key) || seen[cmd.Key] || strings.TrimSpace(cmd.Label) == "" ||
			utf8.RuneCountInString(d.Label+cmd.Label) > 190 || (cmd.Run != nil && cmd.Background != nil) ||
			(cmd.Background == nil && (cmd.Mode != "" || cmd.QueueKey != nil)) || (view && (cmd.Preview == nil || cmd.Sensitive)) || (cmd.Restricted && cmd.Key == "run") {
			panic("invalid processing command: " + d.Key + "." + cmd.Key)
		}
		seen[cmd.Key] = true
		a := &Action{owner: e.summary, Info: CommandInfo{Key: cmd.Key, Label: cmd.Label, Preview: cmd.Preview != nil, Sensitive: cmd.Sensitive, Mode: "sync"}}
		if view {
			a.Info.Mode = ModeView
		}
		if cmd.Restricted {
			a.Info.Permission = "processing:" + d.Key + ":" + cmd.Key
		}
		read := func(ctx context.Context, raw json.RawMessage) (P, error) {
			params, err := decode(ctx, raw)
			if err == nil && cmd.Validate != nil {
				err = cmd.Validate(ctx, params)
			}
			return params, err
		}
		a.prepare = func(ctx context.Context, raw json.RawMessage, preview bool) (prepared, error) {
			params, err := read(ctx, raw)
			if err != nil {
				return prepared{}, err
			}
			if preview {
				return prepared{call: func(ctx context.Context) (Result, error) { return cmd.Preview(ctx, params) }}, nil
			}
			input, err := json.MarshalDeterministic(params)
			if err != nil {
				return prepared{}, err
			}
			req := prepared{input: input, queue: d.Key}
			if cmd.Recheck != nil {
				req.recheck = func(ctx context.Context, result Result) error { return cmd.Recheck(ctx, params, result) }
			}
			if file != nil {
				req.file = reflect.ValueOf(params).FieldByIndex(file).Interface().(id.ID)
			}
			if cmd.QueueKey != nil {
				if key := strings.TrimSpace(cmd.QueueKey(ctx, params)); key != "" {
					req.queue = key
				}
			}
			if cmd.Run != nil {
				req.call = func(ctx context.Context) (Result, error) { return cmd.Run(ctx, params) }
			}
			return req, nil
		}
		if cmd.Background != nil {
			mode := cmd.Mode
			if mode == "" {
				mode = operation.Atomic
			}
			if mode != operation.Atomic && mode != operation.Batched && mode != operation.External {
				panic("invalid processing mode: " + d.Key)
			}
			if file != nil && mode != operation.Atomic {
				panic("processing reads a file only in the atomic mode: " + d.Key)
			}
			a.Info.Mode = string(mode)
			a.execute = func(ctx context.Context, r operation.Run[json.RawMessage]) (Result, error) {
				params, err := read(ctx, r.Options)
				if err != nil {
					return Result{}, err
				}
				// Allow authorized document reads under the refreshed worker principal.
				// Only a synchronous command may acquire the write capability.
				ctx = context.WithValue(ctx, currentAction{}, actionScope{action: a})
				return cmd.Background(ctx, operation.Run[P]{ID: r.ID, Key: r.Key, Options: params, Checkpoint: r.Checkpoint, File: r.File, Advance: r.Advance, Report: r.Report, CommitBatch: r.CommitBatch})
			}
		}
		e.commands = append(e.commands, a)
	}
	return e
}

// fileParameter finds the header parameter that holds a temporary file,
// an id.ID with meta:"type:file".
func fileParameter(t reflect.Type, owner string) []int {
	var found []int
	for _, f := range reflect.VisibleFields(t) {
		if !isFile(f) {
			continue
		}
		if found != nil || f.Type != reflect.TypeFor[id.ID]() {
			panic("a processing takes one file as an id.ID: " + owner + "." + f.Name)
		}
		found = f.Index
	}
	return found
}

func isFile(f reflect.StructField) bool {
	return slices.Contains(strings.Split(f.Tag.Get("meta"), ","), "type:"+string(metadata.TypeFile))
}

// Metadata defaults to camelCase while the strict JSON codec uses Go names.
// Fail at registration rather than publishing a form that cannot be submitted.
func checkFields(t reflect.Type, owner string, allowRows bool) []int {
	var rows []int
	names := map[string]bool{}
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" || names[name] || f.Anonymous || strings.Contains(f.Tag.Get("meta"), "name:") {
			panic("invalid processing parameter: " + owner + "." + f.Name)
		}
		names[name] = true
		if !allowRows && isFile(f) {
			panic("a table row takes no file: " + owner + "." + name)
		}
		if f.Type.Kind() == reflect.Slice {
			if !allowRows || f.Type.Elem().Kind() != reflect.Struct {
				panic("expected temporary rows: " + owner + "." + name)
			}
			checkFields(f.Type.Elem(), owner+"."+name, false)
			if !slices.Contains(strings.Split(f.Tag.Get("binding"), ","), "dive") {
				rows = append(rows, f.Index[0])
			}
		}
	}
	return rows
}
