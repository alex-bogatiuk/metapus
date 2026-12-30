package content

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/reminder"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/reminder_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/logger"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/messaging"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/notifications"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const _defaultReminderLeaseTTL = 90 * time.Second

// EmailSendFunc abstracts platform email delivery for deterministic testing.
type EmailSendFunc func(ctx context.Context, accountID id.ID, to, subject, body string) (messaging.SendResult, error)

// ReminderEngine plans, synchronizes, verifies and dispatches automotive
// service reminders with injectable clock and email transport.
type ReminderEngine struct {
	Now            func() time.Time
	SendEmail      EmailSendFunc
	AutoServiceOn  func(context.Context) (bool, error)
	SchedulingOn   func(context.Context) (bool, error)
	LeaseTTL       time.Duration
}

// NewReminderEngine creates a production ReminderEngine wired to platform
// messaging and tenant functional options.
func NewReminderEngine(autoServiceOn, schedulingOn func(context.Context) (bool, error)) *ReminderEngine {
	return &ReminderEngine{
		Now:           func() time.Time { return time.Now().UTC() },
		SendEmail:     messaging.SendEmail,
		AutoServiceOn: autoServiceOn,
		SchedulingOn:  schedulingOn,
		LeaseTTL:      _defaultReminderLeaseTTL,
	}
}

func (e *ReminderEngine) now() time.Time {
	if e != nil && e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *ReminderEngine) leaseTTL() time.Duration {
	if e != nil && e.LeaseTTL > 0 {
		return e.LeaseTTL
	}
	return _defaultReminderLeaseTTL
}

func (e *ReminderEngine) sendEmail(ctx context.Context, accountID id.ID, to, subject, body string) (messaging.SendResult, error) {
	if e != nil && e.SendEmail != nil {
		return e.SendEmail(ctx, accountID, to, subject, body)
	}
	return messaging.SendEmail(ctx, accountID, to, subject, body)
}

func (e *ReminderEngine) optionsState(ctx context.Context) (autoOn, schedOn bool, err error) {
	if e.AutoServiceOn != nil {
		autoOn, err = e.AutoServiceOn(ctx)
		if err != nil {
			return false, false, err
		}
	} else {
		autoOn = true
	}
	if !autoOn {
		return false, false, nil
	}
	if e.SchedulingOn != nil {
		schedOn, err = e.SchedulingOn(ctx)
		if err != nil {
			return false, false, err
		}
	} else {
		schedOn = true
	}
	return autoOn, schedOn, nil
}

// --- Transactional sync hooks (called inside document/catalog write tx) ---

// SyncAppointment updates or cancels reminder tasks for one booking atomically
// inside the booking's write transaction.
func (e *ReminderEngine) SyncAppointment(ctx context.Context, bookingID id.ID) error {
	now := e.now()
	autoOn, schedOn, err := e.optionsState(ctx)
	if err != nil {
		return err
	}
	if !autoOn || !schedOn {
		_, err = reminder_repo.CancelPendingForBasis(ctx, reminder.BasisBooking, bookingID, nil, "", reminder.StatusCancelled, "option_disabled", "Опция автосервиса или планирования ресурсов выключена", now)
		return err
	}
	rec, err := reminder_repo.ReadVisitBasis(ctx, bookingID)
	if err != nil {
		return err
	}
	if rec == nil {
		_, err = reminder_repo.CancelPendingForBasis(ctx, reminder.BasisBooking, bookingID, nil, "", reminder.StatusCancelled, "appointment_deleted", "Запись удалена", now)
		return err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		loc = time.UTC
	}
	kind := reminder.KindVisit
	rules, err := reminder_repo.ListEnabledRules(ctx, &rec.OrganizationID, &kind)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		_, err = reminder_repo.CancelPendingForBasis(ctx, reminder.BasisBooking, bookingID, nil, "", reminder.StatusCancelled, "rule_disabled", "Нет активного правила напоминаний о визите", now)
		return err
	}
	for _, rule := range rules {
		if err := e.planVisitForRule(ctx, rule, *rec, now, loc, nil); err != nil {
			return err
		}
	}
	return nil
}

func (e *ReminderEngine) planVisitForRule(ctx context.Context, rule reminder.Rule, rec reminder_repo.VisitRecord, now time.Time, loc *time.Location, reEnabledAt *time.Time) error {
	dec := reminder.EvaluateVisit(rule, rec.VisitBasis, now, loc, reEnabledAt)
	if !dec.ShouldSchedule {
		_, err := reminder_repo.CancelPendingForBasis(ctx, reminder.BasisBooking, rec.BookingID, &rule.ID, "", reminder.StatusCancelled, dec.SkipCode, dec.SkipMessage, now)
		return err
	}
	rLoc := rule.ResolveLocation(rec.BookingTZ, loc)
	localStart := rec.VisitStart.In(rLoc)
	summary := fmt.Sprintf("Запись № %s на %s %s", rec.Number, localStart.Format("02.01.2006"), localStart.Format("15:04"))
	if rec.VehicleName != "" {
		summary += " · " + rec.VehicleName
	}

	task := reminder.Task{
		RuleID:                rule.ID,
		RuleVersion:           rule.Version,
		OrganizationID:        rule.OrganizationID,
		Kind:                  reminder.KindVisit,
		BasisType:             reminder.BasisBooking,
		BasisID:               rec.BookingID,
		CycleKey:              dec.CycleKey,
		ExpectedBasisVersion:  rec.Version,
		ExpectedEventAt:       dec.ExpectedEventAt,
		TriggerReason:         dec.TriggerReason,
		CustomerID:            rec.CustomerID,
		ContactID:             rec.ContactID,
		VehicleID:             rec.VehicleID,
		ResponsibleEmployeeID: resolveResponsibleEmployee(rule, rec.AdvisorID),
		Channel:               rule.Channel,
		DeliveryMode:          rule.DeliveryMode,
		ScheduledFor:          dec.ScheduledFor,
		Status:                reminder.StatusScheduled,
		SnapshotSummary:       summary,
		AttemptNo:             1,
	}
	if err := e.applyPlanningConsentCheck(ctx, rule, &task); err != nil {
		return err
	}
	_, err := reminder_repo.UpsertPlannedTask(ctx, task, now)
	return err
}

func (e *ReminderEngine) applyPlanningConsentCheck(ctx context.Context, rule reminder.Rule, task *reminder.Task) error {
	if rule.Channel == reminder.ChannelInternal {
		return nil
	}
	if task.CustomerID == nil || id.IsNil(*task.CustomerID) {
		task.Status = reminder.StatusBlockedNoClient
		task.ReasonCode = "no_client_card"
		task.ReasonMessage = "Запись без привязанной карточки клиента; внешняя отправка и обход согласия запрещены"
		return nil
	}
	resolved, err := trade.EvaluateContactChannel(ctx, rule.OrganizationID, *task.CustomerID, task.ContactID, string(rule.Channel))
	if err != nil {
		return err
	}
	effectiveChannel := rule.Channel
	if resolved.Status != trade.ChannelAllowed && rule.AllowFallbackChannel && rule.FallbackChannel != "" {
		alt, altErr := trade.EvaluateContactChannel(ctx, rule.OrganizationID, *task.CustomerID, task.ContactID, string(rule.FallbackChannel))
		if altErr != nil {
			return altErr
		}
		if alt.Status == trade.ChannelAllowed {
			resolved = alt
			effectiveChannel = rule.FallbackChannel
		}
	}
	task.Channel = effectiveChannel
	task.RecipientMask = resolved.MaskedAddress
	if resolved.Status != trade.ChannelAllowed {
		if resolved.Status == trade.ChannelNoContact || resolved.Status == trade.ChannelNoAddress {
			task.Status = reminder.StatusBlockedNoChannel
		} else {
			task.Status = reminder.StatusBlockedConsent
		}
		task.ReasonCode = string(resolved.Status)
		task.ReasonMessage = resolved.ReasonMessage
	}
	return nil
}

// SyncVehicle re-evaluates ТО reminders for a vehicle and cancels pending tasks
// belonging to a previous owner on ownership transfer.
func (e *ReminderEngine) SyncVehicle(ctx context.Context, vehicleID id.ID, ownerChanged bool, newOwnerID *id.ID) error {
	now := e.now()
	if ownerChanged {
		if _, err := reminder_repo.CancelPendingForVehicleOwnerChange(ctx, vehicleID, newOwnerID, now); err != nil {
			return err
		}
	}
	autoOn, _, err := e.optionsState(ctx)
	if err != nil || !autoOn {
		return err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		loc = time.UTC
	}
	kind := reminder.KindNextService
	rules, err := reminder_repo.ListEnabledRules(ctx, nil, &kind)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}
	for _, rule := range rules {
		rec, err := reminder_repo.ReadNextServiceBasis(ctx, vehicleID, &rule.OrganizationID)
		if err != nil {
			return err
		}
		if rec == nil {
			_, err = reminder_repo.CancelPendingForBasis(ctx, reminder.BasisVehicle, vehicleID, &rule.ID, "", reminder.StatusCancelled, "vehicle_deleted", "Автомобиль удалён", now)
			if err != nil {
				return err
			}
			continue
		}
		if err := e.planNextServiceForRule(ctx, rule, *rec, now, loc, nil); err != nil {
			return err
		}
	}
	return nil
}

func (e *ReminderEngine) planNextServiceForRule(ctx context.Context, rule reminder.Rule, rec reminder_repo.NextServiceRecord, now time.Time, loc *time.Location, reEnabledAt *time.Time) error {
	dec := reminder.EvaluateNextService(rule, rec.NextServiceBasis, now, loc, reEnabledAt)
	if !dec.ShouldSchedule {
		_, err := reminder_repo.CancelPendingForBasis(ctx, reminder.BasisVehicle, rec.VehicleID, &rule.ID, "", reminder.StatusCancelled, dec.SkipCode, dec.SkipMessage, now)
		return err
	}
	summary := "ТО: " + rec.VehicleName
	if rec.VehiclePlate != "" {
		summary += " (" + rec.VehiclePlate + ")"
	}
	if rec.NextServiceDate != nil && !rec.NextServiceDate.IsZero() {
		summary += " · " + rec.NextServiceDate.Format("02.01.2006")
	}
	if rec.NextServiceMileage > 0 {
		summary += " · " + strconv.Itoa(rec.NextServiceMileage) + " км"
	}

	task := reminder.Task{
		RuleID:                rule.ID,
		RuleVersion:           rule.Version,
		OrganizationID:        rule.OrganizationID,
		Kind:                  reminder.KindNextService,
		BasisType:             reminder.BasisVehicle,
		BasisID:               rec.VehicleID,
		CycleKey:              dec.CycleKey,
		ExpectedBasisVersion:  rec.Version,
		ExpectedEventAt:       dec.ExpectedEventAt,
		TriggerReason:         dec.TriggerReason,
		CustomerID:            rec.ProprietorID,
		VehicleID:             &rec.VehicleID,
		ResponsibleEmployeeID: resolveResponsibleEmployee(rule, rec.LastAdvisorID),
		Channel:               rule.Channel,
		DeliveryMode:          rule.DeliveryMode,
		ScheduledFor:          dec.ScheduledFor,
		Status:                reminder.StatusScheduled,
		SnapshotSummary:       summary,
		AttemptNo:             1,
	}
	if err := e.applyPlanningConsentCheck(ctx, rule, &task); err != nil {
		return err
	}
	_, err := reminder_repo.UpsertPlannedTask(ctx, task, now)
	return err
}

// SyncRecommendation re-evaluates deferred-work reminders for one recommendation.
func (e *ReminderEngine) SyncRecommendation(ctx context.Context, recID id.ID) error {
	now := e.now()
	autoOn, _, err := e.optionsState(ctx)
	if err != nil || !autoOn {
		return err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		loc = time.UTC
	}
	kind := reminder.KindDeferredWork
	rules, err := reminder_repo.ListEnabledRules(ctx, nil, &kind)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return nil
	}
	for _, rule := range rules {
		rec, err := reminder_repo.ReadDeferredWorkBasis(ctx, recID, &rule.OrganizationID)
		if err != nil {
			return err
		}
		if rec == nil {
			_, err = reminder_repo.CancelPendingForBasis(ctx, reminder.BasisRecommendation, recID, &rule.ID, "", reminder.StatusCancelled, "recommendation_withdrawn", "Рекомендация снята", now)
			if err != nil {
				return err
			}
			continue
		}
		// Respect organization boundary when source document belongs to a specific org.
		if rec.OrganizationID != nil && *rec.OrganizationID != rule.OrganizationID {
			continue
		}
		if err := e.planDeferredForRule(ctx, rule, *rec, now, loc, nil); err != nil {
			return err
		}
	}
	return nil
}

func (e *ReminderEngine) planDeferredForRule(ctx context.Context, rule reminder.Rule, rec reminder_repo.DeferredWorkRecord, now time.Time, loc *time.Location, reEnabledAt *time.Time) error {
	dec := reminder.EvaluateDeferredWork(rule, rec.DeferredWorkBasis, now, loc, reEnabledAt)
	if !dec.ShouldSchedule {
		_, err := reminder_repo.CancelPendingForBasis(ctx, reminder.BasisRecommendation, rec.RecommendationID, &rule.ID, "", reminder.StatusCancelled, dec.SkipCode, dec.SkipMessage, now)
		return err
	}
	summary := "Отложенная работа: " + rec.WorkDescription
	if rem := rec.RemainingQuantity(); rem > 0 {
		summary += " (остаток " + rem.String() + ")"
	}
	if rec.VehicleName != "" {
		summary += " · " + rec.VehicleName
	}

	task := reminder.Task{
		RuleID:                rule.ID,
		RuleVersion:           rule.Version,
		OrganizationID:        rule.OrganizationID,
		Kind:                  reminder.KindDeferredWork,
		BasisType:             reminder.BasisRecommendation,
		BasisID:               rec.RecommendationID,
		CycleKey:              dec.CycleKey,
		ExpectedEventAt:       dec.ExpectedEventAt,
		TriggerReason:         dec.TriggerReason,
		CustomerID:            rec.ProprietorID,
		VehicleID:             rec.VehicleID,
		ResponsibleEmployeeID: resolveResponsibleEmployee(rule, rec.AdvisorID),
		Channel:               rule.Channel,
		DeliveryMode:          rule.DeliveryMode,
		ScheduledFor:          dec.ScheduledFor,
		Status:                reminder.StatusScheduled,
		SnapshotSummary:       summary,
		AttemptNo:             1,
	}
	if err := e.applyPlanningConsentCheck(ctx, rule, &task); err != nil {
		return err
	}
	_, err := reminder_repo.UpsertPlannedTask(ctx, task, now)
	return err
}

// OnWorkOrderChanged handles work order lifecycle changes:
//   - When a confirmed ТО work order is closed & posted, records ТО completion and cancels old ТО reminders.
//   - When a previously closed ТО work order is reopened/unposted/cancelled/deleted, removes its ТО completion.
//   - Refreshes vehicle mileage & deferred recommendations tied to this work order.
func (e *ReminderEngine) OnWorkOrderChanged(ctx context.Context, order *work_order.WorkOrder, vehicleID *id.ID, mileageKm int) error {
	if order == nil {
		return nil
	}
	isClosedPosted := order.Posted && !order.DeletionMark && string(order.Status) == "closed"
	if isClosedPosted && vehicleID != nil && !id.IsNil(*vehicleID) {
		isTO, err := reminder_repo.IsWorkOrderScheduledMaintenance(ctx, order.ID)
		if err != nil {
			return err
		}
		if isTO {
			rec, err := reminder_repo.ReadNextServiceBasis(ctx, *vehicleID, order.OrganizationID)
			if err != nil {
				return err
			}
			if rec != nil {
				closedAt := e.now()
				if order.ClosedAt != nil && !order.ClosedAt.IsZero() {
					closedAt = order.ClosedAt.UTC()
				}
				actor := parseUserID(appctx.GetUserID(ctx))
				if err := reminder_repo.RecordServiceCycleCompletion(
					ctx, *vehicleID, &order.ID, closedAt, mileageKm,
					rec.NextServiceDate, rec.NextServiceMileage, "Закрыт заказ-наряд ТО № "+order.Number, actor,
				); err != nil {
					return err
				}
			}
		}
	} else {
		if err := reminder_repo.RemoveWorkOrderServiceCompletion(ctx, order.ID); err != nil {
			return err
		}
	}

	if vehicleID != nil && !id.IsNil(*vehicleID) {
		if err := e.SyncVehicle(ctx, *vehicleID, false, nil); err != nil {
			return err
		}
	}
	recIDs, err := reminder_repo.ListRecommendationIDsForDocument(ctx, order.ID)
	if err != nil {
		return err
	}
	for _, rid := range recIDs {
		if err := e.SyncRecommendation(ctx, rid); err != nil {
			return err
		}
	}
	return nil
}

// ReconcileAll runs a full idempotent planning pass across all enabled rules
// (optionally scoped to one organization). Safe for concurrent worker replicas.
func (e *ReminderEngine) ReconcileAll(ctx context.Context, orgID *id.ID) (int, error) {
	now := e.now()
	var scheduledCount int
	err := postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
		autoOn, schedOn, err := e.optionsState(ctx)
		if err != nil {
			return err
		}
		rt, err := reminder_repo.SyncRuntimeOptions(ctx, autoOn, schedOn, now)
		if err != nil {
			return err
		}
		if !autoOn {
			_, err = reminder_repo.CancelPendingForOption(ctx,
				[]reminder.Kind{reminder.KindVisit, reminder.KindNextService, reminder.KindDeferredWork},
				"option_disabled", "Опция «Автосервис» отключена", now)
			return err
		}
		if !schedOn {
			if _, err := reminder_repo.CancelPendingForOption(ctx,
				[]reminder.Kind{reminder.KindVisit},
				"option_disabled", "Опция «Планирование ресурсов» отключена", now); err != nil {
				return err
			}
		}
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			loc = time.UTC
		}
		rules, err := reminder_repo.ListEnabledRules(ctx, orgID, nil)
		if err != nil {
			return err
		}
		for _, rule := range rules {
			if err := reminder_repo.LockRule(ctx, rule.ID); err != nil {
				return err
			}
			n, err := e.reconcileRule(ctx, rule, schedOn, now, loc, rt)
			if err != nil {
				return err
			}
			scheduledCount += n
		}
		return nil
	})
	return scheduledCount, err
}

func (e *ReminderEngine) reconcileRule(ctx context.Context, rule reminder.Rule, schedOn bool, now time.Time, loc *time.Location, rt reminder_repo.RuntimeState) (int, error) {
	var created int
	switch rule.Kind {
	case reminder.KindVisit:
		if !schedOn {
			return 0, nil
		}
		visits, err := reminder_repo.ListActiveVisitBases(ctx, rule.OrganizationID, now)
		if err != nil {
			return 0, err
		}
		reEnabledAt := maxTimePtr(rt.AutoServiceEnabledAt, rt.SchedulingEnabledAt)
		for _, v := range visits {
			before := created
			if err := e.planVisitForRule(ctx, rule, v, now, loc, reEnabledAt); err != nil {
				return created, err
			}
			_ = before
			created++
		}
	case reminder.KindNextService:
		vids, err := reminder_repo.ListNextServiceVehicleIDs(ctx)
		if err != nil {
			return 0, err
		}
		for _, vid := range vids {
			rec, err := reminder_repo.ReadNextServiceBasis(ctx, vid, &rule.OrganizationID)
			if err != nil {
				return created, err
			}
			if rec == nil {
				continue
			}
			if err := e.planNextServiceForRule(ctx, rule, *rec, now, loc, rt.AutoServiceEnabledAt); err != nil {
				return created, err
			}
			created++
		}
	case reminder.KindDeferredWork:
		rids, err := reminder_repo.ListActualRecommendationIDs(ctx)
		if err != nil {
			return 0, err
		}
		for _, rid := range rids {
			rec, err := reminder_repo.ReadDeferredWorkBasis(ctx, rid, &rule.OrganizationID)
			if err != nil {
				return created, err
			}
			if rec == nil {
				continue
			}
			if rec.OrganizationID != nil && *rec.OrganizationID != rule.OrganizationID {
				continue
			}
			if err := e.planDeferredForRule(ctx, rule, *rec, now, loc, rt.AutoServiceEnabledAt); err != nil {
				return created, err
			}
			created++
		}
	}
	return created, nil
}

// --- Two-phase worker dispatch (NO DB transaction held during SMTP I/O!) ---

// ClaimNextDue claims one due task in a short transaction (Phase 1a).
// Exposed so tests can deterministically mutate a booking or revoke consent
// AFTER claim and BEFORE pre-send verification (Phase 1b).
func (e *ReminderEngine) ClaimNextDue(ctx context.Context, workerID string) (*reminder.Task, error) {
	var claimed *reminder.Task
	err := postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
		var err error
		claimed, err = reminder_repo.ClaimNextDueTask(ctx, e.now(), e.leaseTTL(), workerID)
		return err
	})
	return claimed, err
}

// preparedSend holds strictly in-memory delivery payload produced by Phase 1b
// after all live basis, option, rule, consent and account checks pass.
type preparedSend struct {
	needsEmail     bool
	accountID      id.ID
	attemptID      id.ID
	recipientEmail string // held ONLY in memory for this call; never logged or stored
	recipientMask  string
	message        reminder.RenderedMessage
	rule           reminder.Rule
	notifyUsers    []id.ID
	basisLink      string
}

// ProcessClaimed executes Phase 1b (fresh pre-send verification in short tx),
// Phase 2 (external SMTP send OUTSIDE any DB tx), and Phase 3 (fenced finalize
// in short tx) for a previously claimed task.
func (e *ReminderEngine) ProcessClaimed(ctx context.Context, task *reminder.Task) error {
	if task == nil || task.LeaseToken == nil {
		return nil
	}
	// Run live consent & option checks under system scope (no user session in worker).
	sysCtx := security.WithSystemScope(ctx)
	now := e.now()
	leaseToken := *task.LeaseToken

	var prep preparedSend
	err := postgres.MustGetTxManager(sysCtx).RunInTransaction(sysCtx, func(txCtx context.Context) error {
		var err error
		prep, err = e.prepareClaimedTx(txCtx, task, leaseToken, now)
		return err
	})
	if err != nil {
		return err
	}
	if !prep.needsEmail {
		return nil
	}

	// Phase 2: External SMTP delivery strictly OUTSIDE any DB transaction!
	res, sendErr := e.sendEmail(sysCtx, prep.accountID, prep.recipientEmail, prep.message.Subject, prep.message.Body)
	if sendErr != nil && res.Outcome == "" {
		res = messaging.SendResult{
			Outcome:    messaging.OutcomeFailedBeforeSend,
			ReasonCode: "transport_error",
			SafeError:  "Сбой почтового транспорта до передачи сообщения",
		}
	}

	// Phase 3: Fenced finalization in a short transaction.
	finNow := e.now()
	return postgres.MustGetTxManager(sysCtx).RunInTransaction(sysCtx, func(txCtx context.Context) error {
		switch res.Outcome {
		case messaging.OutcomeSent:
			sentAt := finNow
			ok, err := reminder_repo.FinalizeTask(txCtx, reminder_repo.FinalizeParams{
				TaskID:           task.ID,
				LeaseToken:       leaseToken,
				ExpectedStatus:   reminder.StatusSending,
				NewStatus:        reminder.StatusSent,
				ReasonCode:       "smtp_accepted",
				ReasonMessage:    "Письмо передано почтовому серверу (SMTP 250 OK)",
				RecipientMask:    prep.recipientMask,
				TransportRetries: task.TransportRetries,
				SentAt:           &sentAt,
				ResolvedAt:       &sentAt,
				AttemptID:        &prep.attemptID,
				AttemptStatus:    "sent",
				Transport:        "smtp_email",
				EmailAccountID:   &prep.accountID,
				Channel:          task.Channel,
				OrganizationID:   task.OrganizationID,
				Now:              finNow,
			})
			if err != nil || !ok {
				return err
			}
			if prep.rule.DeliveryMode == reminder.DeliveryClientEmailAndInternal {
				if err := notifyStaffReminder(txCtx, *task, prep.notifyUsers, prep.message.Subject, prep.message.Body, prep.basisLink); err != nil {
					return err
				}
			}
			return e.maybeScheduleNextAttempt(txCtx, prep.rule, *task, finNow)

		case messaging.OutcomeAccountUnavailable:
			resolvedAt := finNow
			_, err := reminder_repo.FinalizeTask(txCtx, reminder_repo.FinalizeParams{
				TaskID:           task.ID,
				LeaseToken:       leaseToken,
				ExpectedStatus:   reminder.StatusSending,
				NewStatus:        reminder.StatusBlockedTransport,
				ReasonCode:       res.ReasonCode,
				ReasonMessage:    res.SafeError,
				RecipientMask:    prep.recipientMask,
				TransportRetries: task.TransportRetries,
				ResolvedAt:       &resolvedAt,
				AttemptID:        &prep.attemptID,
				AttemptStatus:    "blocked",
				Transport:        "smtp_email",
				EmailAccountID:   &prep.accountID,
				Channel:          task.Channel,
				OrganizationID:   task.OrganizationID,
				Now:              finNow,
			})
			return err

		case messaging.OutcomeUnknown:
			// CRITICAL: never auto-retry on uncertain SMTP DATA completion outcome!
			resolvedAt := finNow
			_, err := reminder_repo.FinalizeTask(txCtx, reminder_repo.FinalizeParams{
				TaskID:           task.ID,
				LeaseToken:       leaseToken,
				ExpectedStatus:   reminder.StatusSending,
				NewStatus:        reminder.StatusOutcomeUnknown,
				ReasonCode:       res.ReasonCode,
				ReasonMessage:    res.SafeError,
				RecipientMask:    prep.recipientMask,
				TransportRetries: task.TransportRetries,
				ResolvedAt:       &resolvedAt,
				AttemptID:        &prep.attemptID,
				AttemptStatus:    "outcome_unknown",
				Transport:        "smtp_email",
				EmailAccountID:   &prep.accountID,
				Channel:          task.Channel,
				OrganizationID:   task.OrganizationID,
				Now:              finNow,
			})
			return err

		default: // OutcomeFailedBeforeSend -> safe to retry up to MaxTransportRetries
			nextRetryCount := task.TransportRetries + 1
			if nextRetryCount <= prep.rule.MaxTransportRetries {
				nextAt := finNow.Add(reminder.RetryDelay(nextRetryCount))
				_, err := reminder_repo.FinalizeTask(txCtx, reminder_repo.FinalizeParams{
					TaskID:           task.ID,
					LeaseToken:       leaseToken,
					ExpectedStatus:   reminder.StatusSending,
					NewStatus:        reminder.StatusRetryScheduled,
					ReasonCode:       res.ReasonCode,
					ReasonMessage:    res.SafeError,
					RecipientMask:    prep.recipientMask,
					NextScheduledFor: &nextAt,
					TransportRetries: nextRetryCount,
					AttemptID:        &prep.attemptID,
					AttemptStatus:    "failed_before_send",
					Transport:        "smtp_email",
					EmailAccountID:   &prep.accountID,
					Channel:          task.Channel,
					OrganizationID:   task.OrganizationID,
					Now:              finNow,
				})
				return err
			}
			resolvedAt := finNow
			_, err := reminder_repo.FinalizeTask(txCtx, reminder_repo.FinalizeParams{
				TaskID:           task.ID,
				LeaseToken:       leaseToken,
				ExpectedStatus:   reminder.StatusSending,
				NewStatus:        reminder.StatusFailed,
				ReasonCode:       res.ReasonCode,
				ReasonMessage:    res.SafeError,
				RecipientMask:    prep.recipientMask,
				TransportRetries: nextRetryCount,
				ResolvedAt:       &resolvedAt,
				AttemptID:        &prep.attemptID,
				AttemptStatus:    "failed_before_send",
				Transport:        "smtp_email",
				EmailAccountID:   &prep.accountID,
				Channel:          task.Channel,
				OrganizationID:   task.OrganizationID,
				Now:              finNow,
			})
			return err
		}
	})
}

func (e *ReminderEngine) prepareClaimedTx(ctx context.Context, task *reminder.Task, leaseToken id.ID, now time.Time) (preparedSend, error) {
	cancel := func(status reminder.TaskStatus, attemptStatus, code, msg, mask string) (preparedSend, error) {
		resolved := now
		_, err := reminder_repo.FinalizeTask(ctx, reminder_repo.FinalizeParams{
			TaskID:           task.ID,
			LeaseToken:       leaseToken,
			ExpectedStatus:   reminder.StatusClaimed,
			NewStatus:        status,
			ReasonCode:       code,
			ReasonMessage:    msg,
			RecipientMask:    mask,
			TransportRetries: task.TransportRetries,
			ResolvedAt:       &resolved,
			AttemptStatus:    attemptStatus,
			Transport:        "none",
			Channel:          task.Channel,
			OrganizationID:   task.OrganizationID,
			Now:              now,
		})
		return preparedSend{}, err
	}

	// 1. Live functional option check.
	autoOn, schedOn, err := e.optionsState(ctx)
	if err != nil {
		return preparedSend{}, err
	}
	if !autoOn || (task.Kind == reminder.KindVisit && !schedOn) {
		return cancel(reminder.StatusCancelled, "cancelled", "option_disabled", "Функциональная опция отключена перед отправкой", "")
	}

	// 2. Live rule check (enabled, version, channel/mode unchanged).
	rule, err := reminder_repo.GetRule(ctx, task.RuleID)
	if err != nil {
		return cancel(reminder.StatusCancelled, "cancelled", "rule_deleted", "Правило напоминания удалено", "")
	}
	if !rule.Enabled {
		return cancel(reminder.StatusCancelled, "cancelled", "rule_disabled", "Правило напоминания отключено", "")
	}
	if rule.Version != task.RuleVersion {
		return cancel(reminder.StatusSuperseded, "cancelled", "rule_changed", "Правило напоминания изменено", "")
	}

	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		loc = time.UTC
	}

	// 3. Live basis re-verification (catches reschedules, cancellations, no-shows,
	// receptions, owner transfers, completed ТО, declined/done recommendations —
	// EVEN IF mutated after the worker already claimed the task!).
	var (
		tplData         reminder.TemplateData
		liveCustomerID  *id.ID
		liveContactID   *id.ID
		basisLink       string
		docCreatedBy    *id.ID
	)
	tplData.Organization = reminder_repo.OrganizationName(ctx, rule.OrganizationID)

	switch task.Kind {
	case reminder.KindVisit:
		rec, err := reminder_repo.ReadVisitBasis(ctx, task.BasisID)
		if err != nil {
			return preparedSend{}, err
		}
		if rec == nil {
			return cancel(reminder.StatusCancelled, "cancelled", "appointment_deleted", "Запись удалена", "")
		}
		if rec.OrganizationID != task.OrganizationID {
			return cancel(reminder.StatusCancelled, "cancelled", "organization_changed", "Изменилась организация записи", "")
		}
		dec := reminder.EvaluateVisit(*rule, rec.VisitBasis, now, loc, nil)
		if !dec.ShouldSchedule {
			return cancel(reminder.StatusCancelled, "cancelled", dec.SkipCode, dec.SkipMessage, "")
		}
		if dec.CycleKey != task.CycleKey {
			return cancel(reminder.StatusSuperseded, "cancelled", "appointment_rescheduled", "Время записи было перенесено после захвата задачи", "")
		}
		if !sameIDPtr(rec.CustomerID, task.CustomerID) {
			return cancel(reminder.StatusCancelled, "cancelled", "customer_changed", "Изменился клиент записи", "")
		}
		rLoc := rule.ResolveLocation(rec.BookingTZ, loc)
		localStart := rec.VisitStart.In(rLoc)
		tplData.ClientName = rec.ClientName
		tplData.Vehicle = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
		tplData.Plate = rec.VehiclePlate
		tplData.EventDate = localStart.Format("02.01.2006")
		tplData.EventTime = localStart.Format("15:04")
		tplData.TimeZone = rLoc.String()
		tplData.Subject = rec.Subject
		tplData.DocumentNumber = rec.Number
		liveCustomerID = rec.CustomerID
		liveContactID = rec.ContactID
		docCreatedBy = rec.CreatedBy
		basisLink = "/processings/service_appointments?bookingId=" + rec.BookingID.String()

	case reminder.KindNextService:
		rec, err := reminder_repo.ReadNextServiceBasis(ctx, task.BasisID, &rule.OrganizationID)
		if err != nil {
			return preparedSend{}, err
		}
		if rec == nil {
			return cancel(reminder.StatusCancelled, "cancelled", "vehicle_deleted", "Автомобиль удалён", "")
		}
		if !sameIDPtr(rec.ProprietorID, task.CustomerID) {
			return cancel(reminder.StatusCancelled, "cancelled", "owner_changed", "Сменился владелец автомобиля", "")
		}
		dec := reminder.EvaluateNextService(*rule, rec.NextServiceBasis, now, loc, nil)
		if !dec.ShouldSchedule {
			return cancel(reminder.StatusCancelled, "cancelled", dec.SkipCode, dec.SkipMessage, "")
		}
		if dec.CycleKey != task.CycleKey {
			return cancel(reminder.StatusSuperseded, "cancelled", "next_service_changed", "План следующего ТО изменён", "")
		}
		tplData.ClientName = rec.ClientName
		tplData.Vehicle = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
		tplData.Plate = rec.VehiclePlate
		if rec.NextServiceDate != nil && !rec.NextServiceDate.IsZero() {
			tplData.TargetDate = rec.NextServiceDate.Format("02.01.2006")
		}
		tplData.TargetMileageKm = rec.NextServiceMileage
		if rec.ActualMileageKm != nil {
			tplData.CurrentMileage = strconv.Itoa(*rec.ActualMileageKm) + " км"
		}
		tplData.Note = rec.NextServiceNote
		liveCustomerID = rec.ProprietorID
		basisLink = "/processings/client_dossier?vehicle=" + rec.VehicleID.String()

	case reminder.KindDeferredWork:
		rec, err := reminder_repo.ReadDeferredWorkBasis(ctx, task.BasisID, &rule.OrganizationID)
		if err != nil {
			return preparedSend{}, err
		}
		if rec == nil {
			return cancel(reminder.StatusCancelled, "cancelled", "recommendation_withdrawn", "Рекомендация снята", "")
		}
		if !sameIDPtr(rec.ProprietorID, task.CustomerID) {
			return cancel(reminder.StatusCancelled, "cancelled", "owner_changed", "Сменился владелец автомобиля", "")
		}
		dec := reminder.EvaluateDeferredWork(*rule, rec.DeferredWorkBasis, now, loc, nil)
		if !dec.ShouldSchedule {
			return cancel(reminder.StatusCancelled, "cancelled", dec.SkipCode, dec.SkipMessage, "")
		}
		if dec.CycleKey != task.CycleKey {
			return cancel(reminder.StatusSuperseded, "cancelled", "recommendation_changed", "Условия отложенной работы изменились", "")
		}
		tplData.ClientName = rec.ClientName
		tplData.Vehicle = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
		tplData.Plate = rec.VehiclePlate
		tplData.WorkDescription = rec.WorkDescription
		if rem := rec.RemainingQuantity(); rem > 0 {
			tplData.RemainingText = rem.String()
		}
		liveCustomerID = rec.ProprietorID
		basisLink = "/processings/car_recommendations"
		if rec.VehicleID != nil {
			basisLink += "?vehicleId=" + rec.VehicleID.String()
		}
	}

	// Render template safely.
	rendered, err := reminder.RenderMessage(rule.SubjectTemplate, rule.BodyTemplate, tplData)
	if err != nil {
		return cancel(reminder.StatusFailed, "failed_before_send", "template_error", "Ошибка рендеринга шаблона напоминания", "")
	}

	// Resolve staff recipients for internal notifications/tasks.
	staffUsers := resolveStaffRecipients(ctx, *rule, docCreatedBy)

	// 4. Live consent & channel evaluation (trade.EvaluateContactChannel)!
	effectiveChannel := rule.Channel
	var resolvedContact trade.ResolvedContactChannel
	if rule.Channel != reminder.ChannelInternal {
		if liveCustomerID == nil || id.IsNil(*liveCustomerID) {
			return cancel(reminder.StatusBlockedNoClient, "blocked", "no_client_card",
				"Клиент не привязан к карточке контрагента; отправка и обход согласия запрещены", "")
		}
		contactRef := liveContactID
		if contactRef == nil {
			contactRef = task.ContactID
		}
		resolvedContact, err = trade.EvaluateContactChannel(ctx, rule.OrganizationID, *liveCustomerID, contactRef, string(rule.Channel))
		if err != nil {
			return preparedSend{}, err
		}
		// Never switch channels unless explicitly enabled in the rule AND the fallback channel has its own granted consent!
		if resolvedContact.Status != trade.ChannelAllowed && rule.AllowFallbackChannel && rule.FallbackChannel != "" {
			alt, altErr := trade.EvaluateContactChannel(ctx, rule.OrganizationID, *liveCustomerID, contactRef, string(rule.FallbackChannel))
			if altErr != nil {
				return preparedSend{}, altErr
			}
			if alt.Status == trade.ChannelAllowed {
				resolvedContact = alt
				effectiveChannel = rule.FallbackChannel
			}
		}
		if resolvedContact.Status != trade.ChannelAllowed {
			status := reminder.StatusBlockedConsent
			if resolvedContact.Status == trade.ChannelNoContact || resolvedContact.Status == trade.ChannelNoAddress {
				status = reminder.StatusBlockedNoChannel
			}
			return cancel(status, "blocked", string(resolvedContact.Status), resolvedContact.ReasonMessage, resolvedContact.MaskedAddress)
		}
	}

	// 5. Decide internal task vs external SMTP email.
	if !rule.UsesClientEmail() || effectiveChannel != reminder.ChannelEmail {
		// Internal task on permitted channel (or pure internal notification).
		// Note: for phone/sms we NEVER claim external delivery (I03 boundary) — only task_created!
		if err := notifyStaffReminder(ctx, *task, staffUsers, rendered.Subject, rendered.Body, basisLink); err != nil {
			return preparedSend{}, err
		}
		resolved := now
		msg := "Создана задача сотруднику на разрешённый контакт"
		if rule.Channel == reminder.ChannelInternal {
			msg = "Отправлено внутреннее уведомление сотруднику"
		}
		_, err := reminder_repo.FinalizeTask(ctx, reminder_repo.FinalizeParams{
			TaskID:           task.ID,
			LeaseToken:       leaseToken,
			ExpectedStatus:   reminder.StatusClaimed,
			NewStatus:        reminder.StatusTaskCreated,
			ReasonCode:       "internal_task_created",
			ReasonMessage:    msg,
			RecipientMask:    resolvedContact.MaskedAddress,
			TransportRetries: task.TransportRetries,
			ResolvedAt:       &resolved,
			AttemptStatus:    "task_created",
			Transport:        "internal_notification",
			Channel:          effectiveChannel,
			OrganizationID:   task.OrganizationID,
			Now:              now,
		})
		if err != nil {
			return preparedSend{}, err
		}
		if err := e.maybeScheduleNextAttempt(ctx, *rule, *task, now); err != nil {
			return preparedSend{}, err
		}
		return preparedSend{}, nil
	}

	// 6. Verify Email account is active right before committing 'sending'.
	if rule.EmailAccountID == nil || id.IsNil(*rule.EmailAccountID) {
		return cancel(reminder.StatusBlockedTransport, "blocked", "account_not_configured", "В правиле не выбран почтовый аккаунт", resolvedContact.MaskedAddress)
	}
	acc, err := messaging.GetEmailAccount(ctx, *rule.EmailAccountID)
	if err != nil {
		return cancel(reminder.StatusBlockedTransport, "blocked", "account_not_found", "Почтовый аккаунт не найден или удалён", resolvedContact.MaskedAddress)
	}
	if !acc.IsActive {
		return cancel(reminder.StatusBlockedTransport, "blocked", "account_disabled", "Почтовый транспорт отключён", resolvedContact.MaskedAddress)
	}

	// Commit 'sending' state and 'sending' attempt BEFORE exiting transaction!
	attemptID, ok, err := reminder_repo.TransitionClaimedToSending(ctx, task.ID, leaseToken, task.OrganizationID, effectiveChannel, rule.EmailAccountID, resolvedContact.MaskedAddress, now)
	if err != nil || !ok {
		return preparedSend{}, err
	}

	return preparedSend{
		needsEmail:     true,
		accountID:      *rule.EmailAccountID,
		attemptID:      attemptID,
		recipientEmail: resolvedContact.Address,
		recipientMask:  resolvedContact.MaskedAddress,
		message:        rendered,
		rule:           *rule,
		notifyUsers:    staffUsers,
		basisLink:      basisLink,
	}, nil
}

func (e *ReminderEngine) maybeScheduleNextAttempt(ctx context.Context, rule reminder.Rule, finished reminder.Task, now time.Time) error {
	if rule.Kind == reminder.KindVisit || finished.AttemptNo >= rule.MaxAttempts || rule.RepeatEveryDays <= 0 {
		return nil
	}
	next := finished
	next.ID = id.New()
	next.AttemptNo = finished.AttemptNo + 1
	next.ScheduledFor = now.UTC().AddDate(0, 0, rule.RepeatEveryDays)
	next.Status = reminder.StatusScheduled
	next.ReasonCode = ""
	next.ReasonMessage = ""
	next.TransportRetries = 0
	next.LeaseToken = nil
	next.LeaseUntil = nil
	next.DispatchedAt = nil
	next.SentAt = nil
	next.ResolvedAt = nil
	_, err := reminder_repo.UpsertPlannedTask(ctx, next, now)
	return err
}

// ProcessDueBatch runs lease recovery and dispatches up to maxTasks due items.
func (e *ReminderEngine) ProcessDueBatch(ctx context.Context, workerID string, maxTasks int) (int, error) {
	if maxTasks <= 0 {
		maxTasks = 50
	}
	sysCtx := security.WithSystemScope(ctx)
	if err := postgres.MustGetTxManager(sysCtx).RunInTransaction(sysCtx, func(txCtx context.Context) error {
		_, _, err := reminder_repo.RecoverExpiredLeases(txCtx, e.now())
		return err
	}); err != nil {
		return 0, err
	}

	processed := 0
	for processed < maxTasks {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		claimed, err := e.ClaimNextDue(sysCtx, workerID)
		if err != nil {
			return processed, err
		}
		if claimed == nil {
			break
		}
		if err := e.ProcessClaimed(sysCtx, claimed); err != nil {
			logger.Warn(ctx, "automotive reminder dispatch error", "task_id", claimed.ID, "err", err)
			return processed, err
		}
		processed++
	}
	return processed, nil
}

// --- Helpers (zero PII in notifications/logs!) ---

func notifyStaffReminder(ctx context.Context, task reminder.Task, userIDs []id.ID, title, body, link string) error {
	if len(userIDs) == 0 {
		return nil
	}
	notifRepo := postgres.NewNotificationRepo()
	dedupVal := task.ID.String()
	already, err := notifRepo.UsersNotifiedWith(ctx, "reminder_task_id", dedupVal)
	if err != nil {
		return err
	}
	seen := make(map[id.ID]bool, len(already))
	for _, u := range already {
		seen[u] = true
	}
	batch := make([]*notifications.Notification, 0, len(userIDs))
	linkCopy := link
	for _, uid := range userIDs {
		if seen[uid] {
			continue
		}
		batch = append(batch, &notifications.Notification{
			UserID:   uid,
			Title:    title,
			Message:  body,
			Severity: notifications.SeverityInfo,
			Link:     &linkCopy,
			Attributes: map[string]any{
				"reminder_task_id": dedupVal,
				"reminderKind":     string(task.Kind),
				"basisType":        string(task.BasisType),
				"basisId":          task.BasisID.String(),
			},
		})
	}
	if len(batch) == 0 {
		return nil
	}
	return notifRepo.CreateBatch(ctx, batch)
}

func resolveStaffRecipients(ctx context.Context, rule reminder.Rule, docCreatedBy *id.ID) []id.ID {
	var candidates []id.ID
	if rule.ResponsibleUserID != nil && !id.IsNil(*rule.ResponsibleUserID) {
		candidates = append(candidates, *rule.ResponsibleUserID)
	}
	if docCreatedBy != nil && !id.IsNil(*docCreatedBy) {
		candidates = append(candidates, *docCreatedBy)
	}
	if len(candidates) > 0 {
		cards, err := postgres.UserCards(ctx, candidates)
		if err == nil && len(cards) > 0 {
			out := make([]id.ID, 0, len(cards))
			for _, c := range candidates {
				if _, ok := cards[c]; ok {
					out = append(out, c)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	admins, err := postgres.ActiveAdminIDs(ctx)
	if err != nil {
		return nil
	}
	return admins
}

func resolveResponsibleEmployee(rule reminder.Rule, docAdvisor *id.ID) *id.ID {
	switch rule.ResponsibleMode {
	case reminder.ResponsibleFixedEmployee:
		return copyIDPtr(rule.ResponsibleEmployeeID)
	case reminder.ResponsibleDocumentAdvisor:
		if docAdvisor != nil && !id.IsNil(*docAdvisor) {
			return copyIDPtr(docAdvisor)
		}
		return copyIDPtr(rule.ResponsibleEmployeeID)
	default:
		return copyIDPtr(rule.ResponsibleEmployeeID)
	}
}

func formatVehicleLabel(name, plate string) string {
	name = strings.TrimSpace(name)
	plate = strings.TrimSpace(plate)
	if name != "" && plate != "" {
		return name + " (" + plate + ")"
	}
	if name != "" {
		return name
	}
	return plate
}

func sameIDPtr(a, b *id.ID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func maxTimePtr(a, b *time.Time) *time.Time {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.After(*b) {
		return a
	}
	return b
}

func parseUserID(raw string) *id.ID {
	u, err := id.Parse(strings.TrimSpace(raw))
	if err != nil || id.IsNil(u) {
		return nil
	}
	return &u
}

// ComputeRepairRequestStage derives the factual lifecycle stage of a RepairRequest.
func ComputeRepairRequestStage(r *request.RepairRequest, received bool) string {
	if received {
		return "received"
	}
	if r == nil || !r.Posted {
		return "draft"
	}
	if len(r.Lines) == 0 {
		return "estimated"
	}
	hasAgreed, hasPending, hasDeferred, hasDeclined := false, false, false, false
	for _, l := range r.Lines {
		switch l.Decision {
		case request.Agreed:
			hasAgreed = true
		case request.Pending:
			hasPending = true
		case request.Deferred:
			hasDeferred = true
		case request.Declined:
			hasDeclined = true
		}
	}
	switch {
	case hasAgreed:
		return "agreed"
	case hasPending:
		return "estimated"
	case hasDeferred:
		return "deferred"
	case hasDeclined:
		return "declined"
	default:
		return "estimated"
	}
}

// Keep unused import check satisfied when needed.
var (
	_ *vehicle.Vehicle
	_ *resource_booking.ResourceBooking
)
