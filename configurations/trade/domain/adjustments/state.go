package adjustments

import (
	"bytes"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// current are the lines of the invoice with its adjustments applied, by number.
func (v *Invoice) current() map[int]*InvoiceLine {
	lines := make(map[int]*InvoiceLine, len(v.Lines))
	for _, line := range v.Lines {
		lines[line.Number] = &line
	}
	for _, a := range v.Adjustments {
		for _, change := range a.Changes {
			line, ok := lines[change.Line]
			if !ok {
				continue
			}
			line.State = line.less(change.Off)
			if a.Correction {
				line.Price, line.RateID = change.Off.Price, change.Off.RateID
			}
		}
	}
	return lines
}

// share is what quantity of the line costs of what is left of it. The last
// share takes the rest, so that the shares add up to the line to the kopeck.
func (s State) share(quantity types.Quantity, mode vat.Mode) (State, error) {
	part := State{Quantity: quantity, Price: s.Price, RateID: s.RateID}
	if quantity == s.Quantity {
		part.Amount, part.VATAmount, part.Total = s.Amount, s.VATAmount, s.Total
		return part, nil
	}
	var err error
	if part.Amount, err = proportion.Of(s.Amount, quantity, s.Quantity); err != nil {
		return State{}, err
	}
	if part.VATAmount, err = proportion.Of(s.VATAmount, quantity, s.Quantity); err != nil {
		return State{}, err
	}
	part.Total = total(part.Amount, part.VATAmount, mode)
	return part, nil
}

func total(amount, tax types.MinorUnits, mode vat.Mode) types.MinorUnits {
	if mode == vat.OnTop {
		return amount + tax
	}
	return amount
}

// find is the invoice's line a row of a document names, or the only one left
// matching its item (and optional characteristic / series).
func find(lines map[int]*InvoiceLine, row int, number *int, itemID id.ID, charID, seriesID *id.ID, fits func(*InvoiceLine) bool) (*InvoiceLine, error) {
	field := fmt.Sprintf("goods[%d].sourceLine", row)
	clean := func(ref *id.ID) *id.ID {
		if ref != nil && id.IsNil(*ref) {
			return nil
		}
		return ref
	}
	charID, seriesID = clean(charID), clean(seriesID)
	if number != nil && *number != 0 {
		line, ok := lines[*number]
		if !ok {
			return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: в накладной нет строки %d", row+1, *number)).WithDetail("field", field)
		}
		if line.ItemID != itemID {
			return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: в строке %d накладной другая номенклатура", row+1, *number)).WithDetail("field", field)
		}
		if charID != nil && !sameRef(charID, clean(line.CharacteristicID)) {
			return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: характеристика не совпадает с исходной строкой %d накладной", row+1, *number)).WithDetail("field", fmt.Sprintf("goods[%d].characteristicId", row))
		}
		if seriesID != nil && !sameRef(seriesID, clean(line.SeriesID)) {
			return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: серия (партия) не совпадает с исходной строкой %d накладной — подмена партии недопустима", row+1, *number)).WithDetail("field", fmt.Sprintf("goods[%d].seriesId", row))
		}
		return line, nil
	}
	var found, spent *InvoiceLine
	for _, line := range lines {
		if line.ItemID != itemID {
			continue
		}
		if charID != nil && !sameRef(charID, clean(line.CharacteristicID)) {
			continue
		}
		if seriesID != nil && !sameRef(seriesID, clean(line.SeriesID)) {
			continue
		}
		if !fits(line) || line.Quantity.IsZero() {
			spent = line
			continue
		}
		if found != nil {
			return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: эта позиция есть в нескольких строках накладной. Укажите строку накладной или серию (партию)", row+1)).WithDetail("field", field)
		}
		found = line
	}
	if found == nil {
		found = spent // the caller tells why it does not fit
	}
	if found == nil {
		return nil, apperror.NewValidation(fmt.Sprintf("Строка %d: такой позиции с указанной характеристикой и серией нет в накладной", row+1)).WithDetail("field", fmt.Sprintf("goods[%d].itemId", row))
	}
	return found, nil
}

// after are the adjustments posted for a later moment than the document at
// date, one of the two being a correction: a correction is counted from what
// the earlier documents left, while returns do not depend on each other.
func (v *Invoice) after(date time.Time, document id.ID, correction bool) []Adjustment {
	var later []Adjustment
	for _, a := range v.Adjustments {
		if (a.Correction || correction) && (a.Date.After(date) || a.Date.Equal(date) && bytes.Compare(a.Ref.ID[:], document[:]) > 0) {
			later = append(later, a)
		}
	}
	return later
}

// touching are the adjustments of the line.
func (v *Invoice) touching(number int) []Adjustment {
	var touching []Adjustment
	for _, a := range v.Adjustments {
		for _, change := range a.Changes {
			if change.Line == number {
				touching = append(touching, a)
				break
			}
		}
	}
	return touching
}
