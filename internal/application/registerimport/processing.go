package registerimport

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

const _sampleRows = 10

// Loader is the processing with its access to files and tables.
type Loader struct {
	Registers []information.Declared
	Catalog   CatalogLookup
	// Location is the tenant's time zone, in which a file's periods are.
	Location func(context.Context) (*time.Location, error)
	// Sample reads the first rows of the user's file, Open reads all of it.
	Sample func(ctx context.Context, uid id.ID, limit int) (tempfile.SheetSample, error)
	Open   func(ctx context.Context, uid id.ID, source io.Reader) (tempfile.File, tempfile.Sheet, error)
	Stage  OpenStage
	// Rebind reads the functional options anew. A load repeats it once other
	// writers of the register are locked out.
	Rebind func(context.Context) (context.Context, error)
}

// Definition declares the commands. The form first asks for the registers,
// uploads a file and asks for its columns; check and load then run in the
// background with the same parameters.
func (l *Loader) Definition() processing.Definition[Params] {
	ready := func(ctx context.Context, p Params) error {
		if id.IsNil(p.File) {
			return apperror.NewValidation("Выберите файл").WithDetail("field", "file")
		}
		_, err := l.plan(ctx, p)
		return err
	}
	// Loads of one register go one after another.
	queue := func(_ context.Context, p Params) string { return p.Register }
	return processing.Definition[Params]{
		Key: Key, Label: "Загрузка регистров сведений", Subsystem: "Регистры",
		Description: "Записать в регистр сведений строки файла XLSX или CSV. Перед записью файл можно проверить.",
		Commands: []processing.Command[Params]{
			{Key: "registers", Label: "Показать регистры", Preview: l.registers},
			{Key: "columns", Label: "Прочитать колонки", Preview: l.sample},
			{Key: "check", Label: "Проверить", Validate: ready, QueueKey: queue,
				Background: func(ctx context.Context, run operation.Run[Params]) (processing.Result, error) {
					return l.execute(ctx, run, false)
				}},
			{Key: "load", Label: "Загрузить", Validate: ready, QueueKey: queue,
				Background: func(ctx context.Context, run operation.Run[Params]) (processing.Result, error) {
					return l.execute(ctx, run, true)
				}},
		},
	}
}

func allowed(ctx context.Context, key string) bool {
	user := appctx.GetUser(ctx)
	return user != nil && (user.IsAdmin || slices.Contains(user.Permissions, Permission(key)))
}

// registers lists the importable registers the user may load, by label.
func (l *Loader) registers(ctx context.Context, _ Params) (processing.Result, error) {
	registers := make([]Register, 0, len(l.Registers))
	for _, declared := range l.Registers {
		schema := declared.Schema()
		if schema.Import && allowed(ctx, schema.Key) && !options.HasHidden(ctx, schema.Key) {
			registers = append(registers, Register{Key: schema.Key, Label: schema.Label, Periodicity: schema.Periodicity, Columns: l.fields(schema)})
		}
	}
	slices.SortFunc(registers, func(a, b Register) int {
		return cmp.Or(strings.Compare(a.Label, b.Label), strings.Compare(a.Key, b.Key))
	})
	return processing.Output(fmt.Sprintf("Доступно регистров: %d", len(registers)), registers)
}

func (l *Loader) sample(ctx context.Context, p Params) (processing.Result, error) {
	schema, err := l.schema(ctx, p.Register)
	if err != nil {
		return processing.Result{}, err
	}
	sample, err := l.Sample(ctx, p.File, _sampleRows)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output(fmt.Sprintf("Колонок в файле: %d", len(sample.Headers)),
		Sample{Headers: sample.Headers, Rows: sample.Rows, Columns: suggest(sample.Headers, l.fields(schema))})
}

func (l *Loader) schema(ctx context.Context, key string) (*information.Schema, error) {
	if key == "" {
		return nil, apperror.NewValidation("Выберите регистр").WithDetail("field", "register")
	}
	if !allowed(ctx, key) {
		return nil, apperror.NewForbidden("Нет права на загрузку регистра")
	}
	i := slices.IndexFunc(l.Registers, func(r information.Declared) bool { return r.Schema().Key == key && r.Schema().Import })
	if i < 0 {
		return nil, apperror.NewNotFound("register", key)
	}
	// Every dimension is part of the import key. Never infer a missing key component.
	if options.HasHidden(ctx, key) {
		return nil, apperror.NewValidation("Для загрузки нужны все измерения регистра")
	}
	return l.Registers[i].Schema(), nil
}

func invalid(message string) *apperror.AppError {
	return apperror.NewBusinessRule(apperror.CodeValidation, message)
}
