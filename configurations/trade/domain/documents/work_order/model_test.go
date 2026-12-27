package work_order

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestPerformerAllocationByWork(t *testing.T) {
	const one = types.Quantity(types.QuantityScale)
	first, second, team := id.New(), id.New(), id.New()
	for _, tt := range []struct {
		name      string
		status    state.Status
		people    []PerformerLine
		wantError string
	}{
		{"partial while working", state.Working, []PerformerLine{{WorkCode: 1, EmployeeID: &first, Share: one * 70}}, ""},
		{"four decimal places", state.Completed, []PerformerLine{{WorkCode: 1, EmployeeID: &first, Share: 333333}, {WorkCode: 1, EmployeeID: &second, Share: 666667}}, ""},
		{"short by one ten-thousandth", state.Completed, []PerformerLine{{WorkCode: 1, EmployeeID: &first, Share: 100*one - 1}}, "100%"},
		{"over 100 even in a draft", state.Draft, []PerformerLine{{WorkCode: 1, EmployeeID: &first, Share: one * 100}, {WorkCode: 1, CrewID: &team, Share: 1}}, "100%"},
		{"duplicate employee", state.Completed, []PerformerLine{{WorkCode: 1, EmployeeID: &first, Share: one * 50}, {WorkCode: 1, EmployeeID: &first, Share: one * 50}}, "один раз"},
		{"both employee and crew", state.Working, []PerformerLine{{WorkCode: 1, EmployeeID: &first, CrewID: &team, Share: one}}, "одного сотрудника"},
		{"unknown work", state.Draft, []PerformerLine{{WorkCode: 2, EmployeeID: &first, Share: one}}, "код работы"},
		{"missing allocation", state.Closed, nil, "100%"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := WorkOrder{Document: entity.NewDocument(), OrganizationID: new(id.New()), CustomerID: id.New(), CurrencyID: id.New(), Status: tt.status,
				Works: []WorkLine{{ItemID: id.New(), Quantity: one, WorkCode: 1}}, Performers: tt.people}
			err := doc.Validate(t.Context())
			if tt.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantError)
			}
		})
	}
}

// A deleted operation must never silently pass its resources to a newly added one.
func TestWorkCodeAssignment(t *testing.T) {
	const one = types.Quantity(types.QuantityScale)
	work := id.New()
	saved := WorkOrder{Works: []WorkLine{{ItemID: work, LineID: id.New(), WorkCode: 1}, {ItemID: work, LineID: id.New(), WorkCode: 2}}}
	doc := WorkOrder{Document: entity.NewDocument(), OrganizationID: new(id.New()), CustomerID: id.New(), CurrencyID: id.New(), WarehouseID: new(id.New()), Status: state.Working,
		Works:     []WorkLine{{ItemID: work, Quantity: one}, {ItemID: work, LineID: saved.Works[1].LineID, Quantity: one}},
		Materials: []MaterialLine{{WorkCode: 1, ItemID: id.New(), Quantity: one}}}
	require.NoError(t, doc.assignCodes(&saved))
	require.Equal(t, 3, doc.Works[0].WorkCode)
	require.Equal(t, 2, doc.Works[1].WorkCode)
	require.ErrorContains(t, doc.Validate(t.Context()), "материала")
	doc.Materials[0].WorkCode = 2
	require.NoError(t, doc.Validate(t.Context()))
	doc.Works[0].WorkCode = math.MaxInt32 + 1
	require.ErrorContains(t, doc.Validate(t.Context()), "код")
}
