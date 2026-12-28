package printforms

import (
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// RecommendationRow is a recommendation in words the reader may see.
type RecommendationRow struct {
	Car, Text, State, Source, Since, Note string
	Quantity, Done                        types.Quantity
	Urgent                                bool
}

// Recommendations prints a list as it is filtered. The car is named once when
// the list is about one car.
func Recommendations(car, conditions string, rows []RecommendationRow) *printing.PrintData {
	const title = "Рекомендации по автомобилю"
	table := &printing.PrintTable{Title: title, Subtitle: conditions}
	if car != "" {
		table.HeaderRows = [][]printing.PrintHeaderField{{{Label: "Автомобиль", Value: car}}}
	} else {
		table.Title = "Рекомендации по автомобилям"
		table.Columns = append(table.Columns, printing.PrintColumn{Label: "Автомобиль"})
	}
	table.Columns = append(table.Columns, printing.PrintColumn{Label: "Рекомендация"}, printing.PrintColumn{Label: "Кол-во", Number: true},
		printing.PrintColumn{Label: "Состояние"}, printing.PrintColumn{Label: "Основание"}, printing.PrintColumn{Label: "Дата"})
	for _, r := range rows {
		text := r.Text
		if r.Urgent {
			text = "Срочно. " + text
		}
		amount := ""
		if r.Quantity > 0 {
			amount = quantity(r.Quantity)
		}
		state := r.State
		if r.Done > 0 && r.Done < r.Quantity {
			state += ", выполнено " + quantity(r.Done) + " из " + quantity(r.Quantity)
		}
		if r.Note != "" {
			state = strings.Join([]string{state, r.Note}, ". ")
		}
		values := []string{text, amount, state, r.Source, r.Since}
		if car == "" {
			values = append([]string{r.Car}, values...)
		}
		table.Rows = append(table.Rows, printing.PrintTableRow{Values: values})
	}
	return &printing.PrintData{FormLabel: table.Title, Table: table}
}
