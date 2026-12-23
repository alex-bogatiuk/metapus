package automations

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

func TestWebhookRule(t *testing.T) {
	path := "createdBy"
	for _, tt := range []struct {
		name     string
		reaction ReactionType
		subs     []SubscriberInput
		field    string
	}{
		{name: "normalized", reaction: ReactionNotify},
		{name: "report", reaction: ReactionGenerateReport, field: "reactionType"},
		{name: "doc field", reaction: ReactionNotify, subs: []SubscriberInput{{SubscriberType: SubDocField, DocFieldPath: &path}}, field: "subscribers"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			create := CreateRuleRequest{RuleSettings: RuleSettings{Name: "Webhook", TriggerType: TriggerWebhook, EventType: "posted", TargetEntities: []string{"document"}, ReactionType: tt.reaction, Subscribers: tt.subs}}
			update := UpdateRuleRequest{RuleSettings: RuleSettings{Name: create.Name, TriggerType: create.TriggerType, EventType: create.EventType, TargetEntities: create.TargetEntities, ReactionType: create.ReactionType, Subscribers: create.Subscribers}, Version: 1}
			create.Normalize()
			update.Normalize()
			require.Equal(t, "incoming_webhook", create.EventType)
			require.Equal(t, "incoming_webhook", update.EventType)
			require.Empty(t, create.TargetEntities)
			require.Empty(t, update.TargetEntities)
			for _, err := range []error{create.Validate(t.Context()), update.Validate(t.Context())} {
				if tt.field == "" {
					require.NoError(t, err)
				} else {
					var appErr *apperror.AppError
					require.ErrorAs(t, err, &appErr)
					require.Equal(t, http.StatusBadRequest, appErr.HTTPStatus)
					require.Equal(t, tt.field, appErr.Details["field"])
				}
			}
		})
	}
}

func TestDocumentFieldSubscriberNeedsADocument(t *testing.T) {
	path := "createdBy"
	subs := []SubscriberInput{{SubscriberType: SubDocField, DocFieldPath: &path}}
	for _, tt := range []struct {
		trigger TriggerType
		event   string
		allowed bool
	}{
		{TriggerEntityEvent, "posted", true},
		{TriggerScheduled, "cron:0 0 9 * * *", false},
		{TriggerWebhook, "", false},
	} {
		t.Run(string(tt.trigger), func(t *testing.T) {
			create := CreateRuleRequest{RuleSettings: RuleSettings{Name: "Rule", TriggerType: tt.trigger, EventType: tt.event, ReactionType: ReactionNotify, Subscribers: subs}}
			update := UpdateRuleRequest{RuleSettings: RuleSettings{Name: "Rule", TriggerType: tt.trigger, EventType: tt.event, ReactionType: ReactionNotify, Subscribers: subs}, Version: 1}
			for _, err := range []error{create.Validate(t.Context()), update.Validate(t.Context())} {
				if tt.allowed {
					require.NoError(t, err)
				} else {
					appErr, ok := apperror.AsAppError(err)
					require.True(t, ok)
					require.Equal(t, "subscribers", appErr.Details["field"])
				}
			}
		})
	}
}

func TestWebhookTokenCredential(t *testing.T) {
	token, hash := GenerateWebhookToken()
	require.True(t, strings.HasPrefix(token, "mwh_"))
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, "mwh_"))
	require.NoError(t, err)
	require.Len(t, decoded, 32)
	require.Equal(t, sha256.Sum256([]byte(token)), hash)
	require.True(t, VerifyWebhookToken(token, hash[:]))
	require.False(t, VerifyWebhookToken("wrong", hash[:]))
	require.False(t, VerifyWebhookToken(token, nil))
	require.False(t, VerifyWebhookToken(token, hash[:31]))
	require.False(t, VerifyWebhookToken(token, append(hash[:], 0)))
	empty := sha256.Sum256(nil)
	require.False(t, VerifyWebhookToken("", empty[:]))
}
