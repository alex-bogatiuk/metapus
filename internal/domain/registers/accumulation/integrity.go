package accumulation

import (
	"context"
	"errors"
	"time"
)

// IntegritySampleLimit is how many differing combinations a check lists.
const IntegritySampleLimit = 50

// ErrRegisterBusy means a rebuild gave up waiting for the postings that hold
// the register's tables.
var ErrRegisterBusy = errors.New("register is busy")

// BalanceDrift is a combination of dimensions whose stored balance is not the
// sum of its movements. The maps are keyed by column; resources are in their
// stored units.
type BalanceDrift struct {
	Dimensions map[string]string `json:"dimensions"`
	Stored     map[string]string `json:"stored"`
	Computed   map[string]string `json:"computed"`
}

// IntegrityReport compares the balances of one register with its movements.
// A stored zero and no row mean the same, so neither is a mismatch.
type IntegrityReport struct {
	RegisterKey   string         `json:"registerKey"`
	RegisterLabel string         `json:"registerLabel"`
	BalancesTable string         `json:"balancesTable"`
	CheckedAt     time.Time      `json:"checkedAt"`
	Mismatches    int            `json:"mismatches"`
	Samples       []BalanceDrift `json:"samples"`
}

// IntegrityCheckResult is the reports of the checked registers, by key.
type IntegrityCheckResult struct {
	Registers []IntegrityReport `json:"registers"`
}

// RebuildBalancesResult is what a rebuild changed in the balances table.
type RebuildBalancesResult struct {
	WrittenRows int64 `json:"writtenRows"`
	DeletedRows int64 `json:"deletedRows"`
}

// AnalyzeResult lists the tables whose planner statistics were refreshed.
type AnalyzeResult struct {
	Tables []string `json:"tables"`
}

// IntegrityStore checks and repairs the balances tables of Balances
// registers.
type IntegrityStore interface {
	// CheckBalances compares the balances with the movements and lists up to
	// IntegritySampleLimit differing combinations.
	CheckBalances(ctx context.Context, schema *Schema) (IntegrityReport, error)
	// RebuildBalances writes the balances the movements sum up to. It needs a
	// read committed transaction and holds the postings of the register back until it ends;
	// ErrRegisterBusy when the tables are not free soon.
	RebuildBalances(ctx context.Context, schema *Schema) (RebuildBalancesResult, error)
	// AnalyzeTable refreshes the planner statistics of a register's table.
	AnalyzeTable(ctx context.Context, table string) error
}
