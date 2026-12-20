package registermaintenance

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
)

type movement struct {
	entity.MovementBase
	ItemID   id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

// checks is a store that only checks; a rebuild would panic.
type checks struct{ accumulation.IntegrityStore }

func (checks) CheckBalances(_ context.Context, schema *accumulation.Schema) (accumulation.IntegrityReport, error) {
	return accumulation.IntegrityReport{RegisterKey: schema.Key, Mismatches: 1, Samples: []accumulation.BalanceDrift{{}}}, nil
}

// Only registers that keep balances are checked and rebuilt, in key order.
func TestOnlyBalancesRegistersAreChecked(t *testing.T) {
	t.Parallel()
	register := func(key string, kind accumulation.Kind) accumulation.Declared {
		return accumulation.New[movement](accumulation.Definition{Key: key, Label: key, Table: "reg_" + key, Kind: kind})
	}
	s := New(checks{}, nil, nil, []accumulation.Declared{
		register("stock", accumulation.Balances), register("sales", accumulation.Turnovers), register("funds", accumulation.Balances),
	})
	keys := func(key string) []string {
		result, err := s.Check(t.Context(), key)
		require.NoError(t, err)
		var keys []string
		for _, r := range result.Registers {
			keys = append(keys, r.RegisterKey)
		}
		return keys
	}
	require.Equal(t, []string{"funds", "stock"}, keys(""))
	require.Equal(t, []string{"stock"}, keys("stock"))

	for _, key := range []string{"sales", "unknown"} {
		_, checkErr := s.Check(t.Context(), key)
		_, rebuildErr := s.Rebuild(t.Context(), key, "")
		for _, err := range []error{checkErr, rebuildErr} {
			var missing *apperror.AppError
			require.ErrorAs(t, err, &missing)
			require.Equal(t, http.StatusNotFound, missing.HTTPStatus)
		}
	}
}

// The differing combinations bypass the reader's profile, so a limited
// administrator learns only how many there are.
func TestSamplesNeedAnUnlimitedReader(t *testing.T) {
	t.Parallel()
	s := New(checks{}, nil, nil, []accumulation.Declared{
		accumulation.New[movement](accumulation.Definition{Key: "stock", Label: "stock", Table: "reg_stock", Kind: accumulation.Balances}),
	})
	for _, unlimited := range []bool{true, false} {
		result, err := s.Check(security.WithDataScope(t.Context(), &security.DataScope{IsAdmin: unlimited}), "")
		require.NoError(t, err)
		require.Equal(t, 1, result.Registers[0].Mismatches)
		require.Equal(t, unlimited, len(result.Registers[0].Samples) == 1)
	}
}
