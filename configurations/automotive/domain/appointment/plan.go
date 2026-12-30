package appointment

import (
	"cmp"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Candidate already has the requested qualification. Free is clipped at
// the end of the last local day of its validity.
type Candidate struct {
	ID, Workshop, Bay, Employee, Qualification id.ID
	Kind                                       resource.Kind
	Name                                       string
	Priority, Level                            int
	Free                                       []scheduling.Window
}

type Need struct {
	Mechanics, Equipment int
	Duration             time.Duration
	Split                bool
}

type Assignment struct {
	ResourceID      id.ID         `json:"resourceId"`
	QualificationID id.ID         `json:"qualificationId"`
	Kind            resource.Kind `json:"kind"`
	Name            string        `json:"name"`
	EmployeeID      *id.ID        `json:"employeeId,omitempty"`
}

type Interval struct {
	StartsAt time.Time    `json:"startsAt"`
	EndsAt   time.Time    `json:"endsAt"`
	Team     []Assignment `json:"team"`
}

type Plan []Interval

func (p Plan) Allocations() []resource_booking.AllocationLine {
	if len(p) == 0 {
		return nil
	}
	out := make([]resource_booking.AllocationLine, 0, len(p)*len(p[0].Team))
	for _, part := range p {
		for _, r := range part.Team {
			out = append(out, resource_booking.AllocationLine{LineID: id.New(), LineNo: len(out) + 1, ResourceID: r.ResourceID, QualificationID: &r.QualificationID, StartsAt: part.StartsAt, EndsAt: part.EndsAt, Units: 1})
		}
	}
	return out
}

func (c Candidate) assignment() Assignment {
	a := Assignment{ResourceID: c.ID, QualificationID: c.Qualification, Kind: c.Kind, Name: c.Name}
	if c.Kind == resource.KindEmployee {
		a.EmployeeID = &c.Employee
	}
	return a
}

// Free is ordered and merged by the availability adapter. A binary search
// avoids sorting the entire month again for each boundary and candidate.
func (c Candidate) covers(from, to time.Time) bool {
	i, _ := slices.BinarySearchFunc(c.Free, to, func(w scheduling.Window, t time.Time) int { return w.EndsAt.Compare(t) })
	return i < len(c.Free) && !c.Free[i].StartsAt.After(from)
}

func (n Need) team(bay Candidate, pool []Candidate, start, end time.Time) []Assignment {
	if !bay.covers(start, end) {
		return nil
	}
	team := make([]Assignment, 1, 1+n.Mechanics+n.Equipment)
	team[0] = bay.assignment()
	people := make(map[id.ID]bool, n.Mechanics)
	equipment := 0
	for _, c := range pool {
		if !c.covers(start, end) {
			continue
		}
		switch c.Kind {
		case resource.KindEmployee:
			if id.IsNil(c.Employee) || people[c.Employee] || len(people) >= n.Mechanics {
				continue
			}
			people[c.Employee] = true
		case resource.KindEquipment:
			if equipment >= n.Equipment {
				continue
			}
			equipment++
		default:
			continue
		}
		team = append(team, c.assignment())
		if len(people) == n.Mechanics && equipment == n.Equipment {
			return team
		}
	}
	return nil
}

// Search uses real free-window boundaries, never a sampling grid. A fixed
// bay anchors each plan. A split visit can hand over to the next shift.
func (n Need) Search(candidates []Candidate) []Plan {
	const limit = 5
	plans := make([]Plan, 0, limit)
	if n.Duration <= 0 || n.Mechanics < 1 || n.Equipment < 0 {
		return plans
	}
	ranked := slices.Clone(candidates)
	slices.SortStableFunc(ranked, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(b.Level, a.Level), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	for _, bay := range ranked {
		if bay.Kind != resource.KindWorkplace || id.IsNil(bay.Bay) || id.IsNil(bay.Workshop) {
			continue
		}
		pool := make([]Candidate, 0, len(ranked))
		points := make([]time.Time, 0, len(ranked)*2)
		for _, c := range ranked {
			if c.Workshop != bay.Workshop || (!id.IsNil(c.Bay) && c.Bay != bay.Bay) {
				continue
			}
			if c.Kind != resource.KindWorkplace {
				pool = append(pool, c)
			}
			for _, w := range c.Free {
				points = append(points, w.StartsAt, w.EndsAt)
			}
		}
		slices.SortFunc(points, time.Time.Compare)
		points = slices.CompactFunc(points, time.Time.Equal)
		parts := make(Plan, 0, len(points))
		for i, start := range points {
			if i+1 == len(points) {
				break
			}
			end := start.Add(n.Duration)
			if n.Split {
				end = points[i+1]
			}
			team := n.team(bay, pool, start, end)
			if team == nil {
				continue
			}
			if n.Split && len(parts) > 0 {
				last := &parts[len(parts)-1]
				if last.EndsAt.Equal(start) && slices.EqualFunc(last.Team, team, func(a, b Assignment) bool { return a.ResourceID == b.ResourceID }) {
					last.EndsAt = end
					continue
				}
			}
			parts = append(parts, Interval{start, end, team})
			if !n.Split && len(parts) == limit {
				break
			}
		}
		for i := range min(limit, len(parts)) {
			left := n.Duration
			plan := make(Plan, 0, 1)
			for _, w := range parts[i:] {
				if w.EndsAt.Sub(w.StartsAt) > left {
					w.EndsAt = w.StartsAt.Add(left)
				}
				plan = append(plan, w)
				left -= w.EndsAt.Sub(w.StartsAt)
				if left == 0 {
					break
				}
			}
			if left > 0 {
				break
			}
			plans = append(plans, plan)
		}
	}
	slices.SortStableFunc(plans, func(a, b Plan) int {
		return cmp.Or(a[0].StartsAt.Compare(b[0].StartsAt), a[len(a)-1].EndsAt.Compare(b[len(b)-1].EndsAt))
	})
	return plans[:min(limit, len(plans))]
}
