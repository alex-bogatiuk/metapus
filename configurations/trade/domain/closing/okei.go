package closing

import "strings"

// _okeiByUnit maps common Russian trade and service unit labels to their
// official All-Russian Classifier of Units of Measurement (ОКЕИ) codes.
var _okeiByUnit = map[string]string{
	"шт":        "796",
	"шт.":       "796",
	"штука":     "796",
	"л":         "112",
	"л.":        "112",
	"литр":      "112",
	"мл":        "111",
	"кг":        "166",
	"кг.":       "166",
	"г":         "163",
	"т":         "168",
	"м":         "006",
	"м.":        "006",
	"мм":        "003",
	"см":        "004",
	"м2":        "055",
	"кв.м":      "055",
	"м3":        "113",
	"куб.м":     "113",
	"компл":     "839",
	"компл.":    "839",
	"комплект":  "839",
	"упак":      "778",
	"упак.":     "778",
	"упаковка":  "778",
	"пара":      "715",
	"набор":     "704",
	"рул":       "736",
	"рулон":     "736",
	"ч":         "356",
	"ч.":        "356",
	"час":       "356",
	"н/ч":       "356",
	"н.ч":       "356",
	"нормо-час": "356",
	"нормочас":  "356",
	"мин":       "355",
	"сут":       "359",
	"мес":       "362",
	"усл":       "876",
	"усл.":      "876",
	"усл.ед":    "876",
	"усл. ед.":  "876",
	"услуга":    "876",
	"операция":  "876",
	"работа":    "876",
}

// ResolveOKEI returns an explicit OKEI code if set on the item, otherwise maps
// the unit name, falling back to "796" (шт) for goods or "0000" (no OKEI unit,
// permitted by FNS 5.03 for services/works without a quantitative classifier).
func ResolveOKEI(explicitCode, unit string, kind SourceKind) (code, unitLabel string) {
	explicitCode = strings.TrimSpace(explicitCode)
	unitLabel = strings.TrimSpace(unit)
	if explicitCode != "" {
		if unitLabel == "" {
			unitLabel = defaultUnitName(kind)
		}
		return explicitCode, unitLabel
	}
	normalized := strings.ToLower(unitLabel)
	if mapped, ok := _okeiByUnit[normalized]; ok {
		return mapped, unitLabel
	}
	if kind == SourceGoods {
		if unitLabel == "" {
			unitLabel = "шт."
		}
		return "796", unitLabel
	}
	if unitLabel == "" {
		unitLabel = "усл. ед."
	}
	return "0000", unitLabel
}

func defaultUnitName(kind SourceKind) string {
	if kind == SourceGoods {
		return "шт."
	}
	return "усл. ед."
}

// _okvByISO maps common ISO-4217 alpha codes to 3-digit OKV numeric codes when
// iso_numeric_code is not filled in cat_currencies.
var _okvByISO = map[string]struct {
	code string
	name string
}{
	"RUB": {code: "643", name: "Российский рубль"},
	"USD": {code: "840", name: "Доллар США"},
	"EUR": {code: "978", name: "Евро"},
	"CNY": {code: "156", name: "Юань"},
	"KZT": {code: "398", name: "Тенге"},
	"BYN": {code: "933", name: "Белорусский рубль"},
}

// ResolveOKV returns the 3-digit numeric OKV code and currency name for XML/printing.
func ResolveOKV(isoAlpha, isoNumeric, name string) (okvCode, okvName string) {
	isoNumeric = strings.TrimSpace(isoNumeric)
	name = strings.TrimSpace(name)
	alpha := strings.ToUpper(strings.TrimSpace(isoAlpha))
	if known, ok := _okvByISO[alpha]; ok {
		if isoNumeric == "" {
			isoNumeric = known.code
		}
		if name == "" {
			name = known.name
		}
	}
	return isoNumeric, name
}
