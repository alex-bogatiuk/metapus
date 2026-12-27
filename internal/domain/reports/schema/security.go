package schema

// Source declares every pre-aggregation input and its entity policy. Aliases
// are fixed by the dataset registration, never accepted from HTTP parameters.
type Source struct {
	Key, Entity, Alias string
	// View is the virtual table of an accumulation register source (Entity
	// is the register's key); a catalog or document source leaves it empty.
	View      RegisterView
	Relations []SourceRelation
	// Optional lets the report run while the option the source belongs to is
	// disabled: without the source and the fields whose Access names it. The
	// executor asks ReadConstraints.RegisterView whether it is there. A missing
	// right refuses the report as for any source.
	Optional bool
}

// RegisterView is a virtual table of an accumulation register.
type RegisterView string

const (
	// ViewMovements is the register's movements in the period: each row with
	// its period, recorder, dimensions and resources.
	ViewMovements RegisterView = "movements"
	// ViewBalances is the balances (остатки) at as_of_date, or the current
	// balances without it. A register of balances only.
	ViewBalances RegisterView = "balances"
	// ViewTurnovers sums the movements of the period (обороты).
	ViewTurnovers RegisterView = "turnovers"
	// ViewBalancesAndTurnovers is the opening balance, receipt, expense and
	// closing balance of the period (остатки и обороты). A register of
	// balances only.
	ViewBalancesAndTurnovers RegisterView = "balances_and_turnovers"
)

// Period parameters of register views. A date (YYYY-MM-DD) is a day in the
// tenant's time zone; an RFC3339 value is a moment. from_date starts the
// period, to_date ends it (a date includes its day, a moment is excluded),
// as_of_date is the moment of balances (a date: the end of its day).
const (
	ParamFromDate = "from_date"
	ParamToDate   = "to_date"
	ParamAsOfDate = "as_of_date"
)

type SourceRelation struct {
	Entity, Alias, Column string
	// Required excludes the source row if the reference is inaccessible. This
	// is used for scope dimensions before SUM, not to mask aggregate outputs.
	Required bool
}

type FieldAccess struct {
	Entity string
	Fields []string
}
