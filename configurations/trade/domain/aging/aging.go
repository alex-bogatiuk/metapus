// Package aging defines configurable day intervals and bucket classification
// for customer and supplier debt aging reports.
package aging

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/settings"
)

const (
	// DefaultIntervals is the default comma-separated list of aging day boundaries.
	DefaultIntervals = "7, 30, 60, 90"

	_maxIntervals = 12
	_maxDays      = 3650
)

// AgingSettings stores the tenant's default debt aging intervals.
type AgingSettings struct {
	Intervals string `json:"intervals" meta:"label:Интервалы возраста долгов (дн.)" binding:"required"`
}

// Validate parses and normalizes the configured intervals string.
func (s *AgingSettings) Validate(context.Context) error {
	bounds, err := ParseIntervals(s.Intervals)
	if err != nil {
		return err
	}
	s.Intervals = FormatIntervals(bounds)
	return nil
}

// Settings holds the tenant's default debt aging configuration.
var Settings = settings.NewGroup(settings.GroupDefinition{
	Key:         "debt_aging",
	Label:       "Возраст долгов",
	Description: "Границы интервалов в днях по умолчанию для отчётов по возрасту задолженности",
}, AgingSettings{Intervals: DefaultIntervals})

// Bucket describes one aging interval in chronological order.
// MaxDays is nil for the last open-ended bucket ("Более N дн.").
type Bucket struct {
	Order   int
	Label   string
	MaxDays *int
}

// ParseIntervals parses a comma- or semicolon-separated list of strictly
// increasing positive day boundaries (e.g. "7, 30, 60, 90").
func ParseIntervals(raw string) ([]int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, invalidIntervals("Укажите границы интервалов в днях через запятую, например: 7, 30, 60, 90")
	}
	parts := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == ';'
	})
	if len(parts) == 0 || len(parts) > _maxIntervals {
		return nil, invalidIntervals(fmt.Sprintf("Укажите от 1 до %d границ интервалов через запятую", _maxIntervals))
	}
	bounds := make([]int, 0, len(parts))
	prev := 0
	for _, part := range parts {
		text := strings.TrimSpace(part)
		if text == "" {
			return nil, invalidIntervals("Уберите пустые значения между запятыми, например: 7, 30, 60, 90")
		}
		n, err := strconv.Atoi(text)
		if err != nil || n <= 0 || n > _maxDays {
			return nil, invalidIntervals(fmt.Sprintf("Каждая граница интервала должна быть целым числом от 1 до %d", _maxDays))
		}
		if n <= prev {
			return nil, invalidIntervals("Границы интервалов должны идти строго по возрастанию, например: 7, 30, 60, 90")
		}
		bounds = append(bounds, n)
		prev = n
	}
	return bounds, nil
}

// FormatIntervals formats validated day boundaries into canonical form.
func FormatIntervals(bounds []int) string {
	parts := make([]string, len(bounds))
	for i, b := range bounds {
		parts[i] = strconv.Itoa(b)
	}
	return strings.Join(parts, ", ")
}

func prefix(order, total int) string {
	if total >= 10 {
		return fmt.Sprintf("%02d. ", order)
	}
	return strconv.Itoa(order) + ". "
}

// AdvanceLabel returns the ordered bucket label used for advances when
// included in the aging report.
func AdvanceLabel(bounds []int, byDocumentDate bool) string {
	return prefix(0, bucketCount(len(bounds), byDocumentDate)) + "Аванс"
}

func bucketCount(n int, byDocumentDate bool) int {
	if byDocumentDate {
		return n + 1
	}
	return n + 2
}

// Buckets returns the ordered debt buckets for the given strictly increasing
// day boundaries.
//
// When byDocumentDate is false (default), buckets measure overdue days relative
// to due_date: "В срок" (<= 0), then "1–b0 дн.", ..., "Более bLast дн.".
// When byDocumentDate is true, buckets measure age days from document_date:
// "0–b0 дн.", ..., "Более bLast дн.".
func Buckets(bounds []int, byDocumentDate bool) []Bucket {
	total := bucketCount(len(bounds), byDocumentDate)
	out := make([]Bucket, 0, total)
	order := 1
	if !byDocumentDate {
		zero := 0
		out = append(out, Bucket{
			Order:   order,
			Label:   prefix(order, total) + "В срок",
			MaxDays: &zero,
		})
		order++
	}
	low := 1
	if byDocumentDate {
		low = 0
	}
	for _, b := range bounds {
		upper := b
		var span string
		if low == upper {
			span = strconv.Itoa(upper) + " дн."
		} else {
			span = strconv.Itoa(low) + "–" + strconv.Itoa(upper) + " дн."
		}
		out = append(out, Bucket{
			Order:   order,
			Label:   prefix(order, total) + span,
			MaxDays: &upper,
		})
		order++
		low = upper + 1
	}
	last := bounds[len(bounds)-1]
	out = append(out, Bucket{
		Order: order,
		Label: prefix(order, total) + "Более " + strconv.Itoa(last) + " дн.",
	})
	return out
}

// Classify maps a day count (overdue days when byDocumentDate is false, or
// age days when byDocumentDate is true) to its bucket label.
func Classify(days int, bounds []int, byDocumentDate bool) string {
	buckets := Buckets(bounds, byDocumentDate)
	for _, b := range buckets {
		if b.MaxDays == nil || days <= *b.MaxDays {
			return b.Label
		}
	}
	return buckets[len(buckets)-1].Label
}

func invalidIntervals(message string) error {
	return apperror.NewValidation(message).WithDetail("field", "intervals")
}
