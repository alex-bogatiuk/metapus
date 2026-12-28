// Package execution records the time of an assigned employee or a crew.
// All instants are UTC, at millisecond precision. Intervals are half-open.
package execution

import (
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Assignment struct {
	Order     id.ID
	Code      int
	Performer id.ID
	Crew      bool
}

type State string

const (
	Ready    State = "ready"
	Working  State = "working"
	Paused   State = "paused"
	Idle     State = "idle"
	Finished State = "finished"
)

type Mark struct {
	Revision int       `json:"revision"`
	State    State     `json:"state"`
	At       time.Time `json:"at"`
}

type Change struct {
	Action string
	Reason string
	Target int
	At     time.Time
}

type Terms struct {
	Basis         types.MinorUnits
	PercentBP     int
	TargetMinutes int
}

// Earned rounds only the final amount. The allocated output has already
// received its share of any residual minor units.
func (t Terms) Earned(workMS int64) types.MinorUnits {
	if t.TargetMinutes <= 0 || workMS <= 0 {
		return 0
	}
	goal := int64(t.TargetMinutes) * time.Minute.Milliseconds()
	den := big.NewInt(goal * 10000)
	n := big.NewInt(int64(t.Basis))
	n.Mul(n, big.NewInt(int64(t.PercentBP)))
	n.Mul(n, big.NewInt(min(workMS, goal)))
	n.Add(n, new(big.Int).Rsh(den, 1))
	return types.MinorUnits(n.Quo(n, den).Int64())
}

func (t Terms) Validate() error {
	if t.Basis < 0 || t.PercentBP <= 0 || t.PercentBP > 10000 || t.TargetMinutes <= 0 || t.TargetMinutes > 525600 {
		return apperror.NewValidation("Укажите процент от выработки до 100 % и цель от 1 до 525600 минут")
	}
	return nil
}

type Clock struct {
	Revision int
	Marks    []Mark
	Terms    Terms
}

func (c Clock) State() State {
	if len(c.Marks) == 0 {
		return Ready
	}
	return c.Marks[len(c.Marks)-1].State
}

// Replay applies a stored revision, including corrections to earlier marks.
func (c *Clock) Replay(change Change, terms Terms) {
	c.Revision++
	c.Terms = terms
	switch change.Action {
	case "agree":
	case "void":
		c.Marks = nil
	case "correct":
		for i, m := range c.Marks {
			if m.Revision == change.Target {
				c.Marks[i].At = change.At
				break
			}
		}
	default:
		c.Marks = append(c.Marks, Mark{c.Revision, next(change.Action), change.At})
	}
}

func next(action string) State {
	switch action {
	case "start", "restart", "resume":
		return Working
	case "pause":
		return Paused
	case "idle":
		return Idle
	case "finish":
		return Finished
	default:
		return ""
	}
}

func (c Clock) Apply(change Change, terms Terms, now time.Time) (Clock, error) {
	invalid := apperror.NewValidation("Действие недоступно в текущем состоянии задания")
	state := c.State()
	switch change.Action {
	case "start":
		if state != Ready {
			return c, invalid
		}
	case "pause", "idle":
		if state != Working {
			return c, invalid
		}
	case "resume":
		if state != Paused && state != Idle {
			return c, invalid
		}
	case "finish":
		if state != Working && state != Paused && state != Idle {
			return c, invalid
		}
	case "restart":
		if state != Finished {
			return c, invalid
		}
	case "void":
		if state == Ready {
			return c, invalid
		}
	case "agree":
		if state != Finished {
			return c, invalid
		}
		if err := terms.Validate(); err != nil {
			return c, err
		}
	case "correct":
		if !slices.ContainsFunc(c.Marks, func(m Mark) bool { return m.Revision == change.Target && !m.At.Equal(change.At) }) {
			return c, invalid
		}
	default:
		return c, invalid
	}
	if slices.Contains([]string{"correct", "idle", "restart", "void", "agree"}, change.Action) && strings.TrimSpace(change.Reason) == "" {
		return c, apperror.NewValidation("Укажите причину или основание изменения")
	}
	if change.Action != "agree" {
		terms = c.Terms
	}
	if change.Action == "void" {
		terms = Terms{}
	}
	result := Clock{Revision: c.Revision, Marks: slices.Clone(c.Marks)}
	result.Replay(change, terms)
	for i, m := range result.Marks {
		if m.At.IsZero() || m.At.After(now) || m.At.Year() < 1 || i > 0 && !m.At.After(result.Marks[i-1].At) {
			return c, apperror.NewValidation("Проверьте время отметок. Каждая должна быть позже предыдущей и не позже текущего времени")
		}
	}
	return result, nil
}

type Totals struct {
	WorkMS  int64 `json:"workMs"`
	PauseMS int64 `json:"pauseMs"`
	IdleMS  int64 `json:"idleMs"`
}

func (c Clock) Totals(now time.Time) Totals {
	var out Totals
	for i, m := range c.Marks {
		end := now
		if i+1 < len(c.Marks) {
			end = c.Marks[i+1].At
		}
		ms := max(int64(0), end.UnixMilli()-m.At.UnixMilli())
		switch m.State {
		case Working:
			out.WorkMS += ms
		case Paused:
			out.PauseMS += ms
		case Idle:
			out.IdleMS += ms
		}
	}
	return out
}
