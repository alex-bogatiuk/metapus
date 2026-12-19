package automation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
)

type failingUserResolver struct {
	reportUserResolver
	err error
}

func (r failingUserResolver) UserExists(context.Context, id.ID) (bool, error) { return false, r.err }

func TestDocumentFieldSubscriber(t *testing.T) {
	author, fixed := id.New(), id.New()
	lookupFailed := errors.New("database is restarting")
	for _, tt := range []struct {
		name    string
		trigger automations.TriggerType
		path    string
		doc     any
		lookup  error
		status  automations.HistoryStatus // of the document field subscriber
		reason  string
	}{
		{name: "field", path: "createdBy", doc: map[string]any{"createdBy": author.String()}, status: automations.HistorySuccess},
		{name: "path as in templates", path: " doc.createdBy ", doc: map[string]any{"createdBy": author.String()}, status: automations.HistorySuccess},
		{name: "nested field", path: "attributes.responsible", doc: map[string]any{"attributes": map[string]any{"responsible": author.String()}}, status: automations.HistorySuccess},
		{name: "missing field", path: "responsible", doc: map[string]any{"createdBy": author.String()}, status: automations.HistorySkipped, reason: `document field "responsible" is empty`},
		{name: "null", path: "approvedBy", doc: map[string]any{"approvedBy": nil}, status: automations.HistorySkipped, reason: `document field "approvedBy" is empty`},
		{name: "nil ID", path: "createdBy", doc: map[string]any{"createdBy": id.Nil().String()}, status: automations.HistorySkipped, reason: `document field "createdBy" is empty`},
		{name: "deleted document", path: "createdBy", doc: nil, status: automations.HistorySkipped, reason: `document field "createdBy" is empty`},
		{name: "not an ID", path: "number", doc: map[string]any{"number": "INV-1"}, status: automations.HistoryError, reason: `document field "number" does not hold a user`},
		{name: "not a string", path: "total", doc: map[string]any{"total": int64(7)}, status: automations.HistoryError, reason: `document field "total" does not hold a user`},
		{name: "ID of something else", path: "customerId", doc: map[string]any{"customerId": id.New().String()}, status: automations.HistoryError, reason: `document field "customerId" does not hold a user`},
		{name: "webhook body", trigger: automations.TriggerWebhook, path: "createdBy", doc: map[string]any{"createdBy": author.String()}, status: automations.HistoryError, reason: "incoming webhook cannot use document field subscribers"},
		{name: "failed lookup", path: "createdBy", doc: map[string]any{"createdBy": author.String()}, lookup: lookupFailed, status: automations.HistoryError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rule := automations.Rule{ID: id.New(), Name: "Rule", TriggerType: tt.trigger, ReactionType: automations.ReactionNotify, ActionTemplate: "plain text", Subscribers: []automations.Subscriber{
				{SubscriberType: automations.SubDocField, DocFieldPath: &tt.path},
				{SubscriberType: automations.SubUser, UserID: &fixed},
			}}
			history, adapter := &messageHistory{}, &captureMessage{}
			var resolver UserResolver = reportUserResolver{author}
			if tt.lookup != nil {
				resolver = failingUserResolver{err: tt.lookup}
			}
			engine, err := NewEngine(&eventRules{rules: []automations.Rule{rule}}, history, nil, nil, nil, map[string]Adapter{"internal_notification": adapter}, resolver)
			require.NoError(t, err)

			err = engine.HandleEvent(t.Context(), "posted", time.Now(), map[string]any{"doc": tt.doc})
			if tt.lookup != nil {
				require.ErrorIs(t, err, tt.lookup)
				require.Empty(t, adapter.messages, "the whole rule is retried")
				require.Len(t, history.entries, 1)
				return
			}
			require.NoError(t, err, "a retry would not find a user either")

			want := []string{fixed.String()}
			if tt.status == automations.HistorySuccess {
				want = append(want, author.String())
			}
			var got []string
			for _, message := range adapter.messages {
				var payload struct {
					TargetUsers []string `json:"target_users"`
					Message     string   `json:"message"`
				}
				require.NoError(t, json.Unmarshal([]byte(message.Text), &payload))
				require.Equal(t, "plain text", payload.Message)
				got = append(got, payload.TargetUsers...)
			}
			require.ElementsMatch(t, want, got)

			require.Len(t, history.entries, 2)
			if tt.reason != "" {
				require.Equal(t, tt.status, history.entries[0].Status)
				require.Equal(t, tt.reason, *history.entries[0].ErrorText)
			}
		})
	}
}
