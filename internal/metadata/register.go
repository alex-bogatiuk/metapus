package metadata

// RegisterMeta describes a declarative accumulation register for reads:
// the tables its report views select from and the fields they group and sum.
// It is plain data, so the metadata layer needs no domain package; the
// HTTP registry derives it from the register's schema.
type RegisterMeta struct {
	// Balances is true for a register of balances (остатки), false for one
	// of turnovers (обороты).
	Balances       bool
	MovementsTable string
	// BalancesTable is empty for a register of turnovers.
	BalancesTable          string
	MonthlyTotalsTable     string
	MonthlyBoundariesTable string
	MonthlyDirtyTable      string
	Dimensions             []RegisterField
	Resources              []RegisterField
	// Attributes are columns of the movements table alone.
	Attributes []RegisterField
}

// RegisterFieldType is how a register field is stored.
type RegisterFieldType string

const (
	RegisterRef      RegisterFieldType = "ref"
	RegisterTypedRef RegisterFieldType = "typed_ref"
	RegisterText     RegisterFieldType = "text"
	RegisterDate     RegisterFieldType = "date"
	RegisterQuantity RegisterFieldType = "quantity"
	RegisterAmount   RegisterFieldType = "amount"
)

// RegisterField is a dimension, resource or attribute of a register.
type RegisterField struct {
	Column string
	Label  string
	Type   RegisterFieldType
	// Optional marks a dimension or attribute that may be empty: the report
	// views read its stored empty value as NULL.
	Optional bool
	// Ref is the entity key of a reference field.
	Ref string
	// RefTypes are the entity names a composite reference may hold.
	RefTypes []string
	// Currency is the column of the dimension that holds an amount's currency.
	Currency string
}

// Dimension returns the register's dimension in column.
func (m *RegisterMeta) Dimension(column string) (RegisterField, bool) {
	for _, f := range m.Dimensions {
		if f.Column == column {
			return f, true
		}
	}
	return RegisterField{}, false
}

// Resource returns the register's resource in column.
func (m *RegisterMeta) Resource(column string) (RegisterField, bool) {
	for _, f := range m.Resources {
		if f.Column == column {
			return f, true
		}
	}
	return RegisterField{}, false
}
