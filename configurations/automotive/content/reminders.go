package content

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/reminder"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/reminder_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/messaging"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// ServiceReminders is the processing «Напоминания сервиса»: rules, dry-run rule
// verification, upcoming/overdue queue, delivery log and manual reconciliation.
const ServiceReminders = "service_reminders"

type reminderParams struct {
	// Filters for tasks, rules, attempts, overview.
	OrganizationID        *id.ID              `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	Kind                  reminder.Kind       `json:"kind,omitempty" meta:"label:Вид напоминания"`
	Status                reminder.TaskStatus `json:"status,omitempty" meta:"label:Статус"`
	AttemptStatus         string              `json:"attemptStatus,omitempty" meta:"label:Статус попытки" binding:"omitempty,max=40"`
	CustomerID            *id.ID              `json:"customerId,omitempty" meta:"label:Клиент,ref:counterparty"`
	VehicleID             *id.ID              `json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	BookingID             *id.ID              `json:"bookingId,omitempty" meta:"label:Запись,ref:resource_booking"`
	RecommendationID      *id.ID              `json:"recommendationId,omitempty" meta:"type:id,label:Рекомендация"`
	ResponsibleEmployeeID *id.ID              `json:"responsibleEmployeeId,omitempty" meta:"label:Ответственный,ref:employee"`
	From                  *time.Time          `json:"from,omitempty" meta:"label:С"`
	To                    *time.Time          `json:"to,omitempty" meta:"label:По"`
	OverdueOnly           bool                `json:"overdueOnly,omitempty" meta:"label:Только просроченные"`
	Limit                 int                 `json:"limit,omitempty" meta:"label:Лимит"`
	Offset                int                 `json:"offset,omitempty" meta:"label:Смещение"`

	// Rule save / dry-run test.
	RuleID               *id.ID                   `json:"ruleId,omitempty" meta:"type:id,label:Правило"`
	Version              int                      `json:"version,omitempty" meta:"label:Версия"`
	Name                 string                   `json:"name,omitempty" meta:"label:Название" binding:"omitempty,max=160"`
	Enabled              *bool                    `json:"enabled,omitempty" meta:"label:Включено"`
	TimeZone             string                   `json:"timeZone,omitempty" meta:"label:Часовой пояс" binding:"omitempty,max=64"`
	LeadHours            *int                     `json:"leadHours,omitempty" meta:"label:За сколько часов до визита"`
	MinLeadMinutes       *int                     `json:"minLeadMinutes,omitempty" meta:"label:Минимальный запас (мин)"`
	LeadDays             *int                     `json:"leadDays,omitempty" meta:"label:За сколько дней до ТО"`
	LeadMileageKm        *int                     `json:"leadMileageKm,omitempty" meta:"label:За сколько км до ТО"`
	TriggerMode          reminder.TriggerMode     `json:"triggerMode,omitempty" meta:"label:Условие ТО"`
	DeferIntervalDays    *int                     `json:"deferIntervalDays,omitempty" meta:"label:Интервал отложенной работы (дн)"`
	UrgentIntervalDays   *int                     `json:"urgentIntervalDays,omitempty" meta:"label:Интервал срочной работы (дн)"`
	SendHour             *int                     `json:"sendHour,omitempty" meta:"label:Час отправки"`
	Channel              reminder.Channel         `json:"channel,omitempty" meta:"label:Канал"`
	DeliveryMode         reminder.DeliveryMode    `json:"deliveryMode,omitempty" meta:"label:Способ доставки"`
	EmailAccountID       *id.ID                   `json:"emailAccountId,omitempty" meta:"type:id,label:Почтовый аккаунт"`
	AllowFallbackChannel *bool                    `json:"allowFallbackChannel,omitempty" meta:"label:Резервный канал"`
	FallbackChannel      reminder.Channel         `json:"fallbackChannel,omitempty" meta:"label:Запасной канал"`
	MaxAttempts          *int                     `json:"maxAttempts,omitempty" meta:"label:Попыток контакта"`
	RepeatEveryDays      *int                     `json:"repeatEveryDays,omitempty" meta:"label:Повтор (дн)"`
	MaxTransportRetries  *int                     `json:"maxTransportRetries,omitempty" meta:"label:Повторы транспорта"`
	StopOnBooked         *bool                    `json:"stopOnBooked,omitempty" meta:"label:Прекращать при записи"`
	ResponsibleMode      reminder.ResponsibleMode `json:"responsibleMode,omitempty" meta:"label:Режим ответственного"`
	ResponsibleUserID    *id.ID                   `json:"responsibleUserId,omitempty" meta:"type:id,label:Пользователь"`
	SubjectTemplate      string                   `json:"subjectTemplate,omitempty" meta:"label:Шаблон темы" binding:"omitempty,max=1000"`
	BodyTemplate         string                   `json:"bodyTemplate,omitempty" meta:"label:Шаблон текста" binding:"omitempty,max=8000"`

	// Task action params.
	TaskID     *id.ID `json:"taskId,omitempty" meta:"type:id,label:Задача"`
	Resolution string `json:"resolution,omitempty" meta:"label:Решение сверки" binding:"omitempty,max=40"`
	Note       string `json:"note,omitempty" meta:"label:Комментарий" binding:"omitempty,max=500"`

	// Recommendation follow-up / ТО completion params.
	RemindOn           *types.Date `json:"remindOn,omitempty" meta:"label:Напомнить с даты"`
	CompletedMileageKm *int        `json:"completedMileageKm,omitempty" meta:"label:Пробег прохождения ТО (км)"`
	NextServiceDate    *types.Date `json:"nextServiceDate,omitempty" meta:"label:Новая дата ТО"`
	NextServiceMileage *int        `json:"nextServiceMileage,omitempty" meta:"label:Новый пробег ТО (км)"`
	NextServiceNote    string      `json:"nextServiceNote,omitempty" meta:"label:Примечание к ТО" binding:"omitempty,max=500"`
}

type reminderRuleView struct {
	reminder.Rule
	Organization        string `json:"organization,omitempty"`
	ResponsibleEmployee string `json:"responsibleEmployee,omitempty"`
	EmailAccountName    string `json:"emailAccountName,omitempty"`
}

type reminderTaskView struct {
	ID                    id.ID                 `json:"id"`
	RuleID                id.ID                 `json:"ruleId"`
	RuleName              string                `json:"ruleName,omitempty"`
	RuleVersion           int                   `json:"ruleVersion"`
	OrganizationID        id.ID                 `json:"organizationId"`
	Organization          string                `json:"organization,omitempty"`
	Kind                  reminder.Kind         `json:"kind"`
	KindLabel             string                `json:"kindLabel"`
	BasisType             reminder.BasisType    `json:"basisType"`
	BasisID               id.ID                 `json:"basisId"`
	BasisURL              string                `json:"basisUrl,omitempty"`
	TriggerReason         string                `json:"triggerReason"`
	CustomerID            *id.ID                `json:"customerId,omitempty"`
	Customer              string                `json:"customer,omitempty"`
	DossierURL            string                `json:"dossierUrl,omitempty"`
	VehicleID             *id.ID                `json:"vehicleId,omitempty"`
	Vehicle               string                `json:"vehicle,omitempty"`
	ResponsibleEmployeeID *id.ID                `json:"responsibleEmployeeId,omitempty"`
	ResponsibleEmployee   string                `json:"responsibleEmployee,omitempty"`
	Channel               reminder.Channel      `json:"channel"`
	ChannelLabel          string                `json:"channelLabel"`
	DeliveryMode          reminder.DeliveryMode `json:"deliveryMode"`
	ScheduledFor          time.Time             `json:"scheduledFor"`
	Overdue               bool                  `json:"overdue"`
	Status                reminder.TaskStatus   `json:"status"`
	StatusLabel           string                `json:"statusLabel"`
	ReasonCode            string                `json:"reasonCode,omitempty"`
	ReasonMessage         string                `json:"reasonMessage,omitempty"`
	NextStep              string                `json:"nextStep,omitempty"`
	RecipientMask         string                `json:"recipientMask,omitempty"`
	SnapshotSummary       string                `json:"snapshotSummary,omitempty"`
	AttemptNo             int                   `json:"attemptNo"`
	TransportRetries      int                   `json:"transportRetries"`
	DispatchedAt          *time.Time            `json:"dispatchedAt,omitempty"`
	SentAt                *time.Time            `json:"sentAt,omitempty"`
	ResolvedAt            *time.Time            `json:"resolvedAt,omitempty"`
	Version               int                   `json:"version"`
}

type reminderAttemptView struct {
	reminder.Attempt
	Organization string `json:"organization,omitempty"`
	Actor        string `json:"actor,omitempty"`
	TaskSummary  string `json:"taskSummary,omitempty"`
}

type ruleTestPreview struct {
	RuleID           *id.ID                   `json:"ruleId,omitempty"`
	Kind             reminder.Kind            `json:"kind"`
	WouldSchedule    bool                     `json:"wouldSchedule"`
	ScheduledFor     *time.Time               `json:"scheduledFor,omitempty"`
	ScheduledLocal   string                   `json:"scheduledLocal,omitempty"`
	TimeZone         string                   `json:"timeZone"`
	TriggerReason    string                   `json:"triggerReason,omitempty"`
	SkipCode         string                   `json:"skipCode,omitempty"`
	SkipMessage      string                   `json:"skipMessage,omitempty"`
	EffectiveChannel reminder.Channel         `json:"effectiveChannel"`
	DeliveryMode     reminder.DeliveryMode    `json:"deliveryMode"`
	ConsentStatus    string                   `json:"consentStatus"`
	ConsentMessage   string                   `json:"consentMessage,omitempty"`
	RecipientMask    string                   `json:"recipientMask,omitempty"`
	TransportReady   bool                     `json:"transportReady"`
	TransportMessage string                   `json:"transportMessage,omitempty"`
	Subject          string                   `json:"subject"`
	Body             string                   `json:"body"`
	BasisLabel       string                   `json:"basisLabel"`
	ExternalSent     bool                     `json:"externalSent"` // always false in preview!
}

type reminderReceipt struct {
	ID      id.ID `json:"id"`
	Version int   `json:"version,omitempty"`
}

type remindersService struct {
	engine   *ReminderEngine
	vehicles *registry.AutoCatalog[vehicle.Vehicle, *vehicle.Vehicle]
}

func registerReminders(reg *registry.Registry, vehicles *registry.AutoCatalog[vehicle.Vehicle, *vehicle.Vehicle], engine *ReminderEngine) {
	registerChoices(reminder.Kinds)
	registerChoices(reminder.Channels)
	registerChoices(reminder.DeliveryModes)
	registerChoices(reminder.TriggerModes)
	registerChoices(reminder.ResponsibleModes)
	registerChoices(reminder.TaskStatuses)

	registry.ProcessingPolicy[reminder.Rule](reg, reminder.RulePolicyKey, "Правило напоминания сервиса", ServiceReminders)
	registry.ProcessingPolicy[reminder.Task](reg, reminder.TaskPolicyKey, "Задача напоминания сервиса", ServiceReminders)

	svc := &remindersService{engine: engine, vehicles: vehicles}
	reg.RegisterProcessing(registry.Processing[reminderParams]{
		Key:         ServiceReminders,
		Label:       "Напоминания сервиса",
		Subsystem:   "Продажи",
		Option:      AutoService.Key(),
		Description: "Настройка правил, проверка без внешней отправки, очередь предстоящих и просроченных напоминаний о визите, ТО и отложенных работах и журнал доставки.",
		Commands: []processing.Command[reminderParams]{
			{Key: "overview", Label: "Сводка очереди", Preview: svc.overview},
			{Key: "tasks", Label: "Список напоминаний", Preview: svc.tasks},
			{Key: "attempts", Label: "Журнал доставки", Preview: svc.attempts},
			{Key: "rules", Label: "Правила напоминаний", Preview: svc.rules},
			{Key: "email_accounts", Label: "Почтовые аккаунты", Preview: svc.emailAccounts},
			{Key: "test_rule", Label: "Проверить правило на примере", Preview: svc.testRule},
			{Key: "save_rule", Label: "Сохранить правило", Restricted: true, Run: svc.saveRule, Recheck: svc.recheckRule},
			{Key: "sync", Label: "Обновить очередь", Restricted: true, Run: svc.syncQueue},
			{Key: "complete", Label: "Отметить обработанным", Restricted: true, Run: svc.completeTask, Recheck: svc.recheckTask},
			{Key: "cancel", Label: "Отменить напоминание", Restricted: true, Run: svc.cancelTask, Recheck: svc.recheckTask},
			{Key: "retry", Label: "Повторить отправку", Restricted: true, Run: svc.retryTask, Recheck: svc.recheckTask},
			{Key: "resolve_unknown", Label: "Завершить сверку отправки", Restricted: true, Run: svc.resolveUnknown, Recheck: svc.recheckTask},
			{Key: "set_recommendation_remind", Label: "Задать дату напоминания по рекомендации", Restricted: true, Run: svc.setRecommendationRemind},
			{Key: "complete_service", Label: "Подтвердить прохождение ТО", Restricted: true, Run: svc.completeService},
		},
	})
}

func (s *remindersService) requireAutoService(ctx context.Context) error {
	on, _, err := s.engine.optionsState(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Функциональная опция «Автосервис» отключена")
	}
	return nil
}

func (s *remindersService) allowedOrgFilter(ctx context.Context, requested *id.ID) ([]id.ID, *id.ID, error) {
	scope := security.GetDataScope(ctx)
	if err := scope.CheckGranted(); err != nil {
		return nil, nil, err
	}
	if requested != nil && !id.IsNil(*requested) {
		if !scope.CanAccessRecord(reminder.TaskPolicyKey, map[string]string{"organization": requested.String()}) {
			return nil, nil, apperror.NewForbidden("Нет доступа к выбранной организации")
		}
		return []id.ID{*requested}, requested, nil
	}
	if scope.IsAdmin {
		return nil, nil, nil
	}
	dims := scope.EffectiveDimensions(reminder.TaskPolicyKey)
	rawOrgs, restricted := dims["organization"]
	if !restricted {
		return nil, nil, nil
	}
	ids := make([]id.ID, 0, len(rawOrgs))
	for _, raw := range rawOrgs {
		if u, err := id.Parse(raw); err == nil && !id.IsNil(u) {
			ids = append(ids, u)
		}
	}
	return ids, nil, nil
}

func (s *remindersService) checkPolicyRecord(ctx context.Context, policyKey string, row interface{ GetRLSDimensions() map[string]string }, action string) error {
	if err := security.CheckRLSAccess(ctx, policyKey, row); err != nil {
		return apperror.NewForbidden("Нет доступа к записи напоминания")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Нет контекста прав чтения")
	}
	if len(security.GetApplicableRules(ctx, policyKey, "read")) > 0 && reads.PolicyEngine() != nil {
		if err := security.CheckCELPolicy(ctx, reads.PolicyEngine(), policyKey, "read", row); err != nil {
			return apperror.NewForbidden("Нет доступа к записи напоминания")
		}
	}
	if action != "read" {
		if err := security.GetDataScope(ctx).CanMutate(); err != nil {
			return err
		}
		if len(security.GetApplicableRules(ctx, policyKey, action)) > 0 && reads.PolicyEngine() != nil {
			if err := security.CheckCELPolicy(ctx, reads.PolicyEngine(), policyKey, action, row); err != nil {
				return apperror.NewForbidden("Нет права изменять эту запись напоминания")
			}
		}
	}
	return nil
}

func (s *remindersService) recheckRule(ctx context.Context, _ reminderParams, result processing.Result) error {
	var rec reminderReceipt
	if err := json.Unmarshal(result.Data, &rec); err != nil {
		return err
	}
	rule, err := reminder_repo.GetRule(ctx, rec.ID)
	if err != nil {
		return err
	}
	return s.checkPolicyRecord(ctx, reminder.RulePolicyKey, *rule, "read")
}

func (s *remindersService) recheckTask(ctx context.Context, _ reminderParams, result processing.Result) error {
	var rec reminderReceipt
	if err := json.Unmarshal(result.Data, &rec); err != nil {
		return err
	}
	task, err := reminder_repo.GetTask(ctx, rec.ID)
	if err != nil {
		return err
	}
	return s.checkPolicyRecord(ctx, reminder.TaskPolicyKey, *task, "read")
}

func (s *remindersService) overview(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	orgIDs, _, err := s.allowedOrgFilter(ctx, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	counts, err := reminder_repo.TaskSummaryCounts(ctx, orgIDs, s.engine.now())
	if err != nil {
		return processing.Result{}, err
	}
	_, schedOn, err := s.engine.optionsState(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Сводка напоминаний", struct {
		Counts              reminder_repo.SummaryCounts `json:"counts"`
		SchedulingEnabled   bool                        `json:"schedulingEnabled"`
		ExternalEmailOnly   bool                        `json:"externalEmailOnly"`
	}{
		Counts:            counts,
		SchedulingEnabled: schedOn,
		ExternalEmailOnly: true,
	})
}

func (s *remindersService) tasks(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	allowedOrgs, reqOrg, err := s.allowedOrgFilter(ctx, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	var basisType reminder.BasisType
	var basisID *id.ID
	switch {
	case p.BookingID != nil:
		basisType, basisID = reminder.BasisBooking, p.BookingID
	case p.RecommendationID != nil:
		basisType, basisID = reminder.BasisRecommendation, p.RecommendationID
	}
	items, _, err := reminder_repo.ListTasks(ctx, reminder_repo.TaskFilter{
		OrganizationID:        reqOrg,
		Kind:                  p.Kind,
		Status:                p.Status,
		CustomerID:            p.CustomerID,
		VehicleID:             p.VehicleID,
		BasisType:             basisType,
		BasisID:               basisID,
		ResponsibleEmployeeID: p.ResponsibleEmployeeID,
		From:                  p.From,
		To:                    p.To,
		OverdueOnly:           p.OverdueOnly,
		Now:                   s.engine.now(),
		Limit:                 p.Limit,
		Offset:                p.Offset,
	})
	if err != nil {
		return processing.Result{}, err
	}

	reads, _ := readaccess.FromContext(ctx)
	now := s.engine.now()
	rulesList, _ := reminder_repo.ListRules(ctx, reqOrg, nil)
	ruleNames := make(map[id.ID]string, len(rulesList))
	for _, r := range rulesList {
		ruleNames[r.ID] = r.Name
	}

	orgIDs := make([]id.ID, 0, len(items))
	custIDs := make([]id.ID, 0, len(items))
	vehIDs := make([]id.ID, 0, len(items))
	empIDs := make([]id.ID, 0, len(items))
	filtered := make([]reminder.Task, 0, len(items))
	for _, t := range items {
		if allowedOrgs != nil && !slices.Contains(allowedOrgs, t.OrganizationID) {
			continue
		}
		if err := s.checkPolicyRecord(ctx, reminder.TaskPolicyKey, t, "read"); err != nil {
			continue
		}
		filtered = append(filtered, t)
		orgIDs = append(orgIDs, t.OrganizationID)
		if t.CustomerID != nil {
			custIDs = append(custIDs, *t.CustomerID)
		}
		if t.VehicleID != nil {
			vehIDs = append(vehIDs, *t.VehicleID)
		}
		if t.ResponsibleEmployeeID != nil {
			empIDs = append(empIDs, *t.ResponsibleEmployeeID)
		}
	}

	orgNames, _ := readableNames(ctx, reads, "organization", orgIDs)
	custNames, _ := readableNames(ctx, reads, "counterparty", custIDs)
	vehNames, _ := readableNames(ctx, reads, "vehicle", vehIDs)
	empNames, _ := readableNames(ctx, reads, "employee", empIDs)

	canSeeMask := canReadReminderContactMask(ctx)
	views := make([]reminderTaskView, 0, len(filtered))
	for _, t := range filtered {
		overdue := (t.Status == reminder.StatusScheduled || t.Status == reminder.StatusRetryScheduled || t.Status == reminder.StatusTaskCreated) && t.ScheduledFor.Before(now)
		v := reminderTaskView{
			ID:                    t.ID,
			RuleID:                t.RuleID,
			RuleName:              ruleNames[t.RuleID],
			RuleVersion:           t.RuleVersion,
			OrganizationID:        t.OrganizationID,
			Organization:          orgNames[t.OrganizationID],
			Kind:                  t.Kind,
			KindLabel:             reminder.Kinds.Label(t.Kind),
			BasisType:             t.BasisType,
			BasisID:               t.BasisID,
			BasisURL:              basisLinkForTask(t),
			TriggerReason:         t.TriggerReason,
			CustomerID:            t.CustomerID,
			VehicleID:             t.VehicleID,
			ResponsibleEmployeeID: t.ResponsibleEmployeeID,
			Channel:               t.Channel,
			ChannelLabel:          reminder.Channels.Label(t.Channel),
			DeliveryMode:          t.DeliveryMode,
			ScheduledFor:          t.ScheduledFor,
			Overdue:               overdue,
			Status:                t.Status,
			StatusLabel:           reminder.TaskStatuses.Label(t.Status),
			ReasonCode:            t.ReasonCode,
			ReasonMessage:         t.ReasonMessage,
			NextStep:              nextStepForTask(t),
			SnapshotSummary:       t.SnapshotSummary,
			AttemptNo:             t.AttemptNo,
			TransportRetries:      t.TransportRetries,
			DispatchedAt:          t.DispatchedAt,
			SentAt:                t.SentAt,
			ResolvedAt:            t.ResolvedAt,
			Version:               t.Version,
		}
		if canSeeMask {
			v.RecipientMask = t.RecipientMask
		}
		if t.CustomerID != nil {
			v.Customer = custNames[*t.CustomerID]
			v.DossierURL = "/processings/client_dossier?customer=" + t.CustomerID.String()
		}
		if t.VehicleID != nil {
			v.Vehicle = vehNames[*t.VehicleID]
			if v.DossierURL == "" {
				v.DossierURL = "/processings/client_dossier?vehicle=" + t.VehicleID.String()
			}
		}
		if t.ResponsibleEmployeeID != nil {
			v.ResponsibleEmployee = empNames[*t.ResponsibleEmployeeID]
		}
		views = append(views, v)
	}
	return processing.Output("Очередь напоминаний", struct {
		Rows  []reminderTaskView `json:"rows"`
		Total int                `json:"total"`
	}{Rows: views, Total: len(views)})
}

func (s *remindersService) attempts(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	allowedOrgs, reqOrg, err := s.allowedOrgFilter(ctx, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	items, _, err := reminder_repo.ListAttempts(ctx, reminder_repo.AttemptFilter{
		OrganizationID: reqOrg,
		TaskID:         p.TaskID,
		Status:         p.AttemptStatus,
		Limit:          p.Limit,
		Offset:         p.Offset,
	})
	if err != nil {
		return processing.Result{}, err
	}
	reads, _ := readaccess.FromContext(ctx)
	orgIDs := make([]id.ID, 0, len(items))
	actorIDs := make([]id.ID, 0, len(items))
	filtered := make([]reminder.Attempt, 0, len(items))
	for _, a := range items {
		if allowedOrgs != nil && !slices.Contains(allowedOrgs, a.OrganizationID) {
			continue
		}
		filtered = append(filtered, a)
		orgIDs = append(orgIDs, a.OrganizationID)
		if a.ActorID != nil {
			actorIDs = append(actorIDs, *a.ActorID)
		}
	}
	orgNames, _ := readableNames(ctx, reads, "organization", orgIDs)
	userCards, _ := postgres.UserCards(ctx, actorIDs)
	canSeeMask := canReadReminderContactMask(ctx)
	views := make([]reminderAttemptView, 0, len(filtered))
	for _, a := range filtered {
		if !canSeeMask {
			a.RecipientMask = ""
		}
		v := reminderAttemptView{
			Attempt:      a,
			Organization: orgNames[a.OrganizationID],
		}
		if a.ActorID != nil {
			v.Actor = userCards[*a.ActorID].DisplayName
		}
		if task, err := reminder_repo.GetTask(ctx, a.TaskID); err == nil && task != nil {
			v.TaskSummary = task.SnapshotSummary
		}
		views = append(views, v)
	}
	return processing.Output("Журнал доставки", struct {
		Rows  []reminderAttemptView `json:"rows"`
		Total int                   `json:"total"`
	}{Rows: views, Total: len(views)})
}

func (s *remindersService) rules(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	allowedOrgs, reqOrg, err := s.allowedOrgFilter(ctx, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	var kindPtr *reminder.Kind
	if p.Kind != "" {
		k := p.Kind
		kindPtr = &k
	}
	items, err := reminder_repo.ListRules(ctx, reqOrg, kindPtr)
	if err != nil {
		return processing.Result{}, err
	}
	reads, _ := readaccess.FromContext(ctx)
	orgIDs := make([]id.ID, 0, len(items))
	empIDs := make([]id.ID, 0, len(items))
	filtered := make([]reminder.Rule, 0, len(items))
	for _, r := range items {
		if allowedOrgs != nil && !slices.Contains(allowedOrgs, r.OrganizationID) {
			continue
		}
		if err := s.checkPolicyRecord(ctx, reminder.RulePolicyKey, r, "read"); err != nil {
			continue
		}
		filtered = append(filtered, r)
		orgIDs = append(orgIDs, r.OrganizationID)
		if r.ResponsibleEmployeeID != nil {
			empIDs = append(empIDs, *r.ResponsibleEmployeeID)
		}
	}
	orgNames, _ := readableNames(ctx, reads, "organization", orgIDs)
	empNames, _ := readableNames(ctx, reads, "employee", empIDs)
	emailAccs, _ := messaging.ListEmailAccounts(ctx)
	accNames := make(map[id.ID]string, len(emailAccs))
	for _, a := range emailAccs {
		accNames[a.ID] = a.Name
	}
	views := make([]reminderRuleView, 0, len(filtered))
	for _, r := range filtered {
		v := reminderRuleView{
			Rule:         r,
			Organization: orgNames[r.OrganizationID],
		}
		if r.ResponsibleEmployeeID != nil {
			v.ResponsibleEmployee = empNames[*r.ResponsibleEmployeeID]
		}
		if r.EmailAccountID != nil {
			v.EmailAccountName = accNames[*r.EmailAccountID]
		}
		views = append(views, v)
	}
	return processing.Output("Правила напоминаний", struct {
		Rows []reminderRuleView `json:"rows"`
	}{Rows: views})
}

func (s *remindersService) emailAccounts(ctx context.Context, _ reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	u := appctx.GetUser(ctx)
	if u == nil || (!u.IsAdmin && !slices.Contains(u.Permissions, "processing:"+ServiceReminders+":save_rule") && !slices.Contains(u.Permissions, "processing:"+ServiceReminders+":run")) {
		return processing.Result{}, apperror.NewForbidden("Нет права просмотра почтовых аккаунтов")
	}
	accounts, err := messaging.ListEmailAccounts(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Почтовые аккаунты", struct {
		Rows []messaging.EmailAccount `json:"rows"`
	}{Rows: accounts})
}

func (s *remindersService) saveRule(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	var (
		rule  reminder.Rule
		isNew bool
	)
	if p.RuleID == nil || id.IsNil(*p.RuleID) {
		isNew = true
		if p.OrganizationID == nil || id.IsNil(*p.OrganizationID) {
			return processing.Result{}, apperror.NewValidation("Выберите организацию").WithDetail("field", "organizationId")
		}
		rule = reminder.Rule{
			ID:                  id.New(),
			OrganizationID:      *p.OrganizationID,
			Kind:                p.Kind,
			Enabled:             true,
			LeadHours:           24,
			LeadDays:            14,
			LeadMileageKm:       500,
			TriggerMode:         reminder.TriggerEither,
			DeferIntervalDays:   30,
			UrgentIntervalDays:  7,
			SendHour:            10,
			Channel:             reminder.ChannelEmail,
			DeliveryMode:        reminder.DeliveryInternalTask,
			MaxAttempts:         1,
			RepeatEveryDays:     7,
			MaxTransportRetries: 3,
			StopOnBooked:        true,
			ResponsibleMode:     reminder.ResponsibleDocumentAdvisor,
		}
	} else {
		existing, err := reminder_repo.GetRule(ctx, *p.RuleID)
		if err != nil {
			return processing.Result{}, err
		}
		if err := s.checkPolicyRecord(ctx, reminder.RulePolicyKey, *existing, "update"); err != nil {
			return processing.Result{}, err
		}
		if p.Version != existing.Version {
			return processing.Result{}, apperror.NewConcurrentModification("Правило напоминания", existing.ID)
		}
		rule = *existing
	}

	// Apply provided fields.
	if p.Name != "" {
		rule.Name = p.Name
	}
	if p.Enabled != nil {
		rule.Enabled = *p.Enabled
	}
	rule.TimeZone = p.TimeZone
	if p.LeadHours != nil {
		rule.LeadHours = *p.LeadHours
	}
	if p.MinLeadMinutes != nil {
		rule.MinLeadMinutes = *p.MinLeadMinutes
	}
	if p.LeadDays != nil {
		rule.LeadDays = *p.LeadDays
	}
	if p.LeadMileageKm != nil {
		rule.LeadMileageKm = *p.LeadMileageKm
	}
	if p.TriggerMode != "" {
		rule.TriggerMode = p.TriggerMode
	}
	if p.DeferIntervalDays != nil {
		rule.DeferIntervalDays = *p.DeferIntervalDays
	}
	if p.UrgentIntervalDays != nil {
		rule.UrgentIntervalDays = *p.UrgentIntervalDays
	}
	if p.SendHour != nil {
		rule.SendHour = *p.SendHour
	}
	if p.Channel != "" {
		rule.Channel = p.Channel
	}
	if p.DeliveryMode != "" {
		rule.DeliveryMode = p.DeliveryMode
	}
	if p.EmailAccountID != nil {
		if id.IsNil(*p.EmailAccountID) {
			rule.EmailAccountID = nil
		} else {
			accID := *p.EmailAccountID
			rule.EmailAccountID = &accID
		}
	}
	if p.AllowFallbackChannel != nil {
		rule.AllowFallbackChannel = *p.AllowFallbackChannel
	}
	if p.FallbackChannel != "" {
		rule.FallbackChannel = p.FallbackChannel
	}
	if p.MaxAttempts != nil {
		rule.MaxAttempts = *p.MaxAttempts
	}
	if p.RepeatEveryDays != nil {
		rule.RepeatEveryDays = *p.RepeatEveryDays
	}
	if p.MaxTransportRetries != nil {
		rule.MaxTransportRetries = *p.MaxTransportRetries
	}
	if p.StopOnBooked != nil {
		rule.StopOnBooked = *p.StopOnBooked
	}
	if p.ResponsibleMode != "" {
		rule.ResponsibleMode = p.ResponsibleMode
	}
	if p.ResponsibleEmployeeID != nil {
		if id.IsNil(*p.ResponsibleEmployeeID) {
			rule.ResponsibleEmployeeID = nil
		} else {
			empID := *p.ResponsibleEmployeeID
			rule.ResponsibleEmployeeID = &empID
		}
	}
	if p.ResponsibleUserID != nil {
		if id.IsNil(*p.ResponsibleUserID) {
			rule.ResponsibleUserID = nil
		} else {
			uid := *p.ResponsibleUserID
			rule.ResponsibleUserID = &uid
		}
	}
	if p.SubjectTemplate != "" {
		rule.SubjectTemplate = p.SubjectTemplate
	}
	if p.BodyTemplate != "" {
		rule.BodyTemplate = p.BodyTemplate
	}

	if err := rule.NormalizeAndValidate(ctx); err != nil {
		return processing.Result{}, err
	}
	op := "update"
	if isNew {
		op = "create"
	}
	if err := s.checkPolicyRecord(ctx, reminder.RulePolicyKey, rule, op); err != nil {
		return processing.Result{}, err
	}

	// Verify referenced organization / employee / email account.
	refs := references{}
	refs.add("organization", &rule.OrganizationID)
	refs.add("employee", rule.ResponsibleEmployeeID)
	if err := refs.check(ctx, "Выберите доступную организацию и сотрудника"); err != nil {
		return processing.Result{}, err
	}
	if rule.EmailAccountID != nil {
		if _, err := messaging.GetEmailAccount(ctx, *rule.EmailAccountID); err != nil {
			return processing.Result{}, err
		}
	}

	actor := parseUserID(appctx.GetUserID(ctx))
	if isNew {
		rule.CreatedBy = actor
	}
	rule.UpdatedBy = actor

	saved, err := reminder_repo.SaveRule(ctx, rule, isNew)
	if err != nil {
		return processing.Result{}, err
	}

	// Behavior on rule change (explicitly documented):
	// Already sent/completed tasks keep truthful history.
	// Pending (scheduled/retry_scheduled) tasks of this rule are cancelled if disabled,
	// or superseded and immediately re-planned if enabled.
	now := s.engine.now()
	if !saved.Enabled {
		if _, err := reminder_repo.CancelPendingForRule(ctx, saved.ID, reminder.StatusCancelled, "rule_disabled", "Правило напоминания отключено", now); err != nil {
			return processing.Result{}, err
		}
	} else if !isNew {
		if _, err := reminder_repo.CancelPendingForRule(ctx, saved.ID, reminder.StatusSuperseded, "rule_changed", "Правило напоминания изменено; задачи перепланированы", now); err != nil {
			return processing.Result{}, err
		}
	}

	if saved.Enabled {
		_, schedOn, err := s.engine.optionsState(ctx)
		if err != nil {
			return processing.Result{}, err
		}
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			loc = time.UTC
		}
		if _, err := s.engine.reconcileRule(ctx, *saved, schedOn, now, loc, reminder_repo.RuntimeState{}); err != nil {
			return processing.Result{}, err
		}
	}

	_ = postgres.NewEventLogRepo().Write(ctx, eventlog.Event{
		EventType:  "automotive.reminder_rule_saved",
		Category:   eventlog.CategoryData,
		Severity:   eventlog.SeverityInfo,
		Source:     Name,
		EntityType: reminder.RulePolicyKey,
		EntityID:   &saved.ID,
		UserID:     appctx.GetUserID(ctx),
		Message:    "Сохранено правило напоминания",
		Changes: map[string]any{
			"kind":         string(saved.Kind),
			"enabled":      saved.Enabled,
			"channel":      string(saved.Channel),
			"deliveryMode": string(saved.DeliveryMode),
			"version":      saved.Version,
		},
	})
	return processing.Output("Правило сохранено", reminderReceipt{ID: saved.ID, Version: saved.Version})
}

// testRule evaluates a rule on a real or synthetic example WITHOUT writing DB
// and WITHOUT sending any external message.
func (s *remindersService) testRule(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	var rule reminder.Rule
	if p.RuleID != nil && !id.IsNil(*p.RuleID) {
		existing, err := reminder_repo.GetRule(ctx, *p.RuleID)
		if err != nil {
			return processing.Result{}, err
		}
		if err := s.checkPolicyRecord(ctx, reminder.RulePolicyKey, *existing, "read"); err != nil {
			return processing.Result{}, err
		}
		rule = *existing
	} else {
		if p.OrganizationID == nil || id.IsNil(*p.OrganizationID) {
			return processing.Result{}, apperror.NewValidation("Выберите организацию или правило для проверки")
		}
		rule = reminder.Rule{
			OrganizationID:      *p.OrganizationID,
			Kind:                p.Kind,
			Name:                "Проверка правила",
			Enabled:             true,
			TimeZone:            p.TimeZone,
			LeadHours:           24,
			LeadDays:            14,
			LeadMileageKm:       500,
			TriggerMode:         reminder.TriggerEither,
			DeferIntervalDays:   30,
			UrgentIntervalDays:  7,
			SendHour:            10,
			Channel:             p.Channel,
			DeliveryMode:        p.DeliveryMode,
			EmailAccountID:      p.EmailAccountID,
			MaxAttempts:         1,
			MaxTransportRetries: 3,
			ResponsibleMode:     reminder.ResponsibleDocumentAdvisor,
			SubjectTemplate:     p.SubjectTemplate,
			BodyTemplate:        p.BodyTemplate,
		}
		if p.LeadHours != nil {
			rule.LeadHours = *p.LeadHours
		}
		if p.LeadDays != nil {
			rule.LeadDays = *p.LeadDays
		}
		if p.LeadMileageKm != nil {
			rule.LeadMileageKm = *p.LeadMileageKm
		}
		if p.TriggerMode != "" {
			rule.TriggerMode = p.TriggerMode
		}
		if p.DeferIntervalDays != nil {
			rule.DeferIntervalDays = *p.DeferIntervalDays
		}
		if p.UrgentIntervalDays != nil {
			rule.UrgentIntervalDays = *p.UrgentIntervalDays
		}
		if p.SendHour != nil {
			rule.SendHour = *p.SendHour
		}
		if p.Channel == "" {
			rule.Channel = reminder.ChannelEmail
		}
		if p.DeliveryMode == "" {
			rule.DeliveryMode = reminder.DeliveryInternalTask
		}
		if err := rule.NormalizeAndValidate(ctx); err != nil {
			return processing.Result{}, err
		}
	}

	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		loc = time.UTC
	}
	now := s.engine.now()
	rLoc := rule.ResolveLocation("", loc)
	tplData := reminder.TemplateData{
		Organization: reminder_repo.OrganizationName(ctx, rule.OrganizationID),
		TimeZone:     rLoc.String(),
	}
	var (
		dec        reminder.PlanDecision
		customerID *id.ID
		contactID  *id.ID
		basisLabel string
	)

	switch rule.Kind {
	case reminder.KindVisit:
		if p.BookingID != nil && !id.IsNil(*p.BookingID) {
			rec, err := reminder_repo.ReadVisitBasis(ctx, *p.BookingID)
			if err != nil {
				return processing.Result{}, err
			}
			if rec == nil || rec.OrganizationID != rule.OrganizationID {
				return processing.Result{}, apperror.NewNotFound("Запись на визит", p.BookingID.String())
			}
			rLoc = rule.ResolveLocation(rec.BookingTZ, loc)
			dec = reminder.EvaluateVisit(rule, rec.VisitBasis, now, loc, nil)
			localStart := rec.VisitStart.In(rLoc)
			tplData.ClientName = rec.ClientName
			tplData.Vehicle = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
			tplData.EventDate = localStart.Format("02.01.2006")
			tplData.EventTime = localStart.Format("15:04")
			tplData.TimeZone = rLoc.String()
			tplData.Subject = rec.Subject
			tplData.DocumentNumber = rec.Number
			customerID = rec.CustomerID
			contactID = rec.ContactID
			basisLabel = "Запись № " + rec.Number
		} else {
			sampleStart := now.In(rLoc).Add(48 * time.Hour)
			dec = reminder.EvaluateVisit(rule, reminder.VisitBasis{
				BookingID: id.New(), Version: 1, Posted: true, Status: "confirmed",
				VisitStart: sampleStart, BookingTZ: rLoc.String(), OrganizationID: rule.OrganizationID,
			}, now, loc, nil)
			tplData.ClientName = "Пример клиента"
			tplData.Vehicle = "Toyota Camry (А123ВС77)"
			tplData.EventDate = sampleStart.Format("02.01.2006")
			tplData.EventTime = sampleStart.Format("15:04")
			tplData.Subject = "Плановое обслуживание"
			basisLabel = "Синтетический пример записи (через 48 ч)"
		}

	case reminder.KindNextService:
		if p.VehicleID != nil && !id.IsNil(*p.VehicleID) {
			rec, err := reminder_repo.ReadNextServiceBasis(ctx, *p.VehicleID, &rule.OrganizationID)
			if err != nil {
				return processing.Result{}, err
			}
			if rec == nil {
				return processing.Result{}, apperror.NewNotFound("Автомобиль", p.VehicleID.String())
			}
			dec = reminder.EvaluateNextService(rule, rec.NextServiceBasis, now, loc, nil)
			tplData.ClientName = rec.ClientName
			tplData.Vehicle = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
			if rec.NextServiceDate != nil && !rec.NextServiceDate.IsZero() {
				tplData.TargetDate = rec.NextServiceDate.Format("02.01.2006")
			}
			tplData.TargetMileageKm = rec.NextServiceMileage
			if rec.ActualMileageKm != nil {
				tplData.CurrentMileage = strconv.Itoa(*rec.ActualMileageKm) + " км"
			}
			tplData.Note = rec.NextServiceNote
			customerID = rec.ProprietorID
			basisLabel = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
		} else {
			d := types.DateOf(now, rLoc).AddDays(rule.LeadDays)
			km := 59600
			dec = reminder.EvaluateNextService(rule, reminder.NextServiceBasis{
				VehicleID: id.New(), NextServiceDate: &d, NextServiceMileage: 60000, ActualMileageKm: &km,
			}, now, loc, nil)
			tplData.ClientName = "Пример клиента"
			tplData.Vehicle = "Toyota Camry (А123ВС77)"
			tplData.TargetDate = d.Format("02.01.2006")
			tplData.TargetMileageKm = 60000
			tplData.CurrentMileage = "59600 км"
			tplData.Note = "ТО-60000"
			basisLabel = "Синтетический пример ТО (дата + пробег)"
		}

	case reminder.KindDeferredWork:
		if p.RecommendationID != nil && !id.IsNil(*p.RecommendationID) {
			rec, err := reminder_repo.ReadDeferredWorkBasis(ctx, *p.RecommendationID, &rule.OrganizationID)
			if err != nil {
				return processing.Result{}, err
			}
			if rec == nil {
				return processing.Result{}, apperror.NewNotFound("Рекомендация", p.RecommendationID.String())
			}
			dec = reminder.EvaluateDeferredWork(rule, rec.DeferredWorkBasis, now, loc, nil)
			tplData.ClientName = rec.ClientName
			tplData.Vehicle = formatVehicleLabel(rec.VehicleName, rec.VehiclePlate)
			tplData.WorkDescription = rec.WorkDescription
			if rem := rec.RemainingQuantity(); rem > 0 {
				tplData.RemainingText = rem.String()
			}
			customerID = rec.ProprietorID
			basisLabel = rec.WorkDescription
		} else {
			since := types.DateOf(now, rLoc).AddDays(-rule.DeferIntervalDays)
			dec = reminder.EvaluateDeferredWork(rule, reminder.DeferredWorkBasis{
				RecommendationID: id.New(), State: "actual",
				Quantity: types.NewQuantityFromInt64Scaled(2 * types.QuantityScale),
				DoneQuantity: types.NewQuantityFromInt64Scaled(1 * types.QuantityScale),
				Since: since,
			}, now, loc, nil)
			tplData.ClientName = "Пример клиента"
			tplData.Vehicle = "Toyota Camry (А123ВС77)"
			tplData.WorkDescription = "Замена передних тормозных дисков"
			tplData.RemainingText = "1"
			basisLabel = "Синтетический пример отложенной работы (остаток 1 из 2)"
		}
	}

	rendered, err := reminder.RenderMessage(rule.SubjectTemplate, rule.BodyTemplate, tplData)
	if err != nil {
		return processing.Result{}, apperror.NewValidation("Ошибка шаблона: " + err.Error())
	}

	out := ruleTestPreview{
		Kind:             rule.Kind,
		WouldSchedule:    dec.ShouldSchedule,
		TimeZone:         rLoc.String(),
		TriggerReason:    dec.TriggerReason,
		SkipCode:         dec.SkipCode,
		SkipMessage:      dec.SkipMessage,
		EffectiveChannel: rule.Channel,
		DeliveryMode:     rule.DeliveryMode,
		ConsentStatus:    "not_required",
		Subject:          rendered.Subject,
		Body:             rendered.Body,
		BasisLabel:       basisLabel,
		ExternalSent:     false,
	}
	if !id.IsNil(rule.ID) {
		rid := rule.ID
		out.RuleID = &rid
	}
	if dec.ShouldSchedule {
		sched := dec.ScheduledFor
		out.ScheduledFor = &sched
		out.ScheduledLocal = sched.In(rLoc).Format("02.01.2006 15:04")
	}

	// Check consent using the user's real contact permissions (never leaks address if forbidden!).
	if rule.Channel != reminder.ChannelInternal {
		if customerID == nil {
			out.ConsentStatus = "no_client"
			out.ConsentMessage = "Нет привязанной карточки клиента (синтетический пример или запись без карточки)"
		} else {
			chRes, err := trade.EvaluateContactChannel(ctx, rule.OrganizationID, *customerID, contactID, string(rule.Channel))
			if err != nil {
				return processing.Result{}, err
			}
			out.ConsentStatus = string(chRes.Status)
			out.ConsentMessage = chRes.ReasonMessage
			if canReadReminderContactMask(ctx) {
				out.RecipientMask = chRes.MaskedAddress
			}
		}
	}

	if rule.UsesClientEmail() {
		if rule.EmailAccountID == nil {
			out.TransportReady = false
			out.TransportMessage = "Почтовый аккаунт не выбран"
		} else if acc, err := messaging.GetEmailAccount(ctx, *rule.EmailAccountID); err != nil {
			out.TransportReady = false
			out.TransportMessage = "Почтовый аккаунт не найден"
		} else if !acc.IsActive {
			out.TransportReady = false
			out.TransportMessage = "Почтовый аккаунт отключён"
		} else {
			out.TransportReady = true
			out.TransportMessage = "Почтовый аккаунт активен: " + acc.Name
		}
	} else {
		out.TransportReady = true
		if rule.Channel == reminder.ChannelSMS || rule.Channel == reminder.ChannelPhone {
			out.TransportMessage = "Внутренняя задача сотруднику (внешний транспорт SMS/телефонии относится к I03)"
		} else {
			out.TransportMessage = "Внутреннее уведомление сотруднику"
		}
	}
	return processing.Output("Проверка правила (без внешней отправки)", out)
}

func (s *remindersService) syncQueue(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	_, reqOrg, err := s.allowedOrgFilter(ctx, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	// Run inside current transaction (synchronous processing command).
	now := s.engine.now()
	_, schedOn, err := s.engine.optionsState(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	rt, err := reminder_repo.SyncRuntimeOptions(ctx, true, schedOn, now)
	if err != nil {
		return processing.Result{}, err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		loc = time.UTC
	}
	rules, err := reminder_repo.ListEnabledRules(ctx, reqOrg, nil)
	if err != nil {
		return processing.Result{}, err
	}
	checked := 0
	for _, r := range rules {
		if err := s.checkPolicyRecord(ctx, reminder.RulePolicyKey, r, "read"); err != nil {
			continue
		}
		if err := reminder_repo.LockRule(ctx, r.ID); err != nil {
			return processing.Result{}, err
		}
		n, err := s.engine.reconcileRule(ctx, r, schedOn, now, loc, rt)
		if err != nil {
			return processing.Result{}, err
		}
		checked += n
	}
	return processing.Output("Очередь напоминаний обновлена", struct {
		Checked int `json:"checked"`
	}{Checked: checked})
}

func (s *remindersService) completeTask(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.TaskID == nil || id.IsNil(*p.TaskID) {
		return processing.Result{}, apperror.NewValidation("Укажите задачу напоминания")
	}
	task, err := reminder_repo.GetTask(ctx, *p.TaskID)
	if err != nil {
		return processing.Result{}, err
	}
	if err := s.checkPolicyRecord(ctx, reminder.TaskPolicyKey, *task, "update"); err != nil {
		return processing.Result{}, err
	}
	// Never allow "complete" to imply bypassing a consent block; allow marking reviewed/closed.
	msg := strings.TrimSpace(p.Note)
	if msg == "" {
		msg = "Обработано сотрудником"
	}
	updated, err := reminder_repo.ResolveTaskManually(
		ctx, task.ID, p.Version,
		[]reminder.TaskStatus{reminder.StatusScheduled, reminder.StatusRetryScheduled, reminder.StatusTaskCreated, reminder.StatusFailed, reminder.StatusBlockedNoClient, reminder.StatusBlockedNoChannel, reminder.StatusBlockedTransport},
		reminder.StatusCompleted, "manual_completed", msg, nil, parseUserID(appctx.GetUserID(ctx)), s.engine.now(),
	)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Напоминание отмечено обработанным", reminderReceipt{ID: updated.ID, Version: updated.Version})
}

func (s *remindersService) cancelTask(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.TaskID == nil || id.IsNil(*p.TaskID) {
		return processing.Result{}, apperror.NewValidation("Укажите задачу напоминания")
	}
	task, err := reminder_repo.GetTask(ctx, *p.TaskID)
	if err != nil {
		return processing.Result{}, err
	}
	if err := s.checkPolicyRecord(ctx, reminder.TaskPolicyKey, *task, "update"); err != nil {
		return processing.Result{}, err
	}
	msg := strings.TrimSpace(p.Note)
	if msg == "" {
		msg = "Отменено сотрудником"
	}
	updated, err := reminder_repo.ResolveTaskManually(
		ctx, task.ID, p.Version,
		[]reminder.TaskStatus{reminder.StatusScheduled, reminder.StatusRetryScheduled, reminder.StatusTaskCreated, reminder.StatusFailed, reminder.StatusBlockedConsent, reminder.StatusBlockedNoClient, reminder.StatusBlockedNoChannel, reminder.StatusBlockedTransport},
		reminder.StatusCancelled, "manual_cancelled", msg, nil, parseUserID(appctx.GetUserID(ctx)), s.engine.now(),
	)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Напоминание отменено", reminderReceipt{ID: updated.ID, Version: updated.Version})
}

func (s *remindersService) retryTask(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.TaskID == nil || id.IsNil(*p.TaskID) {
		return processing.Result{}, apperror.NewValidation("Укажите задачу напоминания")
	}
	task, err := reminder_repo.GetTask(ctx, *p.TaskID)
	if err != nil {
		return processing.Result{}, err
	}
	if err := s.checkPolicyRecord(ctx, reminder.TaskPolicyKey, *task, "update"); err != nil {
		return processing.Result{}, err
	}
	// Strictly allow automatic retry ONLY from confirmed pre-send failure or recovered transport block!
	// NEVER retry outcome_unknown blindly (requires explicit resolve_unknown) and NEVER bypass blocked_consent!
	if task.Status == reminder.StatusOutcomeUnknown {
		return processing.Result{}, apperror.NewValidation("Исход прошлой передачи неизвестен. Сначала выполните сверку (resolve_unknown)")
	}
	if task.Status == reminder.StatusBlockedConsent {
		return processing.Result{}, apperror.NewValidation("Отправка запрещена политикой согласий. Обход запрета невозможен")
	}
	now := s.engine.now()
	updated, err := reminder_repo.ResolveTaskManually(
		ctx, task.ID, p.Version,
		[]reminder.TaskStatus{reminder.StatusFailed, reminder.StatusBlockedTransport},
		reminder.StatusScheduled, "manual_retry", "Поставлено на повторную отправку с повторной проверкой согласия", &now, parseUserID(appctx.GetUserID(ctx)), now,
	)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Повторная отправка запланирована", reminderReceipt{ID: updated.ID, Version: updated.Version})
}

func (s *remindersService) resolveUnknown(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if p.TaskID == nil || id.IsNil(*p.TaskID) {
		return processing.Result{}, apperror.NewValidation("Укажите задачу напоминания")
	}
	task, err := reminder_repo.GetTask(ctx, *p.TaskID)
	if err != nil {
		return processing.Result{}, err
	}
	if err := s.checkPolicyRecord(ctx, reminder.TaskPolicyKey, *task, "update"); err != nil {
		return processing.Result{}, err
	}
	note := strings.TrimSpace(p.Note)
	if note == "" {
		return processing.Result{}, apperror.NewValidation("Укажите основание сверки (например, проверка журнала почтового сервера)").WithDetail("field", "note")
	}
	now := s.engine.now()
	var (
		target    reminder.TaskStatus
		code      string
		nextSched *time.Time
	)
	switch p.Resolution {
	case "confirm_sent":
		target, code = reminder.StatusSent, "reconciled_sent"
	case "cancel":
		target, code = reminder.StatusCancelled, "reconciled_cancelled"
	case "requeue_after_check":
		target, code, nextSched = reminder.StatusScheduled, "reconciled_requeue", &now
	default:
		return processing.Result{}, apperror.NewValidation("Выберите итог сверки: confirm_sent, cancel или requeue_after_check").WithDetail("field", "resolution")
	}
	updated, err := reminder_repo.ResolveTaskManually(
		ctx, task.ID, p.Version,
		[]reminder.TaskStatus{reminder.StatusOutcomeUnknown},
		target, code, note, nextSched, parseUserID(appctx.GetUserID(ctx)), now,
	)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Сверка зафиксирована", reminderReceipt{ID: updated.ID, Version: updated.Version})
}

func (s *remindersService) setRecommendationRemind(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.RecommendationID == nil || id.IsNil(*p.RecommendationID) {
		return processing.Result{}, apperror.NewValidation("Укажите рекомендацию").WithDetail("field", "recommendationId")
	}
	rec, err := reminder_repo.ReadDeferredWorkBasis(ctx, *p.RecommendationID, nil)
	if err != nil {
		return processing.Result{}, err
	}
	if rec == nil {
		return processing.Result{}, apperror.NewNotFound("Рекомендация", p.RecommendationID.String())
	}
	if err := reminder_repo.SetRecommendationRemindOn(ctx, *p.RecommendationID, p.RemindOn, p.Note, parseUserID(appctx.GetUserID(ctx))); err != nil {
		return processing.Result{}, err
	}
	if err := s.engine.SyncRecommendation(ctx, *p.RecommendationID); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Дата напоминания по рекомендации обновлена", reminderReceipt{ID: *p.RecommendationID})
}

func (s *remindersService) completeService(ctx context.Context, p reminderParams) (processing.Result, error) {
	if err := s.requireAutoService(ctx); err != nil {
		return processing.Result{}, err
	}
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.VehicleID == nil || id.IsNil(*p.VehicleID) {
		return processing.Result{}, apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	rec, err := reminder_repo.ReadNextServiceBasis(ctx, *p.VehicleID, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	if rec == nil {
		return processing.Result{}, apperror.NewNotFound("Автомобиль", p.VehicleID.String())
	}
	completedKm := 0
	if p.CompletedMileageKm != nil && *p.CompletedMileageKm > 0 {
		completedKm = *p.CompletedMileageKm
	} else if rec.ActualMileageKm != nil {
		completedKm = *rec.ActualMileageKm
	}
	note := strings.TrimSpace(p.Note)
	if note == "" {
		note = "Плановое ТО отмечено выполненным"
	}
	if err := reminder_repo.RecordServiceCycleCompletion(
		ctx, *p.VehicleID, nil, s.engine.now(), completedKm,
		rec.NextServiceDate, rec.NextServiceMileage, note, parseUserID(appctx.GetUserID(ctx)),
	); err != nil {
		return processing.Result{}, err
	}

	// Optionally update vehicle's next ТО schedule for the new cycle via vehicle catalog service!
	if s.vehicles != nil && (p.NextServiceDate != nil || p.NextServiceMileage != nil || strings.TrimSpace(p.NextServiceNote) != "" || (p.CompletedMileageKm != nil && *p.CompletedMileageKm > 0)) {
		svc, err := s.vehicles.ServiceFor(ctx)
		if err != nil {
			return processing.Result{}, err
		}
		if svc != nil {
			car, err := svc.GetByID(ctx, *p.VehicleID)
			if err != nil {
				return processing.Result{}, err
			}
			if p.CompletedMileageKm != nil && *p.CompletedMileageKm > car.Mileage {
				car.Mileage = *p.CompletedMileageKm
			}
			car.NextServiceDate = p.NextServiceDate
			if p.NextServiceMileage != nil {
				car.NextServiceMileage = *p.NextServiceMileage
			} else {
				car.NextServiceMileage = 0
			}
			car.NextServiceNote = strings.TrimSpace(p.NextServiceNote)
			if err := svc.Update(ctx, car); err != nil {
				return processing.Result{}, err
			}
		}
	}
	if err := s.engine.SyncVehicle(ctx, *p.VehicleID, false, nil); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Прохождение ТО зафиксировано", reminderReceipt{ID: *p.VehicleID})
}

func canReadReminderContactMask(ctx context.Context) bool {
	u := appctx.GetUser(ctx)
	return u != nil && (u.IsAdmin || slices.Contains(u.Permissions, "processing:customer_events:contacts"))
}

func basisLinkForTask(t reminder.Task) string {
	switch t.BasisType {
	case reminder.BasisBooking:
		return "/processings/service_appointments?bookingId=" + t.BasisID.String()
	case reminder.BasisVehicle:
		return "/processings/client_dossier?vehicle=" + t.BasisID.String()
	case reminder.BasisRecommendation:
		if t.VehicleID != nil {
			return "/processings/car_recommendations?vehicleId=" + t.VehicleID.String()
		}
		return "/processings/car_recommendations"
	default:
		return ""
	}
}

func nextStepForTask(t reminder.Task) string {
	switch t.Status {
	case reminder.StatusScheduled:
		return "Ожидает планового срока запуска"
	case reminder.StatusRetryScheduled:
		return "Запланирован автоматический повтор после сбоя до отправки"
	case reminder.StatusClaimed, reminder.StatusSending:
		return "Обрабатывается фоновым процессом"
	case reminder.StatusTaskCreated:
		return "Связаться с клиентом по разрешённому каналу и отметить выполненным"
	case reminder.StatusSent:
		return "Передано почтовому серверу"
	case reminder.StatusCompleted:
		return "Завершено"
	case reminder.StatusBlockedConsent:
		return "Отправка запрещена согласием — проверьте профиль согласий в досье; ручной обход запрещён"
	case reminder.StatusBlockedNoClient:
		return "Привяжите карточку клиента и проверьте согласие на связь"
	case reminder.StatusBlockedNoChannel:
		return "Уточните адрес выбранного канала и получите согласие клиента"
	case reminder.StatusBlockedTransport:
		return "Проверьте активность почтового аккаунта и повторите отправку"
	case reminder.StatusFailed:
		return "Исправьте причину сбоя до отправки и выполните повтор"
	case reminder.StatusOutcomeUnknown:
		return "Сверьте фактическую отправку на почтовом сервере перед любым повтором"
	case reminder.StatusSuperseded:
		return "Заменено новой актуальной задачей"
	case reminder.StatusCancelled:
		return "Отменено по изменению основания или правила"
	default:
		return ""
	}
}
