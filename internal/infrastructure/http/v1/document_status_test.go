package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

func TestStatusDurations(t *testing.T) {
	t.Parallel()
	// A done document can be reopened, like a customer order.
	model := entity.StatusModel{
		Column: "status", Initial: "open",
		Values: []entity.StatusValue{{Value: "open", Label: "Открыт"}, {Value: "work", Label: "В работе"}, {Value: "done", Label: "Выполнен", Closed: true}},
		Transitions: []entity.StatusTransition{
			{From: []string{"open"}, To: "work"}, {From: []string{"work"}, To: "open"}, {From: []string{"work"}, To: "done"},
			{From: []string{"done"}, To: "work", Permission: "reopen", Label: "Возобновление"},
		},
	}
	start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	type change struct {
		status string
		minute int
	}
	row := func(status string, minutes int64, visits int, ongoing bool) dto.DocumentStatusDuration {
		return dto.DocumentStatusDuration{Status: status, StatusLabel: model.Label(status), TotalSeconds: minutes * 60, Visits: visits, Ongoing: ongoing}
	}
	const none = int64(-1)
	tests := []struct {
		name    string
		give    []change
		now     int
		want    []int64 // minutes in each status of give
		summary []dto.DocumentStatusDuration
		work    int64
	}{
		{name: "no history", now: 5, summary: []dto.DocumentStatusDuration{}},
		{
			name: "the current status counts until now",
			give: []change{{"open", 0}, {"work", 30}}, now: 90,
			want: []int64{30, 60}, summary: []dto.DocumentStatusDuration{row("open", 30, 1, false), row("work", 60, 1, true)}, work: 90,
		},
		{
			name: "returns add up and a closed document stops the clock",
			give: []change{{"open", 0}, {"work", 10}, {"open", 25}, {"work", 30}, {"done", 50}}, now: 300,
			want: []int64{10, 15, 5, 20, none}, summary: []dto.DocumentStatusDuration{row("open", 15, 2, false), row("work", 35, 2, false), row("done", 0, 1, false)}, work: 50,
		},
		{
			name: "the time a document was closed before it was reopened is not work",
			give: []change{{"work", 0}, {"done", 10}, {"work", 110}}, now: 115,
			want: []int64{10, 100, 5}, summary: []dto.DocumentStatusDuration{row("work", 15, 2, true), row("done", 100, 1, false)}, work: 15,
		},
		{
			name: "closed again after a reopening",
			give: []change{{"work", 0}, {"done", 10}, {"work", 30}, {"done", 35}}, now: 500,
			want: []int64{10, 20, 5, none}, summary: []dto.DocumentStatusDuration{row("work", 15, 2, false), row("done", 20, 2, false)}, work: 15,
		},
		{
			name: "every closed interval is kept apart from the work",
			give: []change{{"work", 0}, {"done", 1}, {"work", 3}, {"done", 7}, {"work", 15}}, now: 31,
			want: []int64{1, 2, 4, 8, 16}, summary: []dto.DocumentStatusDuration{row("work", 21, 3, true), row("done", 10, 2, false)}, work: 21,
		},
		{
			name: "a clock behind the database's gives no negative time",
			give: []change{{"open", 10}}, now: 9,
			want: []int64{0}, summary: []dto.DocumentStatusDuration{row("open", 0, 1, true)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := make([]dto.DocumentStatusChange, len(tt.give))
			for i, c := range tt.give {
				items[i] = dto.DocumentStatusChange{Status: c.status, StatusLabel: model.Label(c.status), ChangedAt: start.Add(time.Duration(c.minute) * time.Minute)}
			}
			summary, work := statusDurations(model, items, start.Add(time.Duration(tt.now)*time.Minute))
			require.Equal(t, tt.summary, summary)
			require.Equal(t, tt.work*60, work)
			for i, want := range tt.want {
				if want == none {
					require.Nil(t, items[i].DurationSeconds)
					continue
				}
				require.NotNil(t, items[i].DurationSeconds)
				require.Equal(t, want*60, *items[i].DurationSeconds)
			}
		})
	}
}

// A user who reads the document but not its status gets an empty history; the
// handler answers before it reads the history (there is no database here).
func TestStatusHistoryHidesTheStatusFieldPolicy(t *testing.T) {
	def := entity.Definition{Key: "ticket", Statuses: entity.StatusModel{Column: "status", Initial: "open", Values: []entity.StatusValue{{Value: "open", Label: "Открыт"}}}}
	router := gin.New()
	router.GET("/:id", statusHistoryHandler(def, func(context.Context, id.ID) (*struct{}, error) { return new(struct{}), nil }))
	ctx := security.WithFieldPolicies(t.Context(), map[string]*security.FieldPolicy{"ticket:read": {AllowedFields: []string{"*", "-status"}}})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/"+id.New().String(), nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"items":[],"summary":[],"workSeconds":0}`, rec.Body.String())
}
