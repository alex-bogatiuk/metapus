package price_list

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/item_automotive"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	_maxArticle = 100
	_maxName    = 500
)

// Line is one line of a price list with its brand as written there.
type Line struct {
	Number       int
	Article      string // normalized
	Brand        string
	Name         string
	Price        types.MinorUnits
	Stock        types.Quantity
	StockKnown   bool
	DeliveryDays types.Quantity
	Multiplicity types.Quantity
	Probability  types.Quantity
}

// Problem says why a line cannot be loaded.
type Problem struct{ Column, Message string }

// Reader turns the rows of a file into lines.
type Reader struct {
	at      [8]int // indexes of Params.columns, -1 without a column
	columns [8]string
	places  int32
	days    types.Quantity
}

// NewReader finds the chosen columns among the headers of the file. places is
// the precision of the price list's currency.
func NewReader(p Params, headers []string, places int) (Reader, error) {
	r := Reader{columns: p.columns(), places: int32(places), days: types.Quantity(int64(p.DeliveryDays) * types.QuantityScale)}
	for i, name := range r.columns {
		r.at[i] = -1
		if name == "" {
			continue
		}
		if r.at[i] = slices.Index(headers, name); r.at[i] < 0 {
			return r, apperror.NewValidation("В файле нет колонки «" + name + "». Сопоставьте колонки заново")
		}
	}
	return r, nil
}

// Read parses one row. A line with a problem still has the article and the
// brand it could read, so that the present offer is kept.
func (r Reader) Read(number int, cells []string) (Line, *Problem) {
	cell := func(i int) string {
		if at := r.at[i]; at >= 0 && at < len(cells) {
			return strings.TrimSpace(cells[at])
		}
		return ""
	}
	line := Line{Number: number, Article: item_automotive.NormalizeArticle(cell(0)), Brand: cell(1), Name: cut(cell(2), _maxName),
		DeliveryDays: r.days, Multiplicity: types.Quantity(types.QuantityScale)}
	if line.Article == "" {
		return line, r.problem(0, "Не указан артикул")
	}
	if utf8.RuneCountInString(line.Article) > _maxArticle {
		line.Article = ""
		return line, r.problem(0, fmt.Sprintf("Артикул длиннее %d символов", _maxArticle))
	}
	if r.at[1] >= 0 && line.Brand == "" {
		return line, r.problem(1, "Не указан бренд")
	}
	price, ok := ParseNumber(cell(3))
	units := price.Shift(r.places).Round(0)
	if !ok || !units.IsPositive() || !units.BigInt().IsInt64() {
		return line, r.problem(3, "Цена должна быть числом больше нуля")
	}
	line.Price = types.MinorUnits(units.IntPart())

	stock := cell(4)
	line.StockKnown = stock != ""
	for _, value := range []struct {
		column int
		text   string
		to     *types.Quantity
	}{
		{4, strings.TrimSuffix(strings.TrimLeft(stock, ">≥ "), "+"), &line.Stock},
		{5, cell(5), &line.DeliveryDays},
		{6, cell(6), &line.Multiplicity},
		{7, strings.TrimSuffix(cell(7), "%"), &line.Probability},
	} {
		if value.text == "" {
			continue
		}
		number, ok := ParseNumber(value.text)
		scaled := number.Shift(4).Round(0) // types.QuantityScale
		if !ok || scaled.IsNegative() || !scaled.BigInt().IsInt64() {
			return line, r.problem(value.column, "Нужно число не меньше нуля")
		}
		*value.to = types.Quantity(scaled.IntPart())
	}
	if line.Multiplicity == 0 {
		return line, r.problem(6, "Кратность должна быть больше нуля")
	}
	if int64(line.Probability) > 100*types.QuantityScale {
		return line, r.problem(7, "Вероятность не может быть больше 100 %")
	}
	return line, nil
}

func (r Reader) problem(column int, message string) *Problem {
	return &Problem{Column: r.columns[column], Message: message}
}

// ParseNumber reads a number as price lists write it: "1 234,50", "1,234.50",
// "1.234.567". The last of two different separators is the decimal one, a
// repeated separator groups digits, a single one is decimal.
func ParseNumber(text string) (decimal.Decimal, bool) {
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '\'' || r == '’' {
			return -1
		}
		return r
	}, text)
	if len(text) > 40 {
		return decimal.Decimal{}, false
	}
	comma, dot := strings.LastIndex(text, ","), strings.LastIndex(text, ".")
	point := max(comma, dot)
	if comma < 0 || dot < 0 {
		if point >= 0 && strings.Count(text, text[point:point+1]) > 1 {
			point = -1
		}
	}
	var out strings.Builder
	for i, r := range text {
		switch {
		case r >= '0' && r <= '9', r == '-' && i == 0:
			out.WriteRune(r)
		case r == ',' || r == '.':
			if i == point {
				out.WriteByte('.')
			}
		default:
			return decimal.Decimal{}, false
		}
	}
	value, err := decimal.NewFromString(out.String())
	return value, err == nil
}

func cut(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
