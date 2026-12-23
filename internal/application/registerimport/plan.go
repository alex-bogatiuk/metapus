package registerimport

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

func (l *Loader) fields(schema *information.Schema) []Field {
	fields := make([]Field, 0, len(schema.Columns()))
	if schema.Periodic() {
		fields = append(fields, Field{Column: "period", Label: "Период", Type: "period", Required: true})
	}
	for i, field := range slices.Concat(schema.Dimensions, schema.Resources) {
		dimension := i < len(schema.Dimensions)
		var table string
		if field.Type == registers.FieldRef {
			if catalog, ok := l.Catalog(field.Ref); ok {
				table = catalog
			}
		}
		fields = append(fields, Field{
			Column: field.Column, Label: field.Label, Type: field.Type, Dimension: dimension,
			Required: dimension || field.Type == registers.FieldRef, RefKey: field.Ref, RefTable: table, Currency: field.Currency,
		})
	}
	return fields
}

// suggest finds the fields named by the headers: by column, then by label.
func suggest(headers []string, fields []Field) []FileColumn {
	columns := make([]FileColumn, 0, len(headers))
	for _, name := range []func(Field) string{
		func(f Field) string { return f.Column },
		func(f Field) string { return f.Label },
	} {
		for _, header := range headers {
			for _, field := range fields {
				if strings.EqualFold(name(field), header) &&
					!slices.ContainsFunc(columns, func(c FileColumn) bool { return c.Header == header || c.Column == field.Column }) {
					columns = append(columns, FileColumn{Header: header, Column: field.Column})
				}
			}
		}
	}
	return columns
}

// plan checks the parameters against the register and the user's rights.
func (l *Loader) plan(ctx context.Context, p Params) (Plan, error) {
	schema, err := l.schema(ctx, p.Register)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Schema: schema, Fields: l.fields(schema), Mode: p.Mode,
		Scope: make(map[string]string, len(p.Scope)), Mapping: make(map[string]string, len(p.Columns))}
	if p.Mode != Replace && p.Mode != Upsert {
		return Plan{}, invalid("Выберите режим загрузки")
	}
	if p.Mode == Replace {
		if len(schema.Dimensions) == 0 {
			return Plan{}, invalid("Замещение требует регистра с измерениями")
		}
		if len(p.Scope) == 0 {
			return Plan{}, invalid("Укажите измерения области замещения")
		}
	}
	if p.Mode == Upsert && len(p.Scope) > 0 {
		return Plan{}, invalid("Область указывают только для замещения")
	}
	for _, scope := range p.Scope {
		if _, repeated := plan.Scope[scope.Column]; repeated || !schema.IsDimension(scope.Column) ||
			strings.TrimSpace(scope.Value) == "" || strings.ContainsRune(scope.Value, 0) {
			return Plan{}, invalid("Область замещения должна содержать значения измерений")
		}
		plan.Scope[scope.Column] = scope.Value
	}
	for _, field := range schema.Dimensions {
		text, ok := plan.Scope[field.Column]
		if field.Type != registers.FieldDate || !ok {
			continue
		}
		day, err := parseDay(strings.TrimSpace(text))
		if err != nil {
			return Plan{}, invalid("Недопустимая дата в области замещения")
		}
		// The stage writes the scope as it is, so a day goes there in ISO.
		plan.Scope[field.Column] = day.Format(time.DateOnly)
	}
	if schema.Periodic() {
		if plan.Location, err = l.Location(ctx); err != nil {
			return Plan{}, err
		}
	}
	if p.Period != "" {
		plan.Period, err = parsePeriod(schema, p.Period, plan.Location)
		if err != nil {
			return Plan{}, invalid("Недопустимый период загрузки")
		}
	}
	if schema.Periodic() && p.Mode == Replace && plan.Period.IsZero() {
		return Plan{}, invalid("Для замещения нужен период")
	}
	known := make(map[string]bool, len(plan.Fields))
	mapped := make(map[string]bool, len(p.Columns))
	for _, field := range plan.Fields {
		known[field.Column] = true
		if field.Type == registers.FieldRef && field.RefTable == "" {
			return Plan{}, invalid("Ссылка регистра должна вести на справочник")
		}
	}
	for _, column := range p.Columns {
		if _, repeated := plan.Mapping[column.Header]; repeated || strings.TrimSpace(column.Header) == "" ||
			!known[column.Column] || mapped[column.Column] {
			return Plan{}, invalid("Недопустимое сопоставление колонок")
		}
		plan.Mapping[column.Header] = column.Column
		mapped[column.Column] = true
	}
	for _, field := range plan.Fields {
		hasFixedPeriod := field.Column == "period" && !plan.Period.IsZero()
		if field.Required && !mapped[field.Column] && plan.Scope[field.Column] == "" && !hasFixedPeriod {
			return Plan{}, invalid("Не сопоставлена обязательная колонка «" + field.Label + "»")
		}
	}
	return plan, nil
}

func parsePeriod(schema *information.Schema, text string, loc *time.Location) (time.Time, error) {
	if !schema.Periodic() {
		return time.Time{}, fmt.Errorf("register has no period")
	}
	value, err := time.ParseInLocation("02.01.2006", text, loc)
	if err != nil && schema.Periodicity == information.Second {
		value, err = time.ParseInLocation("02.01.2006 15:04:05", text, loc)
	}
	if err != nil {
		return time.Time{}, err
	}
	return schema.PeriodOf(value, loc), nil
}

// parseDay reads a calendar day as a person writes it or as a workbook's date
// cell is exported.
func parseDay(text string) (time.Time, error) {
	if day, err := time.Parse("02.01.2006", text); err == nil {
		return day, nil
	}
	return time.Parse(time.DateOnly, text)
}

func (p Plan) positions(header []string) ([]int, error) {
	positions := make([]int, len(p.Fields))
	for name := range p.Mapping {
		if !slices.Contains(header, name) {
			return nil, invalid("Сопоставление содержит заголовок, которого нет в файле")
		}
	}
	for i, field := range p.Fields {
		positions[i] = slices.IndexFunc(header, func(name string) bool { return p.Mapping[name] == field.Column })
	}
	return positions, nil
}

func (p Plan) parseRow(line int, cells []string, positions []int) (Row, []operation.RowError) {
	row := Row{Line: line, Values: make([]any, len(p.Fields))}
	var rowErrors []operation.RowError
	for i, field := range p.Fields {
		text := ""
		if pos := positions[i]; pos >= 0 {
			text = cells[pos]
		} else if field.Column == "period" && !p.Period.IsZero() {
			row.Values[i] = p.Period
			continue
		} else {
			text = strings.TrimSpace(p.Scope[field.Column])
		}
		value, message := p.parseCell(field, text)
		if message == "" && field.Currency != "" && text != "" {
			currency := slices.IndexFunc(p.Fields, func(f Field) bool { return f.Column == field.Currency })
			if pos := positions[currency]; (pos < 0 && p.Scope[field.Currency] == "") || (pos >= 0 && cells[pos] == "") {
				message = "Укажите валюту суммы"
			}
		}
		if message != "" {
			rowErrors = append(rowErrors, operation.RowError{Line: line, Column: field.Column, Code: apperror.CodeValidation, Message: message})
			continue
		}
		row.Values[i] = value
	}
	return row, rowErrors
}

func (p Plan) parseCell(field Field, text string) (any, string) {
	if strings.ContainsRune(text, 0) {
		return nil, "Недопустимый символ"
	}
	if text == "" && field.Required {
		return nil, "Обязательное значение"
	}
	switch field.Type {
	case registers.FieldText, registers.FieldRef:
		return text, ""
	case registers.FieldQuantity:
		if text == "" {
			return int64(0), ""
		}
		num, err := types.ParseQuantity(strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), ",", "."))
		if err != nil {
			return nil, "Некорректное количество"
		}
		return int64(num), ""
	case registers.FieldAmount:
		if text == "" {
			return int64(0), ""
		}
		num, err := strconv.ParseInt(strings.ReplaceAll(text, " ", ""), 10, 64)
		if err != nil {
			return nil, "Сумма должна быть целым числом минимальных единиц"
		}
		return num, ""
	case registers.FieldDate:
		if text == "" {
			return registers.StoredDate(types.Date{}), ""
		}
		day, err := parseDay(text)
		if err != nil {
			return nil, "Некорректная дата"
		}
		return day, ""
	case registers.FieldFlag:
		switch strings.ToLower(text) {
		case "да", "1", "true", "истина", "yes", "+":
			return true, ""
		case "", "нет", "0", "false", "ложь", "no", "-":
			return false, ""
		default:
			return nil, "Укажите «да» или «нет»"
		}
	default: // period
		period, err := parsePeriod(p.Schema, text, p.Location)
		if err != nil {
			return nil, "Некорректный период"
		}
		return period, ""
	}
}
