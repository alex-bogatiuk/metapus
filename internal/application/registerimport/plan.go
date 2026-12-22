package registerimport

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

func (s *Service) fields(schema *information.Schema) Fields {
	fields := Fields{Periodicity: schema.Periodicity, Columns: make([]Field, 0, len(schema.Columns()))}
	if schema.Periodic() {
		fields.Columns = append(fields.Columns, Field{Column: "period", Label: "Период", Type: "period", Required: true})
	}
	for i, field := range slices.Concat(schema.Dimensions, schema.Resources) {
		dimension := i < len(schema.Dimensions)
		var table string
		if field.Type == information.FieldRef {
			if catalog, ok := s.catalog(field.Ref); ok {
				table = catalog
			}
		}
		fields.Columns = append(fields.Columns, Field{
			Column: field.Column, Label: field.Label, Type: field.Type, Dimension: dimension,
			Required: dimension || field.Type == information.FieldRef, RefKey: field.Ref, RefTable: table, Currency: field.Currency,
		})
	}
	return fields
}

func suggest(headers []string, fields []Field) map[string]string {
	mapping := make(map[string]string)
	used := make(map[string]bool)
	for _, header := range headers {
		for _, field := range fields {
			if strings.EqualFold(field.Column, header) && !used[field.Column] {
				mapping[header] = field.Column
				used[field.Column] = true
				break
			}
		}
	}
	for _, header := range headers {
		if _, ok := mapping[header]; ok {
			continue
		}
		for _, field := range fields {
			if strings.EqualFold(field.Label, header) && !used[field.Column] {
				mapping[header] = field.Column
				used[field.Column] = true
				break
			}
		}
	}
	return mapping
}

func (s *Service) plan(ctx context.Context, job Job) (Plan, error) {
	schema, err := s.schema(ctx, job.Key)
	if err != nil {
		return Plan{}, err
	}
	opt := job.Options
	plan := Plan{Schema: schema, Fields: s.fields(schema).Columns, Mode: opt.Mode, Scope: opt.Scope, Mapping: opt.Mapping}
	if opt.Mapping == nil || (opt.Mode != Replace && opt.Mode != Upsert) {
		return Plan{}, invalid("Нужны сопоставление колонок и режим загрузки")
	}
	if opt.Mode == Replace {
		if len(schema.Dimensions) == 0 {
			return Plan{}, invalid("Замещение требует регистра с измерениями")
		}
		if len(opt.Scope) == 0 {
			return Plan{}, invalid("Укажите измерения области замещения")
		}
	}
	if opt.Mode == Upsert && len(opt.Scope) > 0 {
		return Plan{}, invalid("Область замещения допустима только для replace")
	}
	for col, value := range opt.Scope {
		if !schema.IsDimension(col) || strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
			return Plan{}, invalid("Область замещения должна содержать значения измерений")
		}
	}
	for _, field := range schema.Dimensions {
		text, ok := opt.Scope[field.Column]
		if field.Type != information.FieldDate || !ok {
			continue
		}
		day, err := parseDay(strings.TrimSpace(text))
		if err != nil {
			return Plan{}, invalid("Недопустимая дата в области замещения")
		}
		// The stage writes the scope as it is, so a day goes there in ISO.
		plan.Scope = maps.Clone(plan.Scope)
		plan.Scope[field.Column] = day.Format(time.DateOnly)
	}
	if schema.Periodic() {
		if plan.Location, err = s.jobs.Location(ctx); err != nil {
			return Plan{}, err
		}
	}
	if opt.Period != "" {
		plan.Period, err = parsePeriod(schema, opt.Period, plan.Location)
		if err != nil {
			return Plan{}, invalid("Недопустимый период загрузки")
		}
	}
	if schema.Periodic() && opt.Mode == Replace && plan.Period.IsZero() {
		return Plan{}, invalid("Для замещения нужен период")
	}
	known := make(map[string]bool, len(plan.Fields))
	mapped := make(map[string]bool, len(opt.Mapping))
	for _, field := range plan.Fields {
		known[field.Column] = true
		if field.Type == information.FieldRef && field.RefTable == "" {
			return Plan{}, invalid("Ссылка регистра должна вести на справочник")
		}
	}
	for header, col := range opt.Mapping {
		if strings.TrimSpace(header) == "" || !known[col] || mapped[col] {
			return Plan{}, invalid("Недопустимое сопоставление колонок")
		}
		mapped[col] = true
	}
	for _, field := range plan.Fields {
		hasFixedPeriod := field.Column == "period" && !plan.Period.IsZero()
		if field.Required && !mapped[field.Column] && opt.Scope[field.Column] == "" && !hasFixedPeriod {
			return Plan{}, invalid("Не сопоставлена обязательная колонка " + field.Column)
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

func (p Plan) parseRow(line int, cells []string, positions []int) (Row, []RowError) {
	row := Row{Line: line, Values: make([]any, len(p.Fields))}
	var rowErrors []RowError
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
			rowErrors = append(rowErrors, RowError{Line: line, Column: field.Column, Code: apperror.CodeValidation, Message: message})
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
	case information.FieldText, information.FieldRef:
		return text, ""
	case information.FieldQuantity:
		if text == "" {
			return int64(0), ""
		}
		num, err := types.ParseQuantity(strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), ",", "."))
		if err != nil {
			return nil, "Некорректное количество"
		}
		return int64(num), ""
	case information.FieldAmount:
		if text == "" {
			return int64(0), ""
		}
		num, err := strconv.ParseInt(strings.ReplaceAll(text, " ", ""), 10, 64)
		if err != nil {
			return nil, "Сумма должна быть целым числом минимальных единиц"
		}
		return num, ""
	case information.FieldDate:
		if text == "" {
			return registers.StoredDate(types.Date{}), ""
		}
		day, err := parseDay(text)
		if err != nil {
			return nil, "Некорректная дата"
		}
		return day, ""
	case information.FieldFlag:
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
