package schema

import "strings"

// ResourcePart is what a view's column of a register resource holds.
type ResourcePart string

const (
	// PartValue is the resource itself: the balance in ViewBalances, the
	// movement's amount in ViewMovements, the sum of a turnovers register.
	PartValue    ResourcePart = ""
	PartOpening  ResourcePart = "opening"
	PartReceipt  ResourcePart = "receipt"
	PartExpense  ResourcePart = "expense"
	PartClosing  ResourcePart = "closing"
	PartTurnover ResourcePart = "turnover"
)

// ResourceColumn is a view column computed from one register resource.
type ResourceColumn struct {
	Name     string
	Resource string
	Part     ResourcePart
}

// Header columns of ViewMovements.
const (
	ColumnPeriod     = "period"
	ColumnRecorder   = "recorder"
	ColumnRecordType = "record_type"
)

// ViewAllowed reports whether view reads a register of balances (balances)
// or of turnovers.
func ViewAllowed(view RegisterView, balances bool) bool {
	switch view {
	case ViewMovements, ViewTurnovers:
		return true
	case ViewBalances, ViewBalancesAndTurnovers:
		return balances
	}
	return false
}

// ViewAggregates reports whether the view sums movements per combination of
// dimensions, rather than listing them.
func ViewAggregates(view RegisterView) bool { return view != ViewMovements }

// ViewHeaderColumns are the columns of the view that are neither dimensions
// nor resources.
func ViewHeaderColumns(view RegisterView, balances bool) []string {
	if view != ViewMovements {
		return nil
	}
	if balances {
		return []string{ColumnPeriod, ColumnRecorder, ColumnRecordType}
	}
	return []string{ColumnPeriod, ColumnRecorder}
}

// ViewResourceColumns are the columns view computes from resource.
func ViewResourceColumns(view RegisterView, balances bool, resource string) []ResourceColumn {
	parts := []ResourcePart{PartValue}
	switch {
	case view == ViewMovements && balances:
		parts = []ResourcePart{PartValue, PartReceipt, PartExpense}
	case view == ViewTurnovers && balances:
		parts = []ResourcePart{PartTurnover, PartReceipt, PartExpense}
	case view == ViewTurnovers:
		parts = []ResourcePart{PartTurnover}
	case view == ViewBalancesAndTurnovers:
		parts = []ResourcePart{PartOpening, PartReceipt, PartExpense, PartClosing}
	}
	columns := make([]ResourceColumn, len(parts))
	for i, part := range parts {
		name := resource
		if part != PartValue {
			name += "_" + string(part)
		}
		columns[i] = ResourceColumn{Name: name, Resource: resource, Part: part}
	}
	return columns
}

// PartNeedsRecordType reports whether reading the part discloses the kind of
// movements (receipt or expense): it then needs the record_type field too.
func PartNeedsRecordType(view RegisterView, balances bool, part ResourcePart) bool {
	if !balances {
		return false
	}
	switch part {
	case PartReceipt, PartExpense:
		return true
	case PartTurnover:
		return view == ViewTurnovers
	}
	return false
}

// CurrencyUnitColumns name the view columns with the code and decimal places
// of the currency held in the dimension currency ("currency_id" gives
// "currency_code" and "currency_decimal_places").
func CurrencyUnitColumns(currency string) (code, decimals string) {
	base := strings.TrimSuffix(currency, "_id")
	return base + "_code", base + "_decimal_places"
}

// PeriodParameters are the period parameters a view takes.
func PeriodParameters(view RegisterView) []string {
	if view == ViewBalances {
		return []string{ParamAsOfDate}
	}
	return []string{ParamFromDate, ParamToDate}
}
