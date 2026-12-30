// Package marking identifies individual packages independently of stock lots.
// A scan is evidence of identity only. It never grants permission to sell.
package marking

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	Oil         = "oil"
	Tire        = "tire"
	CodeInvalid = "TRADE_MARKING_INVALID"
	CodeBlocked = "TRADE_MARKING_BLOCKED"
)

func Invalid(message string) error { return apperror.NewBusinessRule(CodeInvalid, message) }
func Blocked() error {
	return apperror.NewBusinessRule(CodeBlocked, "Нет подтверждённого разрешения на продажу маркированного товара. Проверьте подключение кассы и ТС ПИоТ")
}

func ValidGTIN(s string) bool {
	if len(s) != 14 || s == "00000000000000" {
		return false
	}
	sum := 0
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		weight := 1
		if i%2 == 0 {
			weight = 3
		}
		sum += weight * int(s[i]-'0')
	}
	return sum%10 == 0
}

func ValidateProduct(group, gtin, unit string, capacity types.Quantity, goods, serial bool) error {
	if group == "" && gtin == "" && capacity == 0 {
		return nil
	}
	if !goods || !ValidGTIN(gtin) {
		return Invalid("Укажите товар с маркировкой и корректный GTIN из 14 цифр. Снимите отметку об отсутствии маркировки")
	}
	switch group {
	case Oil:
		if capacity <= 0 || unit != "112" || serial {
			return Invalid("Для масла укажите объём тары в литрах и ОКЕИ 112. Отключите поштучные серийные номера")
		}
	case Tire:
		if capacity != types.Quantity(types.QuantityScale) || unit != "796" {
			return Invalid("Для шины укажите 1 штуку и ОКЕИ 796")
		}
	default:
		return Invalid("Укажите группу маркировки oil или tire")
	}
	return nil
}

type Identity struct {
	CIS    string
	Digest string
}

// Parse accepts the decoded symbol (without the scanner's AIM prefix).
// Keep GS separators and case. A different verification tail cannot create
// a second package under the same identification code.
func Parse(raw, group, gtin string) (Identity, error) {
	bad := func() (Identity, error) {
		return Identity{}, Invalid("Проверьте GTIN, регистр и разделители GS в коде Data Matrix")
	}
	if len(raw) != 85 && len(raw) != 38 {
		return bad()
	}
	if raw[:2] != "01" || raw[2:16] != gtin || !ValidGTIN(gtin) || raw[16:18] != "21" || raw[31] != 29 {
		return bad()
	}
	if group != Oil && group != Tire || group == Oil && !strings.ContainsRune("12345ABCDEabcde", rune(raw[18])) {
		return bad()
	}
	if len(raw) == 38 {
		if group != Oil || raw[32:34] != "93" {
			return bad()
		}
	} else if raw[32:34] != "91" || raw[38:41] != "\x1d92" {
		return bad()
	}
	for i := range len(raw) {
		if i == 31 || i == 38 {
			continue
		}
		if raw[i] < 33 || raw[i] > 126 {
			return bad()
		}
	}
	digest := sha256.Sum256([]byte(raw))
	return Identity{raw[:31], hex.EncodeToString(digest[:])}, nil
}

type Action int

const (
	Receive Action = iota + 1
	Transfer
	Open
	Ship
	WriteOff
	Return
	SupplierReturn
	WorkshopIssue
	WorkshopReturn
	Consume
	Retail
)

type Location struct {
	Warehouse, Bin id.ID
}
type Product struct {
	Organization, Item, Characteristic, Series id.ID
}
type Line struct {
	Product
	From, To           Location
	Action             Action
	Number             int
	Basis              id.ID
	BasisLine          int
	WorkOrder          id.ID
	WorkLine           int
	Material, Workshop bool
	Quantity           types.Quantity
	Codes              string
}
type Record struct {
	Product
	From, To           Location
	Action             Action
	Number             int
	Basis              id.ID
	BasisLine          int
	WorkOrder          id.ID
	WorkLine           int
	Material, Workshop bool
	Quantity           types.Quantity
	Identity
}
type Package struct {
	Group, GTIN string
	Capacity    types.Quantity
}

// Split maps whole packages to one code each. A partial measure must be
// assigned explicitly to a single container, never distributed by guesswork.
func Split(l Line, p Package) ([]Record, error) {
	if p.Group == "" {
		if l.Codes != "" {
			return nil, Invalid("Для товара не настроена маркировка")
		}
		return nil, nil
	}
	if l.Action == Retail {
		return nil, Blocked()
	}
	if l.Action == Open {
		l.Quantity = p.Capacity
	}
	if l.Quantity == 0 && l.Codes == "" {
		return nil, nil
	}
	if l.Quantity <= 0 || p.Capacity <= 0 || l.Codes == "" || id.IsNil(l.Organization) || id.IsNil(l.From.Warehouse) {
		return nil, Invalid("Укажите организацию, склад, количество и коды маркировки")
	}
	codes := strings.Split(l.Codes, " ")
	qty := l.Quantity
	if len(codes) > 1 {
		if qty%p.Capacity != 0 || qty/p.Capacity != types.Quantity(len(codes)) {
			return nil, Invalid("Количество не совпадает с числом упаковок")
		}
		qty = p.Capacity
	}
	if qty > p.Capacity {
		return nil, Invalid("Отсканируйте каждую упаковку")
	}
	out := make([]Record, 0, len(codes))
	for _, raw := range codes {
		ident, err := Parse(raw, p.Group, p.GTIN)
		if err != nil {
			return nil, err
		}
		out = append(out, Record{l.Product, l.From, l.To, l.Action, l.Number, l.Basis, l.BasisLine, l.WorkOrder, l.WorkLine, l.Material, l.Workshop, qty, ident})
	}
	return out, nil
}

type State struct {
	Product
	Location
	Digest      string
	Origin      id.ID
	OriginLine  int
	ShippedBy   id.ID
	ShippedLine int
	Opened      bool
	Available   types.Quantity
	InWorkshop  types.Quantity
	WorkOrder   id.ID
	WorkLine    int
	At          time.Time
}

// Apply derives the state after one physical operation. One outstanding
// allocation per package prevents mixing work orders on a return.
func Apply(old State, r Record, p Package, doc id.ID, at time.Time) (State, error) {
	deny := func() (State, error) {
		return State{}, Invalid("Код не соответствует товару, месту хранения, документу или доступному остатку")
	}
	if r.Action == Receive {
		if !id.IsNil(old.Origin) || r.Quantity != p.Capacity {
			return deny()
		}
		return State{Product: r.Product, Location: r.From, Digest: r.Digest, Origin: doc, OriginLine: r.Number, Available: r.Quantity, At: at}, nil
	}
	if id.IsNil(old.Origin) || old.Digest != r.Digest || old.Product != r.Product || at.Before(old.At) || r.Quantity <= 0 {
		return deny()
	}
	s := old
	s.At = at
	if r.Action == Return {
		if id.IsNil(r.Basis) || s.ShippedBy != r.Basis || s.ShippedLine != r.BasisLine || s.Available != 0 || s.InWorkshop != 0 || r.Quantity != p.Capacity {
			return deny()
		}
		s.ShippedBy = id.Nil()
		s.ShippedLine = 0
		s.Location = r.From
		s.Available = r.Quantity
		return s, nil
	}
	if !id.IsNil(s.ShippedBy) || s.Warehouse != r.From.Warehouse {
		return deny()
	}
	if r.Action == WorkshopReturn || r.Action == Consume && r.Workshop {
		if s.InWorkshop < r.Quantity || s.WorkOrder != r.WorkOrder || s.WorkLine != r.WorkLine || (!s.Opened && r.Quantity != p.Capacity) {
			return deny()
		}
		if r.Action == WorkshopReturn {
			if s.Bin != r.From.Bin && s.Available != 0 {
				return deny()
			}
			s.Bin = r.From.Bin
			s.Available += r.Quantity
		}
		s.InWorkshop -= r.Quantity
		if s.InWorkshop == 0 {
			s.WorkOrder = id.Nil()
			s.WorkLine = 0
		}
		return s, nil
	}
	if s.Bin != r.From.Bin || s.Available < r.Quantity || (!s.Opened && r.Quantity != p.Capacity) {
		return deny()
	}
	switch r.Action {
	case Open:
		if p.Group != Oil || s.Opened || s.Available != p.Capacity {
			return deny()
		}
		s.Opened = true
	case Transfer:
		if s.InWorkshop != 0 || r.Quantity != s.Available || id.IsNil(r.To.Warehouse) {
			return deny()
		}
		s.Location = r.To
	case Ship, SupplierReturn:
		if s.Opened || r.Quantity != p.Capacity || r.Action == SupplierReturn && (r.Basis != s.Origin || r.BasisLine != s.OriginLine) {
			return deny()
		}
		if r.Action == Ship {
			s.ShippedBy = doc
			s.ShippedLine = r.Number
		}
		s.Available = 0
	case WorkshopIssue:
		if id.IsNil(r.WorkOrder) || r.WorkLine <= 0 || s.InWorkshop != 0 && (s.WorkOrder != r.WorkOrder || s.WorkLine != r.WorkLine) {
			return deny()
		}
		s.WorkOrder = r.WorkOrder
		s.WorkLine = r.WorkLine
		s.Available -= r.Quantity
		s.InWorkshop += r.Quantity
	case Consume, WriteOff:
		s.Available -= r.Quantity
	default:
		return deny()
	}
	return s, nil
}
