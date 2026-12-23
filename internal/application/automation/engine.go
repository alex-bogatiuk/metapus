package automation

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/google/cel-go/cel"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/core/workerjob"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// maxDeliveryConcurrency limits parallel adapter calls in Deliver .
// Prevents overwhelming external APIs while still improving throughput over sequential.
const _maxDeliveryConcurrency = 10

// DeliveryTask is the output of Evaluate and input of Deliver .
// One Rule may produce multiple DeliveryTasks (one per subscriber).
type DeliveryTask struct {
	Rule          *automations.Rule
	Subscriber    automations.Subscriber
	Message       Message
	EventType     string
	AggregateID   *id.ID
	AggregateName *string
	Attachments   []Attachment // Report files to attach
	ReportFileID  *id.ID       // Stored file behind Attachments, kept in the history for a replay
}

// Message carries the text delivered to all recipients and optional email content.
type Message struct {
	Subject string
	Text    string
	HTML    string
}

// Adapter defines the interface for message and report file delivery.
type Adapter interface {
	// Deliver sends the rendered payload through the channel.
	// destination: channel-specific config (e.g. chat_id, email address, webhook URL)
	// accountConfig: account-level config (e.g. parse_mode defaults)
	// credentials: decrypted account credentials (e.g. bot token, SMTP password)
	// message: rendered text and optional email content
	// attachments: optional file attachments (nil for plain notify)
	Deliver(ctx context.Context, destination map[string]any, accountConfig map[string]any, credentials []byte, message Message, attachments []Attachment) error
}

// UserResolver finds the users behind role and document field subscribers.
// Defined as interface to avoid importing auth domain.
type UserResolver interface {
	// ResolveUserIDsByRole returns all user IDs assigned to a role code.
	ResolveUserIDsByRole(ctx context.Context, roleCode string) ([]id.ID, error)
	// UserExists tells whether the ID belongs to a user not marked for deletion.
	UserExists(ctx context.Context, userID id.ID) (bool, error)
}

// Attachment is a transport-neutral file produced by application workflows
// and consumed by infrastructure delivery adapters.
type Attachment struct {
	FileName string
	MimeType string
	Data     []byte
}

// GeneratedReportRef is the application-level result of durable report generation.
type GeneratedReportRef struct {
	FileID      id.ID
	FileName    string
	RowCount    int
	Period      ResolvedPeriod
	DatasetName string
}

// ReportGenerator generates and durably stores a report for delivery.
// LoadAttachment returns a not-found error once the stored file has expired.
type ReportGenerator interface {
	GenerateAndStore(ctx context.Context, rule *automations.Rule, triggerTime time.Time) (*GeneratedReportRef, error)
	LoadAttachment(ctx context.Context, fileID id.ID) (Attachment, error)
}

// ReportEmailRenderer renders an email body for a generated report.
type ReportEmailRenderer interface {
	RenderReportEmail(ref *GeneratedReportRef, customBody string) (string, error)
}

// celCacheMaxSize is the maximum number of compiled CEL programs to cache.
const _celCacheMaxSize = 512

// celCacheEntry holds a cached CEL program with LRU metadata.
type celCacheEntry struct {
	expr string
	prg  cel.Program
}

// Engine is the core automation component with two-phase processing:
//
//	Evaluate: CEL condition check, template rendering, report generation.
//	Deliver: I/O-bound — adapter execution, history recording.
type Engine struct {
	ruleRepo     automations.RuleRepository
	historyRepo  automations.HistoryRepository
	credManager  automations.CredentialManager
	accountRepo  automations.AccountRepository
	channelRepo  automations.ChannelRepository
	adapters     map[string]Adapter
	userResolver UserResolver // For resolving user/role subscribers → target_users
	celEnv       *cel.Env

	// location is the tenant's time zone, in which templates write dates.
	location func(context.Context) *time.Location

	// Report generation (optional, nil if not configured)
	reportGen     ReportGenerator
	emailRenderer ReportEmailRenderer

	// Bounded LRU cache for compiled CEL programs.
	celMu     sync.Mutex
	celLookup map[string]*list.Element // expr → list element
	celOrder  *list.List               // front = most recently used

	// Bounded LRU cache for parsed Templates.
	tmplMu     sync.Mutex
	tmplLookup map[string]*list.Element // text → list element
	tmplOrder  *list.List
}

// tmplCacheMaxSize is the maximum number of parsed templates to cache.
const _tmplCacheMaxSize = 512

// tmplCacheEntry holds a cached parsed template with LRU metadata.
type tmplCacheEntry struct {
	text string
	tmpl *template.Template
}

// NewEngine creates a new automation engine.
func NewEngine(
	ruleRepo automations.RuleRepository,
	historyRepo automations.HistoryRepository,
	credManager automations.CredentialManager,
	accountRepo automations.AccountRepository,
	channelRepo automations.ChannelRepository,
	adapters map[string]Adapter,
	userResolver UserResolver,
) (*Engine, error) {
	// Initialize CEL environment with standard document variables.
	env, err := cel.NewEnv(
		cel.ParserExpressionSizeLimit(4096),
		cel.Variable("doc", cel.DynType),
		cel.Variable("action", cel.StringType),
		cel.Variable("entityType", cel.StringType),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}

	if adapters == nil {
		adapters = make(map[string]Adapter)
	}

	return &Engine{
		ruleRepo:     ruleRepo,
		historyRepo:  historyRepo,
		credManager:  credManager,
		accountRepo:  accountRepo,
		channelRepo:  channelRepo,
		adapters:     adapters,
		userResolver: userResolver,
		celEnv:       env,
		celLookup:    make(map[string]*list.Element, _celCacheMaxSize),
		celOrder:     list.New(),
		tmplLookup:   make(map[string]*list.Element, _tmplCacheMaxSize),
		tmplOrder:    list.New(),
	}, nil
}

// SetLocation sets how the engine finds the tenant's time zone, in which
// templates write dates and times. Without it they are in UTC.
func (e *Engine) SetLocation(location func(context.Context) *time.Location) { e.location = location }

// Location is the tenant's time zone (SetLocation).
func (e *Engine) Location(ctx context.Context) *time.Location {
	if e.location != nil {
		if loc := e.location(ctx); loc != nil {
			return loc
		}
	}
	return time.UTC
}

// SetReportGenerator injects the report generation subsystem into the engine.
// Called during server bootstrap when the Compiler and FileRepo are available.
// Separate from NewEngine to avoid circular dependencies and keep the constructor stable.
func (e *Engine) SetReportGenerator(gen ReportGenerator, renderer ReportEmailRenderer) {
	e.reportGen = gen
	e.emailRenderer = renderer
}

// HandleEvent is the main entry point. Called by OutboxRelay for each event.
// Orchestrates Evaluate → Deliver → Stats update. occurredAt is when the event
// was written: the period of a report is counted from it, also on a retry.
func (e *Engine) HandleEvent(ctx context.Context, eventType string, occurredAt time.Time, payload map[string]any) error {
	tasks, err := e.Evaluate(ctx, eventType, occurredAt, payload)
	return e.deliverEvaluated(ctx, tasks, err)
}

// deliverEvaluated delivers what the rules produced even if one of them failed,
// and returns that failure so that the message is retried.
func (e *Engine) deliverEvaluated(ctx context.Context, tasks []DeliveryTask, evalErr error) error {
	if evalErr != nil {
		evalErr = fmt.Errorf("evaluate: %w", evalErr)
	}
	if len(tasks) == 0 {
		return evalErr
	}
	return errors.Join(evalErr, e.Deliver(ctx, tasks))
}

// DeliverReplay replays a failed message using its history entry ID. A report
// is sent with its stored file. Once the file has expired nothing is sent: the
// text alone would pass for the report.
func (e *Engine) DeliverReplay(ctx context.Context, historyID id.ID) error {
	entry, err := e.historyRepo.GetByID(ctx, historyID)
	if err != nil {
		return fmt.Errorf("failed to fetch history entry: %w", err)
	}

	if err := entry.CheckReplay(); err != nil {
		return fmt.Errorf("replay history entry: %w", err)
	}

	rule := &automations.Rule{
		ID:   entry.RuleID,
		Name: entry.RuleName,
	}

	subscriber := automations.Subscriber{SubscriberType: automations.SubChannel, ChannelID: entry.ChannelID}

	task := DeliveryTask{
		Rule:          rule,
		Subscriber:    subscriber,
		Message:       Message{Text: *entry.RenderedPayload},
		EventType:     entry.EventType,
		AggregateID:   entry.AggregateID,
		AggregateName: entry.AggregateName,
		ReportFileID:  entry.FileID,
	}

	if entry.FileID != nil {
		if e.reportGen == nil {
			return errors.New("report generator not configured")
		}
		attachment, err := e.reportGen.LoadAttachment(ctx, *entry.FileID)
		if apperror.IsNotFound(err) {
			errMsg := "report file has expired"
			e.recordHistory(ctx, rule, &subscriber, entry.EventType, entry.AggregateID, automations.HistoryError, "", &errMsg)
			return nil
		}
		if err != nil {
			return fmt.Errorf("load report file: %w", err)
		}
		task.Attachments = []Attachment{attachment}
	}

	return e.Deliver(ctx, []DeliveryTask{task})
}

// HandleScheduledRule is called directly by the Scheduler for cron-triggered rules.
// It bypasses the event-type matching (since the cron expression IS the event_type,
// not a matchable string) and directly renders the template + delivers.
func (e *Engine) HandleScheduledRule(ctx context.Context, rule automations.Rule, payload map[string]any) error {
	if err := rule.ReactionType.Validate(); err != nil {
		return err
	}
	eventType := fmt.Sprintf("scheduled.%s", rule.ID)

	renderedPayload, renderErr := e.RenderTemplate(ctx, rule.ActionTemplate, payload)
	if renderErr != nil {
		errMsg := renderErr.Error()
		e.recordHistory(ctx, &rule, nil, eventType, nil, automations.HistoryError, "", &errMsg)
		return fmt.Errorf("render template: %w", renderErr)
	}

	tasks := make([]DeliveryTask, 0, len(rule.Subscribers))
	for _, sub := range rule.Subscribers {
		tasks = append(tasks, DeliveryTask{
			Rule:       &rule,
			Subscriber: sub,
			Message:    Message{Text: renderedPayload},
			EventType:  eventType,
		})
	}

	if len(tasks) == 0 {
		logger.Warn(ctx, "scheduled rule: no subscribers", "ruleId", rule.ID)
		return nil
	}

	return e.Deliver(ctx, tasks)
}

// HandleScheduledReportRule generates a report and delivers it to all subscribers
// as an attachment (email MIME / Telegram document).
// Called by the Scheduler when a cron-triggered rule has reaction_type = 'generate_report'.
func (e *Engine) HandleScheduledReportRule(ctx context.Context, rule automations.Rule, triggerTime time.Time, payload map[string]any) error {
	tasks, err := e.reportTasks(ctx, &rule, rule.Subscribers, fmt.Sprintf("scheduled.report.%s", rule.ID), nil, triggerTime, payload)
	if err != nil || len(tasks) == 0 {
		return err
	}
	return e.Deliver(ctx, tasks)
}

// _reportTimeout bounds one report of a rule, so that a slow one does not hold
// the messages claimed together with its event.
const _reportTimeout = 2 * time.Minute

// reportTasks generates the rule's report for triggerTime and returns one
// delivery per subscriber with the file attached. A failure or an empty report
// the rule does not send is recorded in the history. The message template sees
// payload together with the report's own variables.
func (e *Engine) reportTasks(ctx context.Context, rule *automations.Rule, subscribers []automations.Subscriber, eventType string, aggregateID *id.ID, triggerTime time.Time, payload map[string]any) ([]DeliveryTask, error) {
	ref, attachment, err := e.generateReport(ctx, rule, triggerTime)
	if err != nil {
		errMsg := err.Error()
		e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistoryError, "", &errMsg)
		return nil, err
	}
	if ref == nil {
		logger.Info(ctx, "report rule: empty report, skipping delivery", "ruleId", rule.ID)
		e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistorySkipped, "", nil)
		return nil, nil
	}

	message := e.reportMessage(ctx, rule, ref, payload)
	tasks := make([]DeliveryTask, 0, len(subscribers))
	for _, sub := range subscribers {
		tasks = append(tasks, DeliveryTask{
			Rule:         rule,
			Subscriber:   sub,
			Message:      message,
			EventType:    eventType,
			AggregateID:  aggregateID,
			Attachments:  []Attachment{attachment},
			ReportFileID: &ref.FileID,
		})
	}
	if len(tasks) == 0 {
		logger.Warn(ctx, "report rule: no subscribers", "ruleId", rule.ID)
	}
	return tasks, nil
}

// generateReport stores the rule's report and reads its file. An empty report
// the rule does not send has no ref.
func (e *Engine) generateReport(ctx context.Context, rule *automations.Rule, triggerTime time.Time) (*GeneratedReportRef, Attachment, error) {
	if e.reportGen == nil {
		return nil, Attachment{}, errors.New("report generator not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, _reportTimeout)
	defer cancel()
	ref, err := e.reportGen.GenerateAndStore(ctx, rule, triggerTime)
	if err != nil {
		return nil, Attachment{}, fmt.Errorf("generate report: %w", err)
	}
	if ref == nil {
		return nil, Attachment{}, nil
	}
	attachment, err := e.reportGen.LoadAttachment(ctx, ref.FileID)
	if err != nil {
		return nil, Attachment{}, fmt.Errorf("load report file: %w", err)
	}
	return ref, attachment, nil
}

// reportMessage describes the report and adds the text of the rule's template.
func (e *Engine) reportMessage(ctx context.Context, rule *automations.Rule, ref *GeneratedReportRef, payload map[string]any) Message {
	from, to := ref.Period.From.Format("02.01.2006"), ref.Period.To.Format("02.01.2006")
	customBody := ""
	if rule.ActionTemplate != "" {
		vars := make(map[string]any, len(payload)+4)
		maps.Copy(vars, payload)
		vars["report"], vars["periodFrom"], vars["periodTo"], vars["rowCount"] = ref, from, to, ref.RowCount
		rendered, err := e.RenderTemplate(ctx, rule.ActionTemplate, vars)
		if err != nil {
			logger.Warn(ctx, "report rule: template render failed, sending the report without its text", "ruleId", rule.ID, "error", err)
		} else {
			customBody = rendered
		}
	}

	message := Message{
		Subject: ref.DatasetName,
		Text:    fmt.Sprintf("Отчёт: %s\nПериод: %s — %s\nСтрок: %d", ref.DatasetName, from, to, ref.RowCount),
	}
	if customBody != "" {
		message.Text += "\n" + customBody
	}
	if e.emailRenderer != nil {
		html, err := e.emailRenderer.RenderReportEmail(ref, customBody)
		if err != nil {
			logger.Warn(ctx, "email template render failed, using plain text", "error", err)
		} else {
			message.HTML = html
		}
	}
	return message
}

// Evaluate fetches rules, checks cooldowns, evaluates CEL, renders templates and
// generates reports. Returns the DeliveryTasks ready for delivery, also together
// with an error when a report could not be generated and the event must be retried.
func (e *Engine) Evaluate(ctx context.Context, eventType string, occurredAt time.Time, payload map[string]any) ([]DeliveryTask, error) {
	entityType, _ := payload["entityType"].(string)
	rules, err := e.ruleRepo.ListActiveByEvent(ctx, eventType, entityType)
	if err != nil {
		return nil, fmt.Errorf("fetch rules: %w", err)
	}

	return e.evaluateRules(ctx, eventType, occurredAt, payload, rules)
}

// HandleWebhook evaluates only the addressed rule, using its current state.
func (e *Engine) HandleWebhook(ctx context.Context, ruleID id.ID, payload map[string]any) error {
	rule, err := e.ruleRepo.GetByID(ctx, ruleID)
	if apperror.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !rule.IsActive || rule.DeletionMark || rule.TriggerType != automations.TriggerWebhook {
		return nil
	}
	tasks, err := e.evaluateRules(ctx, string(automations.TriggerWebhook), time.Now(), payload, []automations.Rule{*rule})
	return e.deliverEvaluated(ctx, tasks, err)
}

func (e *Engine) evaluateRules(ctx context.Context, eventType string, occurredAt time.Time, payload map[string]any, rules []automations.Rule) ([]DeliveryTask, error) {
	entityType, _ := payload["entityType"].(string)

	for _, rule := range rules {
		if err := rule.ReactionType.Validate(); err != nil {
			return nil, err
		}
	}
	if len(rules) == 0 {
		return nil, nil
	}

	// Prepare CEL variables
	doc := payload["doc"]
	action, _ := payload["action"].(string)

	vars := map[string]any{
		"doc":        doc,
		"action":     action,
		"entityType": entityType,
	}

	var aggregateID *id.ID
	if eIDStr, ok := payload["entityId"].(string); ok {
		parsed, parseErr := id.Parse(eIDStr)
		if parseErr == nil {
			aggregateID = &parsed
		}
	}

	var (
		tasks     []DeliveryTask
		retryErrs []error // failures worth handling the event once more
	)

	for i := range rules {
		rule := &rules[i]

		// Cooldown check: skip if executed too recently
		if rule.CooldownSecs > 0 && rule.LastExecutedAt != nil {
			cooldownEnd := rule.LastExecutedAt.Add(time.Duration(rule.CooldownSecs) * time.Second)
			if time.Now().Before(cooldownEnd) {
				logger.Debug(ctx, "rule skipped due to cooldown", "ruleId", rule.ID, "cooldownEnds", cooldownEnd)
				e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistorySkipped, "", nil)
				continue
			}
		}

		// CEL condition evaluation
		if rule.ConditionCEL != nil && strings.TrimSpace(*rule.ConditionCEL) != "" {
			matched, evalErr := e.EvaluateCEL(*rule.ConditionCEL, vars)
			if evalErr != nil {
				logger.Error(ctx, "CEL evaluation failed", "ruleId", rule.ID, "error", evalErr)
				errMsg := evalErr.Error()
				e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistoryError, "", &errMsg)
				continue
			}
			if !matched {
				e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistoryConditionFalse, "", nil)
				continue
			}
		}

		subscribers, subscribersErr := e.eventSubscribers(ctx, rule, eventType, aggregateID, doc)
		if subscribersErr != nil {
			logger.Error(ctx, "subscriber lookup failed", "ruleId", rule.ID, "error", subscribersErr)
			errMsg := subscribersErr.Error()
			e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistoryError, "", &errMsg)
			retryErrs = append(retryErrs, subscribersErr)
			continue
		}
		if len(subscribers) == 0 && len(rule.Subscribers) > 0 {
			continue // the history says why nobody receives it
		}

		if rule.ReactionType == automations.ReactionGenerateReport {
			reportTasks, reportErr := e.reportTasks(ctx, rule, subscribers, eventType, aggregateID, occurredAt, payload)
			if reportErr != nil {
				logger.Error(ctx, "report generation failed", "ruleId", rule.ID, "error", reportErr)
				// A refusal (no right, deleted variant, too many rows) stays the same
				// on a retry, which would only repeat the other rules' messages.
				if apperror.GetHTTPStatus(reportErr) >= http.StatusInternalServerError {
					retryErrs = append(retryErrs, reportErr)
				}
			}
			tasks = append(tasks, reportTasks...)
			continue
		}

		// Template rendering
		renderedPayload, renderErr := e.RenderTemplate(ctx, rule.ActionTemplate, payload)
		if renderErr != nil {
			logger.Error(ctx, "template render failed", "ruleId", rule.ID, "error", renderErr)
			errMsg := renderErr.Error()
			e.recordHistory(ctx, rule, nil, eventType, aggregateID, automations.HistoryError, "", &errMsg)
			continue
		}

		// Generate one DeliveryTask per subscriber
		for _, sub := range subscribers {
			tasks = append(tasks, DeliveryTask{
				Rule:        rule,
				Subscriber:  sub,
				Message:     Message{Text: renderedPayload},
				EventType:   eventType,
				AggregateID: aggregateID,
			})
		}
	}

	return tasks, errors.Join(retryErrs...)
}

// eventSubscribers returns the rule's subscribers for one event. A document
// field subscriber becomes the user its field holds. If the field holds none,
// the history says so and the others still receive the message; an error is
// returned only when the lookup itself failed.
func (e *Engine) eventSubscribers(ctx context.Context, rule *automations.Rule, eventType string, aggregateID *id.ID, doc any) ([]automations.Subscriber, error) {
	subscribers := make([]automations.Subscriber, 0, len(rule.Subscribers))
	for _, sub := range rule.Subscribers {
		if sub.SubscriberType == automations.SubDocField {
			userID, status, reason, err := e.documentUser(ctx, rule, sub, doc)
			if err != nil {
				return nil, err
			}
			if reason != "" {
				e.recordHistory(ctx, rule, &sub, eventType, aggregateID, status, "", &reason)
				continue
			}
			sub = automations.Subscriber{ID: sub.ID, RuleID: sub.RuleID, SubscriberType: automations.SubUser, UserID: &userID, DeliveryMethod: sub.DeliveryMethod, Idx: sub.Idx}
		}
		subscribers = append(subscribers, sub)
	}
	return subscribers, nil
}

// documentUser reads the user from the subscriber's document field. An empty
// field skips the subscriber, a value that is not a user is an error of the
// rule; both come back as a history status with its reason.
func (e *Engine) documentUser(ctx context.Context, rule *automations.Rule, sub automations.Subscriber, doc any) (userID id.ID, status automations.HistoryStatus, reason string, err error) {
	// The body of a webhook is foreign: it must not choose who is notified.
	if rule.TriggerType == automations.TriggerWebhook {
		return id.Nil(), automations.HistoryError, "incoming webhook cannot use document field subscribers", nil
	}
	var path string
	if sub.DocFieldPath != nil {
		path = strings.TrimPrefix(strings.TrimSpace(*sub.DocFieldPath), "doc.")
	}
	value := doc
	for key := range strings.SplitSeq(path, ".") {
		fields, _ := value.(map[string]any)
		value = fields[key]
	}
	if value == nil || value == "" {
		return id.Nil(), automations.HistorySkipped, fmt.Sprintf("document field %q is empty", path), nil
	}
	text, _ := value.(string)
	userID, parseErr := id.Parse(text)
	if parseErr != nil {
		return id.Nil(), automations.HistoryError, fmt.Sprintf("document field %q does not hold a user", path), nil
	}
	if id.IsNil(userID) {
		return id.Nil(), automations.HistorySkipped, fmt.Sprintf("document field %q is empty", path), nil
	}
	if e.userResolver == nil {
		return id.Nil(), "", "", errors.New("user resolver not configured")
	}
	exists, err := e.userResolver.UserExists(ctx, userID)
	if err != nil {
		return id.Nil(), "", "", fmt.Errorf("find the user of document field %q: %w", path, err)
	}
	if !exists {
		return id.Nil(), automations.HistoryError, fmt.Sprintf("document field %q does not hold a user", path), nil
	}
	return userID, "", "", nil
}

// deliveryCache holds preloaded data for a batch of DeliveryTasks.
// Reduces queries by deduplicating IDs. TODO: Implement ListByIDs in repos to eliminate N+1 completely.
type deliveryCache struct {
	channels    map[id.ID]*automations.Channel
	accounts    map[id.ID]*automations.Account
	credentials map[id.ID][]byte
}

// preloadDeliveryData loads all unique channels, accounts, and credentials
// needed by the task batch. Runs BEFORE the parallel Deliver loop.
func (e *Engine) preloadDeliveryData(ctx context.Context, tasks []DeliveryTask) *deliveryCache {
	cache := &deliveryCache{
		channels:    make(map[id.ID]*automations.Channel),
		accounts:    make(map[id.ID]*automations.Account),
		credentials: make(map[id.ID][]byte),
	}

	// Collect unique channel IDs
	channelIDs := make(map[id.ID]struct{})
	for _, t := range tasks {
		if t.Subscriber.SubscriberType == automations.SubChannel && t.Subscriber.ChannelID != nil {
			channelIDs[*t.Subscriber.ChannelID] = struct{}{}
		}
	}
	if len(channelIDs) == 0 {
		return cache
	}

	// Load channels → collect account IDs
	accountIDs := make(map[id.ID]struct{})
	for chID := range channelIDs {
		ch, err := e.channelRepo.GetByID(ctx, chID)
		if err != nil {
			logger.Error(ctx, "preload: channel load failed", "channelId", chID, "error", err)
			continue
		}
		cache.channels[chID] = ch
		if ch.IsActive {
			accountIDs[ch.AccountID] = struct{}{}
		}
	}

	// Load accounts + decrypt credentials (one per unique account)
	for accID := range accountIDs {
		acc, err := e.accountRepo.GetByID(ctx, accID)
		if err != nil {
			logger.Error(ctx, "preload: account load failed", "accountId", accID, "error", err)
			continue
		}
		cache.accounts[accID] = acc
		if !acc.IsActive {
			continue
		}

		creds, err := e.credManager.ReadCredentials(ctx, accID)
		if err != nil {
			logger.Error(ctx, "preload: credentials load failed", "accountId", accID, "error", err)
			continue
		}
		cache.credentials[accID] = creds
	}

	return cache
}

// deliverTask sends one message and records the attempt in the history. A
// panic of the adapter is recorded like any other delivery error.
func (e *Engine) deliverTask(ctx context.Context, t DeliveryTask, cache *deliveryCache) (skipped bool, err error) {
	start := time.Now()
	record := func(status automations.HistoryStatus, errText *string) {
		durationMs := int(time.Since(start).Milliseconds())
		e.recordHistoryWithDuration(ctx, t.Rule, &t.Subscriber, t.EventType, t.AggregateID, t.ReportFileID, status, t.Message.Text, errText, &durationMs)
	}
	if t.Subscriber.SubscriberType == automations.SubChannel {
		if reason := inactiveChannelReason(t, cache); reason != "" {
			record(automations.HistorySkipped, &reason)
			return true, nil
		}
	}
	err = workerjob.Protect(ctx, func(ctx context.Context) error {
		switch t.Subscriber.SubscriberType {
		case automations.SubChannel:
			return e.deliverToChannelCached(ctx, t, cache)
		case automations.SubUser, automations.SubRole, automations.SubDocField:
			return e.deliverInternal(ctx, t)
		default:
			err := fmt.Errorf("unknown subscriber type: %s", t.Subscriber.SubscriberType)
			logger.Error(ctx, err.Error(), "ruleId", t.Rule.ID)
			return err
		}
	})
	if err != nil {
		text := err.Error()
		record(automations.HistoryError, &text)
		return false, err
	}
	record(automations.HistorySuccess, nil)
	return false, nil
}

// Deliver is I/O-bound: execute adapters in parallel, record history, update stats.
// Uses bounded concurrency (maxDeliveryConcurrency) to prevent overwhelming external APIs.
func (e *Engine) Deliver(ctx context.Context, tasks []DeliveryTask) error {
	// Preload channel/account/credentials to avoid N+1 in the delivery loop
	cache := e.preloadDeliveryData(ctx, tasks)

	var (
		mu             sync.Mutex
		deliveryErrors []error
		ruleErrors     = make(map[id.ID]bool) // ruleID → hadError
		wg             sync.WaitGroup
		sem            = make(chan struct{}, _maxDeliveryConcurrency)
	)

	for _, task := range tasks {
		wg.Add(1)
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Done()
			wg.Wait()
			return ctx.Err()
		}
		go func(t DeliveryTask) {
			defer wg.Done()
			defer func() { <-sem }() // Release slot

			skipped := false
			err := workerjob.Protect(ctx, func(ctx context.Context) error {
				var err error
				skipped, err = e.deliverTask(ctx, t, cache)
				return err
			})
			if skipped {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			ruleErrors[t.Rule.ID] = ruleErrors[t.Rule.ID] || err != nil
			if err != nil {
				deliveryErrors = append(deliveryErrors, err)
			}
		}(task)
	}

	wg.Wait()

	// Update rule stats (sequential — small number of unique rules)
	for ruleID, hadError := range ruleErrors {
		if err := e.ruleRepo.IncrementStats(ctx, ruleID, hadError); err != nil {
			logger.Error(ctx, "failed to update rule stats", "ruleId", ruleID, "error", err)
		}
	}
	return errors.Join(deliveryErrors...)
}

// inactiveChannelReason identifies a disabled endpoint before any delivery or stats update.
func inactiveChannelReason(task DeliveryTask, cache *deliveryCache) string {
	if task.Subscriber.ChannelID == nil {
		return ""
	}
	channel := cache.channels[*task.Subscriber.ChannelID]
	if channel == nil {
		return ""
	}
	if !channel.IsActive {
		return "channel is inactive"
	}
	if account := cache.accounts[channel.AccountID]; account != nil && !account.IsActive {
		return "account is inactive"
	}
	return ""
}

// deliverToChannelCached uses preloaded data from deliveryCache instead of N+1 queries.
func (e *Engine) deliverToChannelCached(ctx context.Context, task DeliveryTask, cache *deliveryCache) error {
	if task.Subscriber.ChannelID == nil {
		return fmt.Errorf("channel subscriber has no channelId")
	}

	chID := *task.Subscriber.ChannelID
	channel, ok := cache.channels[chID]
	if !ok {
		return fmt.Errorf("channel %s not found in preload cache", chID)
	}

	account, ok := cache.accounts[channel.AccountID]
	if !ok {
		return fmt.Errorf("account %s not found in preload cache", channel.AccountID)
	}

	creds := cache.credentials[channel.AccountID]

	adapter, ok := e.adapters[string(account.AccountType)]
	if !ok {
		return fmt.Errorf("no adapter registered for account type %q", account.AccountType)
	}

	adapterErr := adapter.Deliver(ctx, channel.Destination, account.Config, creds, task.Message, task.Attachments)

	// Update account last result
	if adapterErr != nil {
		errMsg := adapterErr.Error()
		_ = e.accountRepo.UpdateLastResult(ctx, account.ID, false, &errMsg)
	} else {
		_ = e.accountRepo.UpdateLastResult(ctx, account.ID, true, nil)
	}

	return adapterErr
}

// deliverInternal handles user/role subscribers via internal notification adapter.
// It resolves target_users from subscriber metadata and wraps the rendered template
// into the JSON payload expected by InternalNotificationAdapter.
func (e *Engine) deliverInternal(ctx context.Context, task DeliveryTask) error {
	adapter, ok := e.adapters["internal_notification"]
	if !ok {
		return fmt.Errorf("internal_notification adapter not registered")
	}

	// Resolve target user IDs based on subscriber type
	var targetUsers []string

	switch task.Subscriber.SubscriberType {
	case automations.SubUser:
		if task.Subscriber.UserID != nil {
			targetUsers = []string{task.Subscriber.UserID.String()}
		}
	case automations.SubRole:
		if task.Subscriber.RoleName != nil && e.userResolver != nil {
			userIDs, err := e.userResolver.ResolveUserIDsByRole(ctx, *task.Subscriber.RoleName)
			if err != nil {
				return fmt.Errorf("resolve role %q users: %w", *task.Subscriber.RoleName, err)
			}
			targetUsers = make([]string, 0, len(userIDs))
			for _, uid := range userIDs {
				targetUsers = append(targetUsers, uid.String())
			}
		}
	case automations.SubDocField:
		// eventSubscribers has replaced it with the document's user; a schedule
		// has no document.
		return errors.New("document field subscribers need a document event")
	}

	if len(targetUsers) == 0 {
		logger.Warn(ctx, "deliverInternal: no target users resolved",
			"ruleId", task.Rule.ID,
			"subscriberType", task.Subscriber.SubscriberType)
		return nil
	}

	// Try to parse rendered payload as JSON (user may have provided structured payload)
	var existingPayload map[string]any
	if task.Rule.TriggerType != automations.TriggerWebhook && json.Unmarshal([]byte(task.Message.Text), &existingPayload) == nil && existingPayload != nil {
		// Structured JSON — inject target_users if missing
		if _, hasTargets := existingPayload["target_users"]; !hasTargets {
			existingPayload["target_users"] = targetUsers
		}
		// Inject severity from rule config if not already set
		if _, hasSeverity := existingPayload["severity"]; !hasSeverity && task.Rule.NotifSeverity != "" {
			existingPayload["severity"] = task.Rule.NotifSeverity
		}
		enriched, marshalErr := json.Marshal(existingPayload)
		if marshalErr == nil {
			return adapter.Deliver(ctx, nil, nil, nil, Message{Text: string(enriched)}, nil)
		}
	}

	// Plain text template — wrap into ActionPayload JSON
	notifPayload := map[string]any{
		"target_users": targetUsers,
		"title":        task.Rule.Name,
		"message":      task.Message.Text,
	}
	if task.Rule.NotifSeverity != "" {
		notifPayload["severity"] = task.Rule.NotifSeverity
	}

	payloadBytes, err := json.Marshal(notifPayload)
	if err != nil {
		return fmt.Errorf("marshal notification payload: %w", err)
	}

	return adapter.Deliver(ctx, nil, nil, nil, Message{Text: string(payloadBytes)}, nil)
}

// recordHistory is a convenience wrapper for writing history without duration.
func (e *Engine) recordHistory(
	ctx context.Context, rule *automations.Rule, sub *automations.Subscriber,
	eventType string, aggregateID *id.ID,
	status automations.HistoryStatus, payload string, errText *string,
) {
	e.recordHistoryWithDuration(ctx, rule, sub, eventType, aggregateID, nil, status, payload, errText, nil)
}

// recordHistoryWithDuration writes a history entry. reportFileID is the report
// sent with the message, if any.
func (e *Engine) recordHistoryWithDuration(
	ctx context.Context, rule *automations.Rule, sub *automations.Subscriber,
	eventType string, aggregateID, reportFileID *id.ID,
	status automations.HistoryStatus, payload string, errText *string, durationMs *int,
) {
	if e.historyRepo == nil {
		return
	}

	entry := &automations.HistoryEntry{
		RuleID:     rule.ID,
		RuleName:   rule.Name,
		EventType:  eventType,
		Status:     status,
		DurationMs: durationMs,
		ErrorText:  errText,
		FileID:     reportFileID,
	}

	if aggregateID != nil {
		entry.AggregateID = aggregateID
	}
	if payload != "" {
		entry.RenderedPayload = &payload
	}
	if sub != nil && sub.ChannelID != nil {
		entry.ChannelID = sub.ChannelID
		entry.ChannelName = sub.ChannelName
	}

	if err := e.historyRepo.Create(ctx, entry); err != nil {
		logger.Error(ctx, "failed to write automation history", "ruleId", rule.ID, "error", err)
	}
}

// --- CEL & Template utilities (unchanged) ---

// EvaluateCEL evaluates a CEL expression against variables.
func (e *Engine) EvaluateCEL(expr string, vars map[string]any) (bool, error) {
	return e.EvaluateCELContext(context.Background(), expr, vars)
}

// EvaluateCELContext evaluates a CEL expression with context cancellation and cost bounds.
func (e *Engine) EvaluateCELContext(ctx context.Context, expr string, vars map[string]any) (bool, error) {
	prg, err := e.getOrCompileCEL(expr)
	if err != nil {
		return false, err
	}

	out, _, err := prg.ContextEval(ctx, vars)
	if err != nil {
		return false, fmt.Errorf("eval error: %w", err)
	}

	if out.Type() != cel.BoolType {
		return false, fmt.Errorf("expression must return bool, got %v", out.Type().TypeName())
	}

	val, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("eval returned non-bool value")
	}

	return val, nil
}

// getOrCompileCEL returns a cached or newly compiled CEL program.
// Uses a bounded LRU cache to prevent unbounded memory growth.
func (e *Engine) getOrCompileCEL(expr string) (cel.Program, error) {
	e.celMu.Lock()
	if elem, ok := e.celLookup[expr]; ok {
		e.celOrder.MoveToFront(elem)
		e.celMu.Unlock()
		return elem.Value.(*celCacheEntry).prg, nil
	}
	e.celMu.Unlock()

	// Compile outside the lock (expensive operation)
	ast, issues := e.celEnv.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("compile error: %w", issues.Err())
	}

	prg, err := e.celEnv.Program(
		ast,
		cel.CostLimit(100000),
		cel.InterruptCheckFrequency(100),
	)
	if err != nil {
		return nil, fmt.Errorf("program error: %w", err)
	}

	e.celMu.Lock()
	defer e.celMu.Unlock()

	// Double-check after reacquiring lock
	if elem, ok := e.celLookup[expr]; ok {
		e.celOrder.MoveToFront(elem)
		return elem.Value.(*celCacheEntry).prg, nil
	}

	// Evict LRU if at capacity
	if e.celOrder.Len() >= _celCacheMaxSize {
		oldest := e.celOrder.Back()
		if oldest != nil {
			entry := oldest.Value.(*celCacheEntry)
			delete(e.celLookup, entry.expr)
			e.celOrder.Remove(oldest)
		}
	}

	elem := e.celOrder.PushFront(&celCacheEntry{expr: expr, prg: prg})
	e.celLookup[expr] = elem

	return prg, nil
}

// maxTemplateOutputSize is the maximum rendered output size (64KB).
const _maxTemplateOutputSize = 64 * 1024

// safeFuncMap contains whitelisted template functions.
// Deliberately excludes `call` and other potentially dangerous builtins.
var safeFuncMap = template.FuncMap{
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	},
	"jsonIndent": func(v any) (string, error) {
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	},
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
	"trim":  strings.TrimSpace,
	"default": func(defaultVal, val any) any {
		if val == nil || val == "" {
			return defaultVal
		}
		return val
	},
	// truncate cuts string to maxLen and appends ellipsis
	"truncate": func(maxLen int, s string) string {
		if len(s) <= maxLen {
			return s
		}
		return s[:maxLen] + "…"
	},
	// money converts MinorUnits to human-readable string with proper decimal places and thousand separators.
	// Usage: {{money .doc.totalAmount 2}}
	"money": formatMoney,
	// date and datetime are replaced by calendarFuncs when a template runs.
	"date":     func(v any) string { return fmt.Sprint(v) },
	"datetime": func(v any) string { return fmt.Sprint(v) },
	// number formats a numeric value with thousand separators (no decimals).
	"number": func(value any) (string, error) {
		number, err := exactInteger(value)
		if err != nil {
			return "", err
		}
		return formatIntegerWithSeparators(strconv.FormatInt(number, 10)), nil
	},
}

// calendarFuncs write moments in loc, the tenant's time zone: date as
// DD.MM.YYYY, datetime as DD.MM.YYYY HH:MM. A calendar day stays that day.
func calendarFuncs(loc *time.Location) template.FuncMap {
	format := func(layout string) func(any) string {
		return func(v any) string {
			t, ok := parseTime(v, loc)
			if !ok {
				return fmt.Sprint(v)
			}
			return t.Format(layout)
		}
	}
	return template.FuncMap{"date": format("02.01.2006"), "datetime": format("02.01.2006 15:04")}
}

// formatIntegerWithSeparators formats an integer string with space separators every 3 digits.
// Supports negative numbers and preallocates the output slice with exact capacity.
func formatIntegerWithSeparators(intPart string) string {
	negative := ""
	if strings.HasPrefix(intPart, "-") {
		negative = "-"
		intPart = intPart[1:]
	}
	if len(intPart) <= 3 {
		return negative + intPart
	}
	spaces := (len(intPart) - 1) / 3
	result := make([]byte, 0, len(intPart)+spaces)
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			result = append(result, ' ')
		}
		result = append(result, byte(c))
	}
	return negative + string(result)
}

// parseTime reads a moment, returned in loc, or a day or time without a time
// zone, taken as it is.
func parseTime(v any, loc *time.Location) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t.In(loc), true
	case types.Date:
		return t.Start(loc), !t.IsZero()
	case string:
		for _, layout := range []string{
			time.RFC3339,
			"2006-01-02T15:04:05Z07:00",
			"2006-01-02 15:04:05",
			"2006-01-02",
		} {
			parsed, err := time.ParseInLocation(layout, t, loc)
			if err == nil {
				return parsed.In(loc), true
			}
		}
	}
	return time.Time{}, false
}

// getOrParseTemplate returns a cached or newly parsed template.
// Uses a bounded LRU cache to prevent unbounded memory growth.
func (e *Engine) getOrParseTemplate(tmplText string) (*template.Template, error) {
	e.tmplMu.Lock()
	if elem, ok := e.tmplLookup[tmplText]; ok {
		e.tmplOrder.MoveToFront(elem)
		e.tmplMu.Unlock()
		return elem.Value.(*tmplCacheEntry).tmpl, nil
	}
	e.tmplMu.Unlock()

	// Parse outside the lock (expensive operation)
	tmpl, err := template.New("action").Option("missingkey=zero").Funcs(safeFuncMap).Parse(tmplText)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}

	e.tmplMu.Lock()
	defer e.tmplMu.Unlock()

	// Double-check after reacquiring lock
	if elem, ok := e.tmplLookup[tmplText]; ok {
		e.tmplOrder.MoveToFront(elem)
		return elem.Value.(*tmplCacheEntry).tmpl, nil
	}

	// Evict LRU if at capacity
	if e.tmplOrder.Len() >= _tmplCacheMaxSize {
		oldest := e.tmplOrder.Back()
		if oldest != nil {
			entry := oldest.Value.(*tmplCacheEntry)
			delete(e.tmplLookup, entry.text)
			e.tmplOrder.Remove(oldest)
		}
	}

	elem := e.tmplOrder.PushFront(&tmplCacheEntry{text: tmplText, tmpl: tmpl})
	e.tmplLookup[tmplText] = elem

	return tmpl, nil
}

// RenderTemplate renders a Go text/template against data with safety limits.
// Uses a restricted FuncMap (no `call`) and enforces output size limits.
func (e *Engine) RenderTemplate(ctx context.Context, tmplText string, data map[string]any) (string, error) {
	cached, err := e.getOrParseTemplate(tmplText)
	if err != nil {
		return "", err
	}
	// The cache is shared by tenants, the time zone is not.
	tmpl, err := cached.Clone()
	if err != nil {
		return "", fmt.Errorf("clone template: %w", err)
	}
	tmpl.Funcs(calendarFuncs(e.Location(ctx)))

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute template: %w", err)
	}

	if buf.Len() > _maxTemplateOutputSize {
		return "", fmt.Errorf("rendered output exceeds %d bytes limit", _maxTemplateOutputSize)
	}

	return buf.String(), nil
}

func exactInteger(value any) (int64, error) {
	switch n := value.(type) {
	case interface{ MinorUnitsValue() int64 }:
		return n.MinorUnitsValue(), nil
	case int:
		return int64(n), nil
	case int64:
		return n, nil
	case json.Number:
		return n.Int64()
	case string:
		value, err := types.ParseMinorUnits(n)
		return int64(value), err
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || math.Abs(n) > 9007199254740991 {
			return 0, fmt.Errorf("expected an exact integer")
		}
		return int64(n), nil
	default:
		return 0, fmt.Errorf("expected an integer, got %T", value)
	}
}

func formatMoney(rawAmount, scale any) (string, error) {
	minor, err := exactInteger(rawAmount)
	if err != nil {
		return "", fmt.Errorf("invalid money amount: %w", err)
	}
	dp, err := exactInteger(scale)
	if err != nil || dp < 0 || dp > 18 {
		return "", fmt.Errorf("invalid currency scale")
	}
	decimal, err := types.FormatMinorUnits(minor, int(dp))
	if err != nil {
		return "", err
	}
	parts := strings.SplitN(decimal, ".", 2)
	formatted := formatIntegerWithSeparators(parts[0])
	if len(parts) == 2 {
		formatted += "," + parts[1]
	}
	return formatted, nil
}
