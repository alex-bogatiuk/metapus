package automations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

func TestValidationDoesNotApplyDefaultsToCaller(t *testing.T) {
	rule := CreateRuleRequest{RuleSettings: RuleSettings{Name: "Test", TriggerType: TriggerEntityEvent, EventType: "posted", ReactionType: ReactionNotify}}
	before := rule
	require.NoError(t, rule.Validate(t.Context()))
	require.Equal(t, before, rule)
	rule.Normalize()
	require.Equal(t, "info", rule.NotifSeverity)
	require.Equal(t, "text", rule.MessageFormat)
	require.Equal(t, 3, rule.MaxRetries)
	account := CreateAccountRequest{Name: "Test", AccountType: AccountTelegram}
	require.NoError(t, account.Validate(t.Context()))
	require.Nil(t, account.Config)
	account.Normalize()
	require.NotNil(t, account.Config)
}

// ── Account Validation ─────────────────────────────────────────────────────

func TestCreateAccountRequest_Validate_OK(t *testing.T) {
	req := &CreateAccountRequest{
		Name:        "Main Telegram Bot",
		AccountType: AccountTelegram,
		IsActive:    true,
		Credentials: "123456:TOKEN",
	}
	req.Normalize()
	if err := req.Validate(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Config should be auto-initialized
	if req.Config == nil {
		t.Fatal("Config should be auto-initialized to empty map")
	}
}

func TestCreateAccountRequest_Validate_Errors(t *testing.T) {
	cases := []struct {
		name string
		req  CreateAccountRequest
	}{
		{"empty name", CreateAccountRequest{AccountType: AccountTelegram}},
		{"empty account type", CreateAccountRequest{Name: "y"}},
		{"invalid account type", CreateAccountRequest{Name: "y", AccountType: "fax"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.req.Validate(context.Background()); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestUpdateAccountRequest_Validate_VersionRequired(t *testing.T) {
	req := &UpdateAccountRequest{Name: "x", Version: 0}
	if err := req.Validate(context.Background()); err == nil {
		t.Fatal("expected validation error for version < 1")
	}
}

func TestCreateAccountRequest_AllAccountTypes(t *testing.T) {
	types := []AccountType{AccountTelegram, AccountEmail, AccountWebhook, AccountRocketChat, AccountSlack}
	for _, at := range types {
		req := &CreateAccountRequest{Name: "n", AccountType: at}
		req.Normalize()
		if err := req.Validate(context.Background()); err != nil {
			t.Fatalf("type %s should be valid: %v", at, err)
		}
	}
}

// ── Channel Validation ─────────────────────────────────────────────────────

func TestCreateChannelRequest_Validate_OK(t *testing.T) {
	accID := id.New()
	req := &CreateChannelRequest{
		Name:        "Main Chat",
		AccountID:   accID,
		Destination: map[string]any{"chat_id": "-100123"},
		IsActive:    true,
	}
	req.Normalize()
	if err := req.Validate(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Destination should be preserved
	if req.Destination == nil {
		t.Fatal("Destination should not be nil")
	}
}

func TestCreateChannelRequest_Validate_Errors(t *testing.T) {
	accID := id.New()
	cases := []struct {
		name string
		req  CreateChannelRequest
	}{
		{"empty name", CreateChannelRequest{AccountID: accID}},
		{"nil accountId", CreateChannelRequest{Name: "y"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.req.Validate(context.Background()); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestUpdateChannelRequest_Validate_VersionRequired(t *testing.T) {
	accID := id.New()
	req := &UpdateChannelRequest{Name: "x", AccountID: accID, Version: 0}
	if err := req.Validate(context.Background()); err == nil {
		t.Fatal("expected validation error for version < 1")
	}
}

// ── Rule Validation ─────────────────────────────────────────────────────────

func TestCreateRuleRequest_Validate_OK(t *testing.T) {
	chID := id.New()
	req := &CreateRuleRequest{RuleSettings: RuleSettings{
		Name:           "Price Alert",
		TriggerType:    TriggerEntityEvent,
		EventType:      "posted",
		ReactionType:   ReactionNotify,
		ActionTemplate: "Doc #{{ .doc.number }}",
		Subscribers: []SubscriberInput{
			{SubscriberType: SubChannel, ChannelID: &chID, DeliveryMethod: "push"},
		},
		IsActive: true,
	}}
	req.Normalize()
	if err := req.Validate(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Defaults should be applied
	if req.MessageFormat != "text" {
		t.Fatalf("expected default MessageFormat 'text', got %q", req.MessageFormat)
	}
	if req.MaxRetries != 3 {
		t.Fatalf("expected default MaxRetries 3, got %d", req.MaxRetries)
	}
}

func TestCreateRuleRequest_Validate_Errors(t *testing.T) {
	cases := []struct {
		name string
		req  CreateRuleRequest
	}{
		{"empty name", CreateRuleRequest{RuleSettings: RuleSettings{EventType: "posted", TriggerType: TriggerEntityEvent, ReactionType: ReactionNotify}}},
		{"empty eventType", CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", TriggerType: TriggerEntityEvent, ReactionType: ReactionNotify}}},
		{"invalid triggerType", CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "posted", TriggerType: "bad", ReactionType: ReactionNotify}}},
		{"invalid reactionType", CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "posted", TriggerType: TriggerEntityEvent, ReactionType: "bad"}}},
		{"unknown entity event action", CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "unknown_action", TriggerType: TriggerEntityEvent, ReactionType: ReactionNotify}}},
		{"scheduled without cron prefix", CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "daily", TriggerType: TriggerScheduled, ReactionType: ReactionNotify}}},
		{"unsupported chain", CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "posted", TriggerType: TriggerEntityEvent, ReactionType: "chain"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.req.Validate(context.Background()); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestCreateRuleRequest_ScheduledWithCron(t *testing.T) {
	req := &CreateRuleRequest{RuleSettings: RuleSettings{
		Name:         "Hourly Report",
		TriggerType:  TriggerScheduled,
		EventType:    "cron:0 0 * * * *", // 6-field: sec min hr dom mon dow
		ReactionType: ReactionNotify,
		IsActive:     true,
	}}
	req.Normalize()
	if err := req.Validate(context.Background()); err != nil {
		t.Fatalf("scheduled rule with cron: prefix should be valid: %v", err)
	}
}

func TestRemovedReactionsAreRejectedOnCreateAndUpdate(t *testing.T) {
	for _, reaction := range []ReactionType{"chain", "create_record"} {
		create := CreateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "posted", TriggerType: TriggerEntityEvent, ReactionType: reaction}}
		update := UpdateRuleRequest{RuleSettings: RuleSettings{Name: "x", EventType: "posted", TriggerType: TriggerEntityEvent, ReactionType: reaction}, Version: 1}
		if err := create.Validate(context.Background()); err == nil {
			t.Fatal("unsupported create reaction was accepted")
		}
		if err := update.Validate(context.Background()); err == nil {
			t.Fatal("unsupported update reaction was accepted")
		}
	}
}

func TestUpdateRuleRequest_Validate_VersionRequired(t *testing.T) {
	req := &UpdateRuleRequest{RuleSettings: RuleSettings{
		Name:         "x",
		EventType:    "posted",
		TriggerType:  TriggerEntityEvent,
		ReactionType: ReactionNotify,
	}, Version: 0}
	if err := req.Validate(context.Background()); err == nil {
		t.Fatal("expected validation error for version < 1")
	}
}

// ── Subscriber Validation ───────────────────────────────────────────────────

func TestSubscriberInput_Validate_Channel(t *testing.T) {
	chID := id.New()
	s := &SubscriberInput{SubscriberType: SubChannel, ChannelID: &chID, DeliveryMethod: "push"}
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSubscriberInput_Validate_ChannelMissing(t *testing.T) {
	s := &SubscriberInput{SubscriberType: SubChannel, DeliveryMethod: "push"}
	if err := s.Validate(); err == nil {
		t.Fatal("expected validation error for missing channelId")
	}
}

func TestSubscriberInput_Validate_User(t *testing.T) {
	uID := id.New()
	s := &SubscriberInput{SubscriberType: SubUser, UserID: &uID, DeliveryMethod: "email"}
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSubscriberInput_Validate_UserMissing(t *testing.T) {
	s := &SubscriberInput{SubscriberType: SubUser, DeliveryMethod: "email"}
	if err := s.Validate(); err == nil {
		t.Fatal("expected validation error for missing userId")
	}
}

func TestSubscriberInput_Validate_Role(t *testing.T) {
	role := "Accountant"
	s := &SubscriberInput{SubscriberType: SubRole, RoleName: &role, DeliveryMethod: "ui_notification"}
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSubscriberInput_Validate_RoleMissing(t *testing.T) {
	s := &SubscriberInput{SubscriberType: SubRole, DeliveryMethod: "ui_notification"}
	if err := s.Validate(); err == nil {
		t.Fatal("expected validation error for missing roleName")
	}
}

func TestSubscriberInput_Validate_DocField(t *testing.T) {
	field := "responsibleUserId"
	s := &SubscriberInput{SubscriberType: SubDocField, DocFieldPath: &field, DeliveryMethod: "email"}
	if err := s.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSubscriberInput_Validate_DocFieldMissing(t *testing.T) {
	s := &SubscriberInput{SubscriberType: SubDocField, DeliveryMethod: "email"}
	if err := s.Validate(); err == nil {
		t.Fatal("expected validation error for missing docFieldPath")
	}
}

func TestSubscriberInput_Validate_InvalidType(t *testing.T) {
	s := &SubscriberInput{SubscriberType: "telegram_group", DeliveryMethod: "push"}
	if err := s.Validate(); err == nil {
		t.Fatal("expected validation error for invalid subscriber type")
	}
}

func TestAccountSettingsValidation(t *testing.T) {
	type validationCase struct {
		name                string
		kind                AccountType
		config, destination map[string]any
		want                string
	}
	tests := []validationCase{
		{"telegram string", AccountTelegram, nil, map[string]any{"chat_id": "-123"}, ""},
		{"telegram integer", AccountTelegram, nil, map[string]any{"chat_id": float64(-1001234567890)}, ""},
		{"telegram JSON number", AccountTelegram, nil, map[string]any{"chat_id": json.Number("-123")}, ""},
		{"telegram zero", AccountTelegram, nil, map[string]any{"chat_id": 0}, "destination.chat_id"},
		{"telegram fraction", AccountTelegram, nil, map[string]any{"chat_id": 1.5}, "destination.chat_id"},
		{"telegram missing", AccountTelegram, nil, nil, "destination.chat_id"},
		{"telegram empty", AccountTelegram, nil, map[string]any{"chat_id": " "}, "destination.chat_id"},
		{"email list", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com", "smtp_port": 465}, map[string]any{"to": []any{"a@x.com", "b@x.com"}}, ""},
		{"email comma", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com", "smtp_port": "465"}, map[string]any{"to": "a@x.com, b@x.com"}, ""},
		{"email missing host", AccountEmail, nil, nil, "config.smtp_host"},
		{"email invalid from", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "not-email"}, nil, "config.from"},
		{"email invalid port", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com", "smtp_port": 65536}, nil, "config.smtp_port"},
		{"email fractional port", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com", "smtp_port": 1.5}, nil, "config.smtp_port"},
		{"email zero port", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com", "smtp_port": "0"}, nil, "config.smtp_port"},
		{"email empty recipient", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com"}, map[string]any{"to": "a@x.com,"}, "destination.to"},
		{"email invalid recipient", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com"}, map[string]any{"to": []any{"a@x.com", 1}}, "destination.to"},
		{"email no recipients", AccountEmail, map[string]any{"smtp_host": "smtp.example", "from": "a@x.com"}, nil, "destination.to"},
		{"webhook", AccountWebhook, nil, map[string]any{"url": "https://host/path?foo=bar"}, ""},
		{"webhook HTTP", AccountWebhook, nil, map[string]any{"url": "http://host"}, "destination.url"},
		{"webhook relative", AccountWebhook, nil, map[string]any{"url": "/path"}, "destination.url"},
		{"slack channel", AccountSlack, nil, map[string]any{"channel_id": "C0123"}, ""},
		{"slack group", AccountSlack, nil, map[string]any{"channel_id": "G0123"}, ""},
		{"slack DM", AccountSlack, nil, map[string]any{"channel_id": "D0123"}, ""},
		{"slack name", AccountSlack, nil, map[string]any{"channel_id": "#general"}, "destination.channel_id"},
		{"slack lowercase", AccountSlack, nil, map[string]any{"channel_id": "Cab"}, "destination.channel_id"},
		{"rocket", AccountRocketChat, map[string]any{"base_url": "https://chat.internal:9443/chat/", "user_id": "user"}, map[string]any{"room_id": "room"}, ""},
		{"rocket missing URL", AccountRocketChat, map[string]any{"user_id": "user"}, nil, "config.base_url"},
		{"rocket query", AccountRocketChat, map[string]any{"base_url": "https://chat.example/chat?x=1", "user_id": "user"}, nil, "config.base_url"},
		{"rocket fragment", AccountRocketChat, map[string]any{"base_url": "https://chat.example/chat#x", "user_id": "user"}, nil, "config.base_url"},
		{"rocket HTTP", AccountRocketChat, map[string]any{"base_url": "http://chat.example", "user_id": "user"}, nil, "config.base_url"},
		{"rocket missing user", AccountRocketChat, map[string]any{"base_url": "https://chat.example"}, nil, "config.user_id"},
		{"rocket missing room", AccountRocketChat, map[string]any{"base_url": "https://chat.example", "user_id": "user"}, nil, "destination.room_id"},
	}
	for _, address := range []string{
		"https://[::1%25lo0]/",
		"https://[fe80::1%25eth0]/",
		"https://[::ffff:169.254.169.254%25eth0]/",
		"https://[::ffff:10.0.0.1%25eth0]/",
	} {
		tests = append(tests,
			validationCase{"rocket scoped URL " + address, AccountRocketChat, map[string]any{"base_url": address, "user_id": "user"}, nil, "config.base_url"},
			validationCase{"webhook scoped URL " + address, AccountWebhook, nil, map[string]any{"url": address}, "destination.url"},
		)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.kind.ValidateConfig(tt.config)
			if err == nil {
				err = tt.kind.ValidateDestination(tt.destination)
			}
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			var appErr *apperror.AppError
			require.ErrorAs(t, err, &appErr)
			require.Equal(t, tt.want, appErr.Details["field"])
		})
	}
}
