package appointment_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/appointment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestPlans(t *testing.T) {
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	shop, bay := id.New(), id.New()
	candidate := func(kind resource.Kind, first, last int) appointment.Candidate {
		return appointment.Candidate{ID: id.New(), Workshop: shop, Kind: kind, Qualification: id.New(), Free: []scheduling.Window{{StartsAt: start.Add(time.Duration(first) * time.Hour), EndsAt: start.Add(time.Duration(last) * time.Hour)}}}
	}
	post := candidate(resource.KindWorkplace, 0, 30)
	post.Bay = bay
	first, second := candidate(resource.KindEmployee, 0, 2), candidate(resource.KindEmployee, 24, 26)
	first.Employee, second.Employee = id.New(), id.New()
	other := candidate(resource.KindEmployee, 0, 30)
	other.Employee, other.Workshop = id.New(), id.New()
	tool := candidate(resource.KindEquipment, 0, 30)
	tool.Bay = id.New()
	duplicate := first
	duplicate.ID = id.New()
	for _, tt := range []struct {
		name string
		give appointment.Need
		want int
	}{
		{"no single shift", appointment.Need{Mechanics: 1, Duration: 4 * time.Hour}, 0},
		{"rotate between days", appointment.Need{Mechanics: 1, Split: true, Duration: 4 * time.Hour}, 1},
		{"employee counted once", appointment.Need{Mechanics: 2, Duration: time.Hour}, 0},
		{"wrong bay", appointment.Need{Mechanics: 1, Equipment: 1, Duration: time.Hour}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			plans := tt.give.Search([]appointment.Candidate{other, tool, duplicate, first, post, second})
			require.Len(t, plans, tt.want)
			if tt.want == 0 {
				return
			}
			require.Len(t, plans[0], 2)
			require.Equal(t, first.Employee, *plans[0][0].Team[1].EmployeeID)
			require.Equal(t, second.Employee, *plans[0][1].Team[1].EmployeeID)
			require.Len(t, plans[0].Allocations(), 4)
		})
	}
}
