package adjustments

import (
	"context"
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// maxNamed keeps the message readable.
const maxNamed = 5

// exceeded tells how much is left of the invoice's line and who took the rest.
func exceeded(ctx context.Context, invoice *Invoice, line *InvoiceLine, row int, wanted types.Quantity, correction bool) error {
	var original types.Quantity
	for _, l := range invoice.Lines {
		if l.Number == line.Number {
			original = l.Quantity
		}
	}
	unit := ""
	if line.Unit != "" {
		unit = " " + line.Unit
	}
	message := fmt.Sprintf("Строка %d: указано %s%s, а в строке %d накладной ", row+1, quantity(wanted), unit, line.Number)
	switch {
	case original == line.Quantity:
		message += fmt.Sprintf("всего %s%s", quantity(original), unit)
	case line.Quantity.IsZero():
		message += fmt.Sprintf("ничего не осталось из %s%s", quantity(original), unit)
	default:
		message += fmt.Sprintf("осталось %s%s из %s", quantity(line.Quantity), unit, quantity(original))
	}
	if correction {
		message += ". Корректировка может только уменьшить количество. Чтобы добавить товар, оформите новую накладную"
	}
	touching := invoice.touching(line.Number)
	if len(touching) > 0 {
		message += ". Ранее оформлены"
	}
	return refuse(ctx, CodeExceeded, message, touching)
}

// quantity shows a quantity without trailing zeros.
func quantity(q types.Quantity) string {
	return strings.TrimSuffix(strings.TrimRight(q.String(), "0"), ".")
}

// refuse names the documents in the way after the message. Of a document the
// user may not read it tells only that there is one.
func refuse(ctx context.Context, code, message string, documents []Adjustment) error {
	if len(documents) == 0 {
		return apperror.NewBusinessRule(code, message)
	}
	refs := make([]entity.TypedRef, len(documents))
	for i, d := range documents {
		refs[i] = d.Ref
	}
	named, err := customer_settlements.Register.Present(ctx, refs)
	if err != nil {
		return err
	}
	var numbers []string
	var links []apperror.ObjectLink
	readable := 0
	for _, ref := range refs {
		document, ok := named[ref]
		if !ok {
			continue
		}
		if readable++; readable > maxNamed {
			continue
		}
		name := document.Number
		if name == "" {
			name = document.Presentation
		}
		numbers = append(numbers, name)
		links = append(links, apperror.ObjectLink{Name: name, URL: document.URL()})
	}
	if readable == 0 {
		message += ": документы, к которым у вас нет доступа"
	} else {
		message += ": " + strings.Join(numbers, ", ")
		if readable > maxNamed {
			message += fmt.Sprintf(" и ещё %d", readable-maxNamed)
		}
		if readable < len(refs) {
			message += ". Есть и документы, к которым у вас нет доступа"
		}
	}
	refusal := apperror.NewBusinessRule(code, message)
	if len(links) > 0 {
		refusal = refusal.WithObjects(links...)
	}
	return refusal
}
