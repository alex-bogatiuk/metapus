package automation

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
)

type messageHistory struct {
	automations.HistoryRepository
	mu      sync.Mutex
	entries []automations.HistoryEntry
}

func (h *messageHistory) Create(_ context.Context, entry *automations.HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry.ID = id.New()
	h.entries = append(h.entries, *entry)
	return nil
}

func (h *messageHistory) GetByID(_ context.Context, key id.ID) (*automations.HistoryEntry, error) {
	for _, entry := range h.entries {
		if entry.ID == key {
			return &entry, nil
		}
	}
	panic("missing history")
}

type messageAccounts struct {
	automations.AccountRepository
	mu       sync.Mutex
	accounts map[id.ID]*automations.Account
	results  []id.ID
	reads    []id.ID
}

func (a *messageAccounts) GetByID(_ context.Context, key id.ID) (*automations.Account, error) {
	return a.accounts[key], nil
}
func (a *messageAccounts) ReadCredentials(_ context.Context, key id.ID) ([]byte, error) {
	a.reads = append(a.reads, key)
	return []byte("secret"), nil
}
func (a *messageAccounts) WriteCredentials(context.Context, id.ID, []byte) error {
	panic("unexpected write")
}
func (a *messageAccounts) UpdateLastResult(_ context.Context, key id.ID, _ bool, _ *string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.results = append(a.results, key)
	return nil
}

type messageChannels struct {
	automations.ChannelRepository
	channels map[id.ID]*automations.Channel
}

func (c messageChannels) GetByID(_ context.Context, key id.ID) (*automations.Channel, error) {
	return c.channels[key], nil
}

type messageRules struct {
	automations.RuleRepository
	calls []bool
}

func (r *messageRules) IncrementStats(_ context.Context, _ id.ID, failed bool) error {
	r.calls = append(r.calls, failed)
	return nil
}

type captureMessage struct {
	mu          sync.Mutex
	messages    []Message
	attachments [][]Attachment
}

func (a *captureMessage) Deliver(_ context.Context, _ map[string]any, _ map[string]any, _ []byte, message Message, files []Attachment) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.messages = append(a.messages, message)
	a.attachments = append(a.attachments, files)
	return nil
}

type reportFixture struct{ ref GeneratedReportRef }

func (r reportFixture) GenerateAndStore(context.Context, *automations.Rule, time.Time) (*GeneratedReportRef, error) {
	return &r.ref, nil
}
func (r reportFixture) LoadAttachment(_ context.Context, fileID id.ID) (Attachment, error) {
	if fileID != r.ref.FileID {
		return Attachment{}, apperror.NewNotFound("file", fileID)
	}
	return Attachment{FileName: "report.xlsx", Data: []byte("file")}, nil
}
func (reportFixture) RenderReportEmail(_ *GeneratedReportRef, custom string) (string, error) {
	return "<html>" + custom + "</html>", nil
}

type reportUserResolver struct{ user id.ID }

func (r reportUserResolver) UserExists(_ context.Context, userID id.ID) (bool, error) {
	return userID == r.user, nil
}

func (r reportUserResolver) ResolveUserIDsByRole(context.Context, string) ([]id.ID, error) {
	return []id.ID{r.user}, nil
}

func TestReportMessage(t *testing.T) {
	channelID, accountID, userID := id.New(), id.New(), id.New()
	history := &messageHistory{}
	accounts := &messageAccounts{accounts: map[id.ID]*automations.Account{accountID: {ID: accountID, AccountType: automations.AccountEmail, IsActive: true}}}
	channels := messageChannels{channels: map[id.ID]*automations.Channel{channelID: {ID: channelID, AccountID: accountID, IsActive: true}}}
	email, internal := &captureMessage{}, &captureMessage{}
	rules := &messageRules{}
	engine, err := NewEngine(rules, history, accounts, accounts, channels, map[string]Adapter{"email": email, "internal_notification": internal}, reportUserResolver{userID})
	require.NoError(t, err)
	ref := GeneratedReportRef{FileID: id.New(), DatasetName: "Sales", RowCount: 17, Period: ResolvedPeriod{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)}}
	fixture := reportFixture{ref}
	engine.SetReportGenerator(fixture, fixture)
	role := "manager"
	rule := automations.Rule{ID: id.New(), Name: "Report", ActionTemplate: "Custom {{ .rowCount }}", ReactionType: automations.ReactionGenerateReport, Subscribers: []automations.Subscriber{
		{SubscriberType: automations.SubChannel, ChannelID: &channelID},
		{SubscriberType: automations.SubUser, UserID: &userID},
		{SubscriberType: automations.SubRole, RoleName: &role},
	}}
	require.NoError(t, engine.HandleScheduledReportRule(t.Context(), rule, time.Now(), nil))
	require.Len(t, email.messages, 1)
	message := email.messages[0]
	require.Equal(t, "Sales", message.Subject)
	require.Equal(t, "<html>Custom 17</html>", message.HTML)
	for _, part := range []string{"Sales", "01.01.2026", "31.01.2026", "17", "Custom 17"} {
		require.Contains(t, message.Text, part)
	}
	require.NotContains(t, message.Text, "<html")
	require.Equal(t, [][]Attachment{{{FileName: "report.xlsx", Data: []byte("file")}}}, email.attachments)
	require.Len(t, internal.messages, 2)
	for _, msg := range internal.messages {
		require.Empty(t, msg.HTML)
		require.Empty(t, msg.Subject)
		var payload map[string]any
		require.NoError(t, json.Unmarshal([]byte(msg.Text), &payload))
		require.Equal(t, message.Text, payload["message"])
		require.Equal(t, []any{userID.String()}, payload["target_users"])
	}
	require.Len(t, history.entries, 3)
	for _, entry := range history.entries {
		require.Equal(t, message.Text, *entry.RenderedPayload)
		require.Equal(t, automations.HistorySuccess, entry.Status)
	}
	// Replaying a report channel's history sends the saved text with the file.
	for _, entry := range history.entries {
		if entry.ChannelID != nil {
			require.NoError(t, engine.DeliverReplay(t.Context(), entry.ID))
			require.Equal(t, Message{Text: message.Text}, email.messages[1])
			require.Equal(t, email.attachments[0], email.attachments[1])
			require.Equal(t, &ref.FileID, history.entries[3].FileID, "the replay can be replayed as well")

			// Without the file nothing is sent, and the event is not retried.
			expired := reportFixture{GeneratedReportRef{FileID: id.New()}}
			engine.SetReportGenerator(expired, expired)
			require.NoError(t, engine.DeliverReplay(t.Context(), entry.ID))
			require.Len(t, email.messages, 2)
			last := history.entries[len(history.entries)-1]
			require.Equal(t, automations.HistoryError, last.Status)
			require.Equal(t, "report file has expired", *last.ErrorText)
			require.Nil(t, last.RenderedPayload)
			break
		}
	}
}

type eventRules struct {
	messageRules
	rules []automations.Rule
}

func (r *eventRules) ListActiveByEvent(context.Context, string, string) ([]automations.Rule, error) {
	return r.rules, nil
}

// eventReports records the moment the report is asked for.
type eventReports struct {
	reportFixture
	err   error
	empty bool
	at    []time.Time
}

func (r *eventReports) GenerateAndStore(_ context.Context, _ *automations.Rule, at time.Time) (*GeneratedReportRef, error) {
	r.at = append(r.at, at)
	if r.err != nil || r.empty {
		return nil, r.err
	}
	return &r.ref, nil
}

func TestEventReport(t *testing.T) {
	temporary := errors.New("database is restarting")
	for _, tt := range []struct {
		name    string
		reports eventReports
		want    automations.HistoryStatus
		retried bool
	}{
		{name: "report with its file", want: automations.HistorySuccess},
		{name: "empty report is not sent", reports: eventReports{empty: true}, want: automations.HistorySkipped},
		{name: "temporary failure is retried", reports: eventReports{err: temporary}, want: automations.HistoryError, retried: true},
		{name: "refusal is final", reports: eventReports{err: apperror.NewForbidden("no right")}, want: automations.HistoryError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			channelID, accountID, documentID := id.New(), id.New(), id.New()
			accounts := &messageAccounts{accounts: map[id.ID]*automations.Account{accountID: {ID: accountID, AccountType: automations.AccountEmail, IsActive: true}}}
			channels := messageChannels{channels: map[id.ID]*automations.Channel{channelID: {ID: channelID, AccountID: accountID, IsActive: true}}}
			subscribers := []automations.Subscriber{{SubscriberType: automations.SubChannel, ChannelID: &channelID}}
			report := automations.Rule{ID: id.New(), ReactionType: automations.ReactionGenerateReport, ActionTemplate: "{{ .doc.number }}: {{ .rowCount }}", Subscribers: subscribers}
			notify := automations.Rule{ID: id.New(), ReactionType: automations.ReactionNotify, ActionTemplate: "notice", Subscribers: subscribers}
			history, adapter := &messageHistory{}, &captureMessage{}
			engine, err := NewEngine(&eventRules{rules: []automations.Rule{report, notify}}, history, accounts, accounts, channels, map[string]Adapter{"email": adapter}, nil)
			require.NoError(t, err)
			reports := tt.reports
			reports.ref = GeneratedReportRef{FileID: id.New(), DatasetName: "Sales", RowCount: 17}
			engine.SetReportGenerator(&reports, nil)

			occurredAt := time.Date(2026, 1, 31, 23, 59, 0, 0, time.UTC)
			err = engine.HandleEvent(t.Context(), "posted", occurredAt, map[string]any{
				"entityId": documentID.String(), "doc": map[string]any{"number": "INV-1"},
			})
			if tt.retried {
				require.ErrorIs(t, err, temporary)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, []time.Time{occurredAt}, reports.at, "the period follows the event, not its handling")

			sent := map[string][]Attachment{}
			for i, message := range adapter.messages {
				sent[message.Text] = adapter.attachments[i]
			}
			want := map[string][]Attachment{"notice": nil}
			if tt.want == automations.HistorySuccess {
				want["Отчёт: Sales\nПериод: 01.01.0001 — 01.01.0001\nСтрок: 17\nINV-1: 17"] = []Attachment{{FileName: "report.xlsx", Data: []byte("file")}}
			}
			require.Equal(t, want, sent, "a failed report does not stop the other rules")

			require.Len(t, history.entries, 2)
			for _, entry := range history.entries {
				if entry.RuleID != report.ID {
					require.Nil(t, entry.FileID)
					continue
				}
				require.Equal(t, tt.want, entry.Status)
				require.Equal(t, documentID, *entry.AggregateID)
				if tt.want == automations.HistorySuccess {
					require.Equal(t, reports.ref.FileID, *entry.FileID)
				}
			}
		})
	}
}

func TestInactiveChannelsAreSkipped(t *testing.T) {
	for _, tt := range []struct {
		name                         string
		channelActive, accountActive bool
		reason                       string
	}{
		{"disabled channel", false, true, "channel is inactive"},
		{"disabled account", true, false, "account is inactive"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chID, accID, secondCh, secondAcc := id.New(), id.New(), id.New(), id.New()
			accounts := &messageAccounts{accounts: map[id.ID]*automations.Account{
				accID:     {ID: accID, AccountType: automations.AccountSlack, IsActive: tt.accountActive},
				secondAcc: {ID: secondAcc, AccountType: automations.AccountSlack, IsActive: true},
			}}
			channels := messageChannels{channels: map[id.ID]*automations.Channel{
				chID:     {ID: chID, AccountID: accID, IsActive: tt.channelActive},
				secondCh: {ID: secondCh, AccountID: secondAcc, IsActive: true},
			}}
			history := &messageHistory{}
			rules := &messageRules{}
			adapter := &captureMessage{}
			engine, err := NewEngine(rules, history, accounts, accounts, channels, map[string]Adapter{"slack": adapter}, nil)
			require.NoError(t, err)
			rule := &automations.Rule{ID: id.New()}
			task := DeliveryTask{Rule: rule, Subscriber: automations.Subscriber{SubscriberType: automations.SubChannel, ChannelID: &chID}, Message: Message{Text: "skip"}}
			require.NoError(t, engine.Deliver(t.Context(), []DeliveryTask{task}))
			require.Empty(t, adapter.messages)
			require.Empty(t, accounts.results)
			require.Empty(t, accounts.reads)
			require.Empty(t, rules.calls)
			require.Len(t, history.entries, 1)
			skipped := history.entries[0]
			require.Equal(t, automations.HistorySkipped, skipped.Status)
			require.Equal(t, tt.reason, *skipped.ErrorText)
			require.NoError(t, engine.DeliverReplay(t.Context(), skipped.ID))
			require.Empty(t, adapter.messages)
			require.Empty(t, accounts.results)
			require.Empty(t, rules.calls)
			require.Equal(t, automations.HistorySkipped, history.entries[1].Status)
			require.Equal(t, tt.reason, *history.entries[1].ErrorText)
			second := DeliveryTask{Rule: rule, Subscriber: automations.Subscriber{SubscriberType: automations.SubChannel, ChannelID: &secondCh}, Message: Message{Text: "deliver"}}
			require.NoError(t, engine.Deliver(t.Context(), []DeliveryTask{task, second}))
			require.Equal(t, []Message{{Text: "deliver"}}, adapter.messages)
			require.Equal(t, []id.ID{secondAcc}, accounts.results)
			require.Equal(t, []id.ID{secondAcc}, accounts.reads)
			require.Equal(t, []bool{false}, rules.calls)
			require.Len(t, history.entries, 4)
			for _, entry := range history.entries[2:] {
				if *entry.ChannelID == chID {
					require.Equal(t, automations.HistorySkipped, entry.Status)
					require.Equal(t, tt.reason, *entry.ErrorText)
				} else {
					require.Equal(t, secondCh, *entry.ChannelID)
					require.Equal(t, automations.HistorySuccess, entry.Status)
				}
			}
		})
	}
}
