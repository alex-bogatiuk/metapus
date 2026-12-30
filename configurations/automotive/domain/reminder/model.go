// Package reminder implements pure domain rules for automotive service reminders:
// visit reminders (service appointments), next scheduled maintenance (ТО),
// and deferred work reminders (car_recommendations).
package reminder

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/choice"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	RulePolicyKey = "automotive_reminder_rule"
	TaskPolicyKey = "automotive_reminder_task"
)

type Kind string

const (
	KindVisit        Kind = "visit"
	KindNextService  Kind = "next_service"
	KindDeferredWork Kind = "deferred_work"
)

var Kinds = choice.List[Kind]{
	{Value: KindVisit, Label: "Запись на визит"},
	{Value: KindNextService, Label: "Следующее ТО"},
	{Value: KindDeferredWork, Label: "Отложенные работы"},
}

type BasisType string

const (
	BasisBooking        BasisType = "resource_booking"
	BasisVehicle        BasisType = "vehicle"
	BasisRecommendation BasisType = "car_recommendation"
)

type Channel string

const (
	ChannelEmail    Channel = "email"
	ChannelPhone    Channel = "phone"
	ChannelSMS      Channel = "sms"
	ChannelInternal Channel = "internal"
)

var Channels = choice.List[Channel]{
	{Value: ChannelEmail, Label: "Email"},
	{Value: ChannelPhone, Label: "Телефон (задача сотруднику)"},
	{Value: ChannelSMS, Label: "SMS (задача сотруднику, транспорт I03)"},
	{Value: ChannelInternal, Label: "Внутреннее уведомление сотруднику"},
}

type DeliveryMode string

const (
	DeliveryInternalTask           DeliveryMode = "internal_task"
	DeliveryClientEmail            DeliveryMode = "client_email"
	DeliveryClientEmailAndInternal DeliveryMode = "client_email_and_internal"
)

var DeliveryModes = choice.List[DeliveryMode]{
	{Value: DeliveryInternalTask, Label: "Задача сотруднику на разрешённый контакт"},
	{Value: DeliveryClientEmail, Label: "Отправка клиенту (Email)"},
	{Value: DeliveryClientEmailAndInternal, Label: "Email клиенту + уведомление сотруднику"},
}

type TriggerMode string

const (
	TriggerEither      TriggerMode = "either"
	TriggerDateOnly    TriggerMode = "date_only"
	TriggerMileageOnly TriggerMode = "mileage_only"
	TriggerBoth        TriggerMode = "both"
)

var TriggerModes = choice.List[TriggerMode]{
	{Value: TriggerEither, Label: "По дате или пробегу (что раньше)"},
	{Value: TriggerDateOnly, Label: "Только по дате"},
	{Value: TriggerMileageOnly, Label: "Только по пробегу"},
	{Value: TriggerBoth, Label: "Только при выполнении обоих условий"},
}

type ResponsibleMode string

const (
	ResponsibleDocumentAdvisor      ResponsibleMode = "document_advisor"
	ResponsibleFixedEmployee        ResponsibleMode = "fixed_employee"
	ResponsibleOrganizationManagers ResponsibleMode = "organization_managers"
)

var ResponsibleModes = choice.List[ResponsibleMode]{
	{Value: ResponsibleDocumentAdvisor, Label: "Мастер-приёмщик документа"},
	{Value: ResponsibleFixedEmployee, Label: "Назначенный сотрудник"},
	{Value: ResponsibleOrganizationManagers, Label: "Менеджеры организации"},
}

type TaskStatus string

const (
	StatusScheduled        TaskStatus = "scheduled"
	StatusClaimed          TaskStatus = "claimed"
	StatusSending          TaskStatus = "sending"
	StatusRetryScheduled   TaskStatus = "retry_scheduled"
	StatusSent             TaskStatus = "sent"
	StatusTaskCreated      TaskStatus = "task_created"
	StatusCompleted        TaskStatus = "completed"
	StatusBlockedConsent   TaskStatus = "blocked_consent"
	StatusBlockedNoClient  TaskStatus = "blocked_no_client"
	StatusBlockedNoChannel TaskStatus = "blocked_no_channel"
	StatusBlockedTransport TaskStatus = "blocked_transport"
	StatusSuperseded       TaskStatus = "superseded"
	StatusCancelled        TaskStatus = "cancelled"
	StatusFailed           TaskStatus = "failed"
	StatusOutcomeUnknown   TaskStatus = "outcome_unknown"
)

var TaskStatuses = choice.List[TaskStatus]{
	{Value: StatusScheduled, Label: "Запланировано"},
	{Value: StatusClaimed, Label: "В обработке"},
	{Value: StatusSending, Label: "Передаётся транспорту"},
	{Value: StatusRetryScheduled, Label: "Запланирован повтор"},
	{Value: StatusSent, Label: "Передано в SMTP"},
	{Value: StatusTaskCreated, Label: "Задача сотруднику"},
	{Value: StatusCompleted, Label: "Обработано"},
	{Value: StatusBlockedConsent, Label: "Запрещено согласием"},
	{Value: StatusBlockedNoClient, Label: "Нет карточки клиента"},
	{Value: StatusBlockedNoChannel, Label: "Нет канала связи"},
	{Value: StatusBlockedTransport, Label: "Транспорт недоступен"},
	{Value: StatusSuperseded, Label: "Заменено"},
	{Value: StatusCancelled, Label: "Отменено"},
	{Value: StatusFailed, Label: "Сбой до отправки"},
	{Value: StatusOutcomeUnknown, Label: "Результат неизвестен (нужна сверка)"},
}

// ActivePending reports whether a task has not yet reached a terminal state
// and may be cancelled or superseded when its basis changes.
func (s TaskStatus) ActivePending() bool {
	return s == StatusScheduled || s == StatusRetryScheduled
}

// Terminal reports whether no automatic worker dispatch should happen for this status.
func (s TaskStatus) Terminal() bool {
	switch s {
	case StatusSent, StatusTaskCreated, StatusCompleted,
		StatusBlockedConsent, StatusBlockedNoClient, StatusBlockedNoChannel, StatusBlockedTransport,
		StatusSuperseded, StatusCancelled, StatusFailed, StatusOutcomeUnknown:
		return true
	default:
		return false
	}
}

// Rule configures one organization's reminder policy for a reminder kind.
type Rule struct {
	ID                    id.ID           `db:"id" json:"id" meta:"type:id"`
	OrganizationID        id.ID           `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization"`
	Kind                  Kind            `db:"kind" json:"kind" meta:"label:Вид напоминания"`
	Name                  string          `db:"name" json:"name" meta:"label:Название правила"`
	Enabled               bool            `db:"enabled" json:"enabled" meta:"label:Включено"`
	TimeZone              string          `db:"time_zone" json:"timeZone" meta:"label:Часовой пояс (IANA)"`
	LeadHours             int             `db:"lead_hours" json:"leadHours" meta:"label:За сколько часов до визита"`
	MinLeadMinutes        int             `db:"min_lead_minutes" json:"minLeadMinutes" meta:"label:Минимальный запас до визита (мин)"`
	LeadDays              int             `db:"lead_days" json:"leadDays" meta:"label:За сколько дней до ТО"`
	LeadMileageKm         int             `db:"lead_mileage_km" json:"leadMileageKm" meta:"label:За сколько км до ТО"`
	TriggerMode           TriggerMode     `db:"trigger_mode" json:"triggerMode" meta:"label:Условие срабатывания ТО"`
	DeferIntervalDays     int             `db:"defer_interval_days" json:"deferIntervalDays" meta:"label:Интервал отложенной работы (дн)"`
	UrgentIntervalDays    int             `db:"urgent_interval_days" json:"urgentIntervalDays" meta:"label:Интервал срочной работы (дн)"`
	SendHour              int             `db:"send_hour" json:"sendHour" meta:"label:Час отправки (местный)"`
	Channel               Channel         `db:"channel" json:"channel" meta:"label:Канал связи"`
	DeliveryMode          DeliveryMode    `db:"delivery_mode" json:"deliveryMode" meta:"label:Способ доставки"`
	EmailAccountID        *id.ID          `db:"email_account_id" json:"emailAccountId,omitempty" meta:"type:id,label:Почтовый аккаунт"`
	AllowFallbackChannel  bool            `db:"allow_fallback_channel" json:"allowFallbackChannel" meta:"label:Резервный канал"`
	FallbackChannel       Channel         `db:"fallback_channel" json:"fallbackChannel,omitempty" meta:"label:Запасной канал"`
	MaxAttempts           int             `db:"max_attempts" json:"maxAttempts" meta:"label:Макс. контактных попыток"`
	RepeatEveryDays       int             `db:"repeat_every_days" json:"repeatEveryDays" meta:"label:Повтор через (дн)"`
	MaxTransportRetries   int             `db:"max_transport_retries" json:"maxTransportRetries" meta:"label:Повторы при сбое транспорта"`
	StopOnBooked          bool            `db:"stop_on_booked" json:"stopOnBooked" meta:"label:Прекращать при новой записи"`
	ResponsibleMode       ResponsibleMode `db:"responsible_mode" json:"responsibleMode" meta:"label:Ответственный"`
	ResponsibleEmployeeID *id.ID          `db:"responsible_employee_id" json:"responsibleEmployeeId,omitempty" meta:"label:Сотрудник,ref:employee"`
	ResponsibleUserID     *id.ID          `db:"responsible_user_id" json:"responsibleUserId,omitempty" meta:"type:id,label:Пользователь"`
	SubjectTemplate       string          `db:"subject_template" json:"subjectTemplate" meta:"label:Шаблон темы"`
	BodyTemplate          string          `db:"body_template" json:"bodyTemplate" meta:"label:Шаблон сообщения"`
	Version               int             `db:"version" json:"version" meta:"label:Версия"`
	CreatedAt             time.Time       `db:"created_at" json:"createdAt"`
	UpdatedAt             time.Time       `db:"updated_at" json:"updatedAt"`
	CreatedBy             *id.ID          `db:"created_by" json:"createdBy,omitempty" meta:"type:id"`
	UpdatedBy             *id.ID          `db:"updated_by" json:"updatedBy,omitempty" meta:"type:id"`
}

func (r Rule) GetRLSDimensions() map[string]string {
	return map[string]string{"organization": r.OrganizationID.String()}
}

// DefaultTemplates returns sensible Russian default subject and body templates per kind.
func DefaultTemplates(kind Kind) (subject, body string) {
	switch kind {
	case KindVisit:
		return "Напоминание о визите в сервис {{.EventDate}} в {{.EventTime}}",
			"Здравствуйте{{if .ClientName}}, {{.ClientName}}{{end}}!\nНапоминаем о записи в сервис {{.Organization}} на {{.EventDate}} в {{.EventTime}} ({{.TimeZone}}){{if .Vehicle}}, автомобиль {{.Vehicle}}{{end}}{{if .Subject}}. Причина: {{.Subject}}{{end}}."
	case KindNextService:
		return "Приближается плановое ТО{{if .Vehicle}} для {{.Vehicle}}{{end}}",
			"Здравствуйте{{if .ClientName}}, {{.ClientName}}{{end}}!\nПриближается срок планового ТО{{if .Vehicle}} автомобиля {{.Vehicle}}{{end}}{{if .TargetDate}} (ориентировочно {{.TargetDate}}){{end}}{{if gt .TargetMileageKm 0}}, плановый пробег {{.TargetMileageKm}} км{{end}}{{if .Note}}. {{.Note}}{{end}}."
	default:
		return "Напоминание об отложенных работах{{if .Vehicle}} ({{.Vehicle}}){{end}}",
			"Здравствуйте{{if .ClientName}}, {{.ClientName}}{{end}}!\nНапоминаем об актуальной отложенной работе{{if .Vehicle}} для автомобиля {{.Vehicle}}{{end}}: {{.WorkDescription}}{{if .RemainingText}} (остаток: {{.RemainingText}}){{end}}."
	}
}

// NormalizeAndValidate applies safe defaults and checks every invariant of Rule.
func (r *Rule) NormalizeAndValidate(_ context.Context) error {
	r.Name = strings.TrimSpace(r.Name)
	r.TimeZone = strings.TrimSpace(r.TimeZone)
	r.SubjectTemplate = strings.TrimSpace(r.SubjectTemplate)
	r.BodyTemplate = strings.TrimSpace(r.BodyTemplate)

	if id.IsNil(r.OrganizationID) {
		return apperror.NewValidation("Выберите организацию").WithDetail("field", "organizationId")
	}
	if r.Kind != KindVisit && r.Kind != KindNextService && r.Kind != KindDeferredWork {
		return apperror.NewValidation("Выберите вид напоминания").WithDetail("field", "kind")
	}
	if r.Name == "" {
		return apperror.NewValidation("Укажите название правила").WithDetail("field", "name")
	}
	if len([]rune(r.Name)) > 160 {
		return apperror.NewValidation("Название правила не длиннее 160 символов").WithDetail("field", "name")
	}
	if r.TimeZone != "" {
		if r.TimeZone == "Local" {
			return apperror.NewValidation("Укажите явный часовой пояс IANA (например, Europe/Moscow)").WithDetail("field", "timeZone")
		}
		if _, err := time.LoadLocation(r.TimeZone); err != nil {
			return apperror.NewValidation("Неизвестный часовой пояс IANA").WithDetail("field", "timeZone")
		}
	}
	if r.TriggerMode == "" {
		r.TriggerMode = TriggerEither
	}
	if r.TriggerMode != TriggerEither && r.TriggerMode != TriggerDateOnly && r.TriggerMode != TriggerMileageOnly && r.TriggerMode != TriggerBoth {
		return apperror.NewValidation("Недопустимое условие срабатывания ТО").WithDetail("field", "triggerMode")
	}
	if r.LeadHours < 0 || r.LeadHours > 720 {
		return apperror.NewValidation("Срок напоминания до визита — от 0 до 720 часов").WithDetail("field", "leadHours")
	}
	if r.MinLeadMinutes < 0 || r.MinLeadMinutes > 1440 {
		return apperror.NewValidation("Минимальный запас до визита — от 0 до 1440 минут").WithDetail("field", "minLeadMinutes")
	}
	if r.LeadDays < 0 || r.LeadDays > 365 {
		return apperror.NewValidation("Срок напоминания до ТО — от 0 до 365 дней").WithDetail("field", "leadDays")
	}
	if r.LeadMileageKm < 0 || r.LeadMileageKm > 50000 {
		return apperror.NewValidation("Запас пробега до ТО — от 0 до 50 000 км").WithDetail("field", "leadMileageKm")
	}
	if r.DeferIntervalDays == 0 {
		r.DeferIntervalDays = 30
	}
	if r.DeferIntervalDays < 1 || r.DeferIntervalDays > 365 {
		return apperror.NewValidation("Интервал напоминания по отложенной работе — от 1 до 365 дней").WithDetail("field", "deferIntervalDays")
	}
	if r.UrgentIntervalDays == 0 {
		r.UrgentIntervalDays = 7
	}
	if r.UrgentIntervalDays < 1 || r.UrgentIntervalDays > 365 {
		return apperror.NewValidation("Интервал для срочной работы — от 1 до 365 дней").WithDetail("field", "urgentIntervalDays")
	}
	if r.UrgentIntervalDays > r.DeferIntervalDays {
		return apperror.NewValidation("Интервал для срочной работы не может превышать обычный интервал").WithDetail("field", "urgentIntervalDays")
	}
	if r.SendHour < 0 || r.SendHour > 23 {
		return apperror.NewValidation("Час отправки должен быть от 0 до 23").WithDetail("field", "sendHour")
	}
	if r.Channel != ChannelEmail && r.Channel != ChannelPhone && r.Channel != ChannelSMS && r.Channel != ChannelInternal {
		return apperror.NewValidation("Выберите допустимый канал связи").WithDetail("field", "channel")
	}
	if r.DeliveryMode == "" {
		if r.Channel == ChannelEmail {
			r.DeliveryMode = DeliveryClientEmail
		} else {
			r.DeliveryMode = DeliveryInternalTask
		}
	}
	if r.DeliveryMode != DeliveryInternalTask && r.DeliveryMode != DeliveryClientEmail && r.DeliveryMode != DeliveryClientEmailAndInternal {
		return apperror.NewValidation("Недопустимый способ доставки").WithDetail("field", "deliveryMode")
	}
	if r.UsesClientEmail() {
		if r.Channel != ChannelEmail {
			return apperror.NewValidation("Внешняя отправка клиенту в текущем релизе поддерживается только по каналу Email (SMS и телефония относятся к I03)").WithDetail("field", "deliveryMode")
		}
		if r.EmailAccountID == nil || id.IsNil(*r.EmailAccountID) {
			return apperror.NewValidation("Для отправки Email клиенту выберите почтовый аккаунт").WithDetail("field", "emailAccountId")
		}
	}
	if r.AllowFallbackChannel {
		if r.FallbackChannel == "" || r.FallbackChannel == r.Channel || r.FallbackChannel == ChannelInternal {
			return apperror.NewValidation("Укажите отличный от основного резервный канал связи").WithDetail("field", "fallbackChannel")
		}
		if r.FallbackChannel != ChannelEmail && r.FallbackChannel != ChannelPhone && r.FallbackChannel != ChannelSMS {
			return apperror.NewValidation("Недопустимый резервный канал связи").WithDetail("field", "fallbackChannel")
		}
	} else {
		r.FallbackChannel = ""
	}
	if r.MaxAttempts == 0 {
		r.MaxAttempts = 1
	}
	if r.MaxAttempts < 1 || r.MaxAttempts > 5 {
		return apperror.NewValidation("Число попыток контакта — от 1 до 5").WithDetail("field", "maxAttempts")
	}
	if r.Kind == KindVisit && r.MaxAttempts > 1 {
		return apperror.NewValidation("По правилу напоминания о визите допускается 1 отправка на актуальное время записи").WithDetail("field", "maxAttempts")
	}
	if r.RepeatEveryDays < 0 || r.RepeatEveryDays > 180 {
		return apperror.NewValidation("Интервал повтора — от 0 до 180 дней").WithDetail("field", "repeatEveryDays")
	}
	if r.MaxAttempts > 1 && r.RepeatEveryDays < 1 {
		return apperror.NewValidation("Для повторных попыток укажите интервал не меньше 1 дня").WithDetail("field", "repeatEveryDays")
	}
	if r.MaxTransportRetries < 0 || r.MaxTransportRetries > 10 {
		return apperror.NewValidation("Число технических повторов транспорта — от 0 до 10").WithDetail("field", "maxTransportRetries")
	}
	if r.ResponsibleMode == "" {
		r.ResponsibleMode = ResponsibleDocumentAdvisor
	}
	if r.ResponsibleMode != ResponsibleDocumentAdvisor && r.ResponsibleMode != ResponsibleFixedEmployee && r.ResponsibleMode != ResponsibleOrganizationManagers {
		return apperror.NewValidation("Недопустимый способ определения ответственного").WithDetail("field", "responsibleMode")
	}
	if r.ResponsibleMode == ResponsibleFixedEmployee && (r.ResponsibleEmployeeID == nil || id.IsNil(*r.ResponsibleEmployeeID)) {
		return apperror.NewValidation("Выберите ответственного сотрудника").WithDetail("field", "responsibleEmployeeId")
	}
	defSubj, defBody := DefaultTemplates(r.Kind)
	if r.SubjectTemplate == "" {
		r.SubjectTemplate = defSubj
	}
	if r.BodyTemplate == "" {
		r.BodyTemplate = defBody
	}
	if _, err := RenderMessage(r.SubjectTemplate, r.BodyTemplate, TemplateData{
		Organization: "Тестовый сервис",
		ClientName:   "Иван",
		Vehicle:      "Toyota Camry (А123ВС77)",
		EventDate:    "15.04.2026",
		EventTime:    "10:00",
		TimeZone:     "Europe/Moscow",
		TargetDate:   "01.05.2026",
		WorkDescription: "Замена тормозных колодок",
	}); err != nil {
		return apperror.NewValidation("Ошибка в шаблоне сообщения: " + err.Error()).WithDetail("field", "bodyTemplate")
	}
	return nil
}

// UsesClientEmail reports whether the rule sends external emails to customers.
func (r Rule) UsesClientEmail() bool {
	return r.DeliveryMode == DeliveryClientEmail || r.DeliveryMode == DeliveryClientEmailAndInternal
}

// ResolveLocation picks the rule's time zone, else fallbackTZ, else tenantLoc, else UTC.
func (r Rule) ResolveLocation(fallbackTZ string, tenantLoc *time.Location) *time.Location {
	for _, raw := range []string{r.TimeZone, fallbackTZ} {
		raw = strings.TrimSpace(raw)
		if raw != "" && raw != "Local" {
			if loc, err := time.LoadLocation(raw); err == nil {
				return loc
			}
		}
	}
	if tenantLoc != nil {
		return tenantLoc
	}
	return time.UTC
}

// TemplateData holds safe, non-secret rendering variables for reminder templates.
type TemplateData struct {
	Organization    string
	ClientName      string
	Vehicle         string
	Plate           string
	EventDate       string
	EventTime       string
	TimeZone        string
	Subject         string
	TargetDate      string
	TargetMileageKm int
	CurrentMileage  string
	Note            string
	WorkDescription string
	RemainingText   string
	DocumentNumber  string
}

// RenderedMessage is the rendered subject and plain-text body.
type RenderedMessage struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// RenderMessage renders subject and body templates safely using Go text/template.
func RenderMessage(subjectTpl, bodyTpl string, data TemplateData) (RenderedMessage, error) {
	renderOne := func(name, src string) (string, error) {
		t, err := template.New(name).Option("missingkey=zero").Parse(src)
		if err != nil {
			return "", err
		}
		var buf bytes.Buffer
		if err := t.Execute(&buf, data); err != nil {
			return "", err
		}
		res := strings.TrimSpace(buf.String())
		if len(res) > 16*1024 {
			return "", fmt.Errorf("rendered text exceeds 16 KiB limit")
		}
		return res, nil
	}
	subj, err := renderOne("subject", subjectTpl)
	if err != nil {
		return RenderedMessage{}, err
	}
	body, err := renderOne("body", bodyTpl)
	if err != nil {
		return RenderedMessage{}, err
	}
	return RenderedMessage{Subject: subj, Body: body}, nil
}

// Task is one durable reminder job persisted in automotive_reminder_tasks.
type Task struct {
	ID                    id.ID        `db:"id" json:"id" meta:"type:id"`
	RuleID                id.ID        `db:"rule_id" json:"ruleId" meta:"type:id"`
	RuleVersion           int          `db:"rule_version" json:"ruleVersion"`
	OrganizationID        id.ID        `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization"`
	Kind                  Kind         `db:"kind" json:"kind" meta:"label:Вид"`
	BasisType             BasisType    `db:"basis_type" json:"basisType"`
	BasisID               id.ID        `db:"basis_id" json:"basisId" meta:"type:id"`
	CycleKey              string       `db:"cycle_key" json:"cycleKey"`
	ExpectedBasisVersion  int          `db:"expected_basis_version" json:"expectedBasisVersion"`
	ExpectedEventAt       *time.Time   `db:"expected_event_at" json:"expectedEventAt,omitempty"`
	TriggerReason         string       `db:"trigger_reason" json:"triggerReason"`
	CustomerID            *id.ID       `db:"customer_id" json:"customerId,omitempty" meta:"label:Клиент,ref:counterparty"`
	ContactID             *id.ID       `db:"contact_id" json:"contactId,omitempty" meta:"type:id"`
	VehicleID             *id.ID       `db:"vehicle_id" json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	ResponsibleEmployeeID *id.ID       `db:"responsible_employee_id" json:"responsibleEmployeeId,omitempty" meta:"label:Ответственный,ref:employee"`
	Channel               Channel      `db:"channel" json:"channel"`
	DeliveryMode          DeliveryMode `db:"delivery_mode" json:"deliveryMode"`
	ScheduledFor          time.Time    `db:"scheduled_for" json:"scheduledFor"`
	Status                TaskStatus   `db:"status" json:"status"`
	ReasonCode            string       `db:"reason_code" json:"reasonCode"`
	ReasonMessage         string       `db:"reason_message" json:"reasonMessage"`
	RecipientMask         string       `db:"recipient_mask" json:"recipientMask"`
	SnapshotSummary       string       `db:"snapshot_summary" json:"snapshotSummary"`
	AttemptNo             int          `db:"attempt_no" json:"attemptNo"`
	TransportRetries      int          `db:"transport_retries" json:"transportRetries"`
	LeaseToken            *id.ID       `db:"lease_token" json:"-" meta:"type:id"`
	LeaseUntil            *time.Time   `db:"lease_until" json:"-"`
	ClaimedBy             string       `db:"claimed_by" json:"-"`
	DispatchedAt          *time.Time   `db:"dispatched_at" json:"dispatchedAt,omitempty"`
	SentAt                *time.Time   `db:"sent_at" json:"sentAt,omitempty"`
	ResolvedAt            *time.Time   `db:"resolved_at" json:"resolvedAt,omitempty"`
	Version               int          `db:"version" json:"version"`
	CreatedAt             time.Time    `db:"created_at" json:"createdAt"`
	UpdatedAt             time.Time    `db:"updated_at" json:"updatedAt"`
}

func (t Task) GetRLSDimensions() map[string]string {
	dims := map[string]string{"organization": t.OrganizationID.String()}
	if t.CustomerID != nil && !id.IsNil(*t.CustomerID) {
		dims["counterparty"] = t.CustomerID.String()
	}
	return dims
}

// Attempt is one immutable log entry in automotive_reminder_attempts.
type Attempt struct {
	ID             id.ID      `db:"id" json:"id"`
	TaskID         id.ID      `db:"task_id" json:"taskId"`
	OrganizationID id.ID      `db:"organization_id" json:"organizationId"`
	AttemptSeq     int        `db:"attempt_seq" json:"attemptSeq"`
	Channel        Channel    `db:"channel" json:"channel"`
	Transport      string     `db:"transport" json:"transport"`
	Status         string     `db:"status" json:"status"`
	ReasonCode     string     `db:"reason_code" json:"reasonCode"`
	ReasonMessage  string     `db:"reason_message" json:"reasonMessage"`
	RecipientMask  string     `db:"recipient_mask" json:"recipientMask"`
	EmailAccountID *id.ID     `db:"email_account_id" json:"emailAccountId,omitempty"`
	StartedAt      time.Time  `db:"started_at" json:"startedAt"`
	FinishedAt     *time.Time `db:"finished_at" json:"finishedAt,omitempty"`
	ActorID        *id.ID     `db:"actor_id" json:"actorId,omitempty"`
}

// RetryDelay returns bounded exponential backoff for confirmed pre-send failures.
func RetryDelay(retryNumber int) time.Duration {
	switch {
	case retryNumber <= 1:
		return 1 * time.Minute
	case retryNumber == 2:
		return 5 * time.Minute
	case retryNumber == 3:
		return 15 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// --- Pure scheduling evaluators (controlled time, zero I/O) ---

// VisitBasis holds the factual appointment attributes needed to plan a visit reminder.
type VisitBasis struct {
	BookingID      id.ID
	Version        int
	Posted         bool
	DeletionMark   bool
	Status         string // resource_booking.Status
	VisitStart     time.Time
	BookingTZ      string
	OrganizationID id.ID
	CustomerID     *id.ID
	VehicleID      *id.ID
	AdvisorID      *id.ID
}

// PlanDecision is the deterministic output of evaluating one basis against one rule.
type PlanDecision struct {
	ShouldSchedule  bool
	ScheduledFor    time.Time
	CycleKey        string
	TriggerReason   string
	ExpectedEventAt *time.Time
	SkipCode        string
	SkipMessage     string
}

// EvaluateVisit decides whether and when a visit reminder should fire.
// Multiple segments/resources of one booking collapse into one VisitBasis with
// VisitStart = MIN(allocations.starts_at).
func EvaluateVisit(rule Rule, b VisitBasis, now time.Time, tenantLoc *time.Location, reEnabledAt *time.Time) PlanDecision {
	if !rule.Enabled || rule.Kind != KindVisit {
		return PlanDecision{SkipCode: "rule_disabled", SkipMessage: "Правило отключено"}
	}
	if b.DeletionMark {
		return PlanDecision{SkipCode: "appointment_deleted", SkipMessage: "Запись помечена на удаление"}
	}
	if !b.Posted {
		return PlanDecision{SkipCode: "appointment_unposted", SkipMessage: "Запись не проведена"}
	}
	switch b.Status {
	case "confirmed":
	case "in_progress":
		return PlanDecision{SkipCode: "appointment_received", SkipMessage: "Автомобиль уже принят в работу"}
	case "completed":
		return PlanDecision{SkipCode: "appointment_completed", SkipMessage: "Визит завершён"}
	case "cancelled":
		return PlanDecision{SkipCode: "appointment_cancelled", SkipMessage: "Запись отменена"}
	case "no_show":
		return PlanDecision{SkipCode: "appointment_no_show", SkipMessage: "Отмечена неявка клиента"}
	default:
		return PlanDecision{SkipCode: "appointment_not_confirmed", SkipMessage: "Запись не подтверждена"}
	}
	if b.VisitStart.IsZero() {
		return PlanDecision{SkipCode: "visit_start_missing", SkipMessage: "Не указано время начала визита"}
	}
	// Never remind about visits that already started or are closer than MinLeadMinutes.
	minCutoff := now.Add(time.Duration(rule.MinLeadMinutes) * time.Minute)
	if !b.VisitStart.After(minCutoff) {
		return PlanDecision{SkipCode: "visit_in_past", SkipMessage: "Время визита уже наступило или меньше минимального запаса"}
	}

	loc := rule.ResolveLocation(b.BookingTZ, tenantLoc)
	localStart := b.VisitStart.In(loc)
	// Subtract LeadHours in the appointment's effective time zone (preserving wall-clock semantics).
	scheduledLocal := localStart.Add(-time.Duration(rule.LeadHours) * time.Hour)
	scheduledUTC := scheduledLocal.UTC()

	// Protection against mass blast of overdue reminders after re-enabling options:
	// if the reminder moment was already before option re-enablement, do not retroactively fire.
	if reEnabledAt != nil && scheduledUTC.Before(*reEnabledAt) {
		return PlanDecision{SkipCode: "stale_after_reenable", SkipMessage: "Плановый срок напоминания пришёлся на период отключения опции"}
	}
	if scheduledUTC.Before(now) {
		scheduledUTC = now.UTC()
	}

	eventAt := b.VisitStart.UTC()
	cycleKey := "visit:" + strconv.FormatInt(eventAt.Unix(), 10)
	return PlanDecision{
		ShouldSchedule:  true,
		ScheduledFor:    scheduledUTC,
		CycleKey:        cycleKey,
		TriggerReason:   "visit",
		ExpectedEventAt: &eventAt,
	}
}

// MileageReading represents one recorded odometer reading in whole kilometers.
type MileageReading struct {
	At        time.Time
	MileageKm int
}

// NormalizeQuantityKm converts a reg_vehicle_history Quantity (scaled by 10000)
// to whole kilometers. Values <= 0 mean "unknown" (never treated as 0 km).
func NormalizeQuantityKm(q types.Quantity) (int, bool) {
	if q <= 0 {
		return 0, false
	}
	km := int(int64(q) / types.QuantityScale)
	if km <= 0 {
		return 0, false
	}
	return km, true
}

// NormalizeIntKm converts an integer kilometer reading. Values <= 0 mean unknown.
func NormalizeIntKm(km int) (int, bool) {
	if km <= 0 {
		return 0, false
	}
	return km, true
}

// ResolveActualMileageKm returns the latest known positive odometer reading
// across card mileage and factual history/document readings. Returns nil when
// mileage is genuinely unknown (never invents 0).
func ResolveActualMileageKm(cardKm int, readings []MileageReading) *int {
	var best *MileageReading
	for i := range readings {
		r := readings[i]
		if r.MileageKm <= 0 {
			continue
		}
		if best == nil || r.At.After(best.At) || (r.At.Equal(best.At) && r.MileageKm > best.MileageKm) {
			copyR := r
			best = &copyR
		}
	}
	if cardKm > 0 {
		if best == nil || cardKm > best.MileageKm {
			km := cardKm
			return &km
		}
		// Keep the latest recorded positive mileage when card lags or matches.
		km := best.MileageKm
		return &km
	}
	if best != nil {
		km := best.MileageKm
		return &km
	}
	return nil
}

// NextServiceBasis holds vehicle ТО targets and factual completion/mileage state.
type NextServiceBasis struct {
	VehicleID           id.ID
	Version             int
	DeletionMark        bool
	ProprietorID        *id.ID
	NextServiceDate     *types.Date
	NextServiceMileage  int
	NextServiceNote     string
	ActualMileageKm     *int // nil = unknown, NEVER treated as 0
	CompletedCycles     int  // count of confirmed ТО completions in automotive_vehicle_service_cycles
	LastCompletedDate   *types.Date
	LastCompletedTarget int // target mileage closed by last ТО completion
	HasActiveBooking    bool
}

// EvaluateNextService evaluates date, mileage, and combined ТО conditions.
// When both date and mileage thresholds are reached simultaneously, returns
// exactly ONE decision with trigger_reason = "date_and_mileage".
func EvaluateNextService(rule Rule, b NextServiceBasis, now time.Time, tenantLoc *time.Location, reEnabledAt *time.Time) PlanDecision {
	if !rule.Enabled || rule.Kind != KindNextService {
		return PlanDecision{SkipCode: "rule_disabled", SkipMessage: "Правило отключено"}
	}
	if b.DeletionMark {
		return PlanDecision{SkipCode: "vehicle_deleted", SkipMessage: "Карточка автомобиля удалена"}
	}
	if rule.StopOnBooked && b.HasActiveBooking {
		return PlanDecision{SkipCode: "already_booked", SkipMessage: "По автомобилю уже оформлена активная запись в сервис"}
	}

	hasDate := b.NextServiceDate != nil && !b.NextServiceDate.IsZero()
	hasMileage := b.NextServiceMileage > 0
	if !hasDate && !hasMileage {
		return PlanDecision{SkipCode: "next_service_cleared", SkipMessage: "План следующего ТО не задан"}
	}

	// If the current targets exactly match the already-completed ТО cycle and no
	// new cycle was scheduled after completion, stop reminding.
	if b.CompletedCycles > 0 {
		dateMatchesClosed := (!hasDate && b.LastCompletedDate == nil) ||
			(hasDate && b.LastCompletedDate != nil && *b.NextServiceDate == *b.LastCompletedDate)
		mileageMatchesClosed := b.NextServiceMileage == b.LastCompletedTarget
		if dateMatchesClosed && mileageMatchesClosed {
			return PlanDecision{SkipCode: "service_completed", SkipMessage: "Плановое ТО уже выполнено"}
		}
	}

	loc := rule.ResolveLocation("", tenantLoc)

	var (
		dateTriggerAt time.Time
		dateDue       bool
	)
	if hasDate {
		triggerDay := b.NextServiceDate.AddDays(-rule.LeadDays)
		y, m, d := triggerDay.Start(time.UTC).Date()
		dateTriggerAt = time.Date(y, m, d, rule.SendHour, 0, 0, 0, loc).UTC()
		dateDue = !now.Before(dateTriggerAt)
	}

	mileageKnown := b.ActualMileageKm != nil && *b.ActualMileageKm > 0
	mileageDue := hasMileage && mileageKnown && (*b.ActualMileageKm+rule.LeadMileageKm >= b.NextServiceMileage)

	// Build a stable cycle key for this ТО cycle so date + mileage never produce two reminders.
	dateKey := "none"
	if hasDate {
		dateKey = b.NextServiceDate.String()
	}
	cycleKey := "to:c" + strconv.Itoa(b.CompletedCycles) + ":" + dateKey + ":" + strconv.Itoa(b.NextServiceMileage)

	var (
		scheduledFor  time.Time
		triggerReason string
		expectedAt    *time.Time
	)

	switch rule.TriggerMode {
	case TriggerDateOnly:
		if !hasDate {
			return PlanDecision{SkipCode: "date_not_set", SkipMessage: "Не задана плановая дата ТО"}
		}
		scheduledFor = dateTriggerAt
		triggerReason = "date"
		t := b.NextServiceDate.Start(loc).UTC()
		expectedAt = &t

	case TriggerMileageOnly:
		if !hasMileage {
			return PlanDecision{SkipCode: "mileage_not_set", SkipMessage: "Не задан плановый пробег ТО"}
		}
		if !mileageKnown {
			return PlanDecision{SkipCode: "mileage_unknown", SkipMessage: "Фактический пробег автомобиля неизвестен"}
		}
		if !mileageDue {
			return PlanDecision{SkipCode: "mileage_not_reached", SkipMessage: "Порог пробега до ТО ещё не достигнут"}
		}
		scheduledFor = nextSendSlot(now, rule.SendHour, loc)
		triggerReason = "mileage"

	case TriggerBoth:
		if !hasDate || !hasMileage {
			return PlanDecision{SkipCode: "both_targets_required", SkipMessage: "Для правила требуются и дата, и пробег следующего ТО"}
		}
		if !mileageKnown {
			return PlanDecision{SkipCode: "mileage_unknown", SkipMessage: "Фактический пробег автомобиля неизвестен"}
		}
		if !mileageDue {
			return PlanDecision{SkipCode: "mileage_not_reached", SkipMessage: "Порог пробега до ТО ещё не достигнут"}
		}
		scheduledFor = dateTriggerAt
		if scheduledFor.Before(now) {
			scheduledFor = now.UTC()
		}
		triggerReason = "date_and_mileage"
		t := b.NextServiceDate.Start(loc).UTC()
		expectedAt = &t

	default: // TriggerEither
		switch {
		case dateDue && mileageDue:
			scheduledFor = dateTriggerAt
			if scheduledFor.Before(now) {
				scheduledFor = now.UTC()
			}
			triggerReason = "date_and_mileage"
			t := b.NextServiceDate.Start(loc).UTC()
			expectedAt = &t
		case mileageDue:
			scheduledFor = nextSendSlot(now, rule.SendHour, loc)
			triggerReason = "mileage"
			if hasDate {
				t := b.NextServiceDate.Start(loc).UTC()
				expectedAt = &t
			}
		case hasDate:
			scheduledFor = dateTriggerAt
			triggerReason = "date"
			t := b.NextServiceDate.Start(loc).UTC()
			expectedAt = &t
		case hasMileage && !mileageKnown:
			return PlanDecision{SkipCode: "mileage_unknown", SkipMessage: "Фактический пробег автомобиля неизвестен"}
		default:
			return PlanDecision{SkipCode: "mileage_not_reached", SkipMessage: "Порог пробега до ТО ещё не достигнут"}
		}
	}

	if reEnabledAt != nil && hasDate && !mileageDue && scheduledFor.Before(*reEnabledAt) {
		// Prevent old overdue date-based ТО plans from blasting immediately upon re-enablement
		// if the target date itself is already well in the past (> 30 days before re-enablement).
		targetStart := b.NextServiceDate.Start(loc).UTC()
		if targetStart.Before(reEnabledAt.AddDate(0, 0, -30)) {
			return PlanDecision{SkipCode: "stale_after_reenable", SkipMessage: "Устаревший срок ТО до повторного включения опции"}
		}
	}
	if scheduledFor.Before(now) {
		scheduledFor = now.UTC()
	}
	return PlanDecision{
		ShouldSchedule:  true,
		ScheduledFor:    scheduledFor,
		CycleKey:        cycleKey,
		TriggerReason:   triggerReason,
		ExpectedEventAt: expectedAt,
	}
}

func nextSendSlot(now time.Time, sendHour int, loc *time.Location) time.Time {
	local := now.In(loc)
	slot := time.Date(local.Year(), local.Month(), local.Day(), sendHour, 0, 0, 0, loc)
	if !local.Before(slot) {
		return now.UTC()
	}
	return slot.UTC()
}

// DeferredWorkBasis holds the current evaluated state of one car_recommendation.
type DeferredWorkBasis struct {
	RecommendationID id.ID
	State            string // recommendation.State ("actual", "offered", "agreed", "done", "declined", "withdrawn")
	Quantity         types.Quantity
	DoneQuantity     types.Quantity
	Urgent           bool
	Since            types.Date
	RemindOn         *types.Date // optional explicit follow-up date
	LastActualAt     time.Time   // timestamp of latest renewal/actualization (distinguishes cycle after restore/reopen)
	VehicleID        *id.ID
	ProprietorID     *id.ID
	HasActiveBooking bool
}

// RemainingQuantity returns the positive unfinished remainder (0 when Quantity==0
// for qualitative inspection findings, or when fully completed).
func (b DeferredWorkBasis) RemainingQuantity() types.Quantity {
	if b.Quantity <= 0 {
		return 0
	}
	if b.DoneQuantity >= b.Quantity {
		return 0
	}
	return b.Quantity - b.DoneQuantity
}

// EvaluateDeferredWork decides whether an actual deferred recommendation should
// be reminded, using RemindOn when specified or rule intervals otherwise.
func EvaluateDeferredWork(rule Rule, b DeferredWorkBasis, now time.Time, tenantLoc *time.Location, reEnabledAt *time.Time) PlanDecision {
	if !rule.Enabled || rule.Kind != KindDeferredWork {
		return PlanDecision{SkipCode: "rule_disabled", SkipMessage: "Правило отключено"}
	}
	switch b.State {
	case "actual":
	case "offered":
		return PlanDecision{SkipCode: "recommendation_offered", SkipMessage: "Работа уже предложена в заявке на ремонт"}
	case "agreed":
		return PlanDecision{SkipCode: "recommendation_agreed", SkipMessage: "Работа согласована клиентом"}
	case "done":
		return PlanDecision{SkipCode: "recommendation_done", SkipMessage: "Работа уже выполнена"}
	case "declined":
		return PlanDecision{SkipCode: "recommendation_declined", SkipMessage: "Клиент отказался от работы"}
	case "withdrawn":
		return PlanDecision{SkipCode: "recommendation_withdrawn", SkipMessage: "Рекомендация снята"}
	default:
		return PlanDecision{SkipCode: "recommendation_inactive", SkipMessage: "Рекомендация неактуальна"}
	}
	if b.Quantity > 0 && b.RemainingQuantity() <= 0 {
		return PlanDecision{SkipCode: "recommendation_done", SkipMessage: "Остаток к выполнению отсутствует"}
	}
	if rule.StopOnBooked && b.HasActiveBooking {
		return PlanDecision{SkipCode: "already_booked", SkipMessage: "По автомобилю уже есть активная запись"}
	}

	loc := rule.ResolveLocation("", tenantLoc)
	var targetDay types.Date
	triggerReason := "deferred"
	if b.RemindOn != nil && !b.RemindOn.IsZero() {
		targetDay = *b.RemindOn
		triggerReason = "remind_date"
	} else {
		interval := rule.DeferIntervalDays
		if b.Urgent {
			interval = rule.UrgentIntervalDays
			triggerReason = "urgent_deferred"
		}
		baseDay := b.Since
		if baseDay.IsZero() {
			baseDay = types.DateOf(now, loc)
		}
		targetDay = baseDay.AddDays(interval)
	}

	y, m, d := targetDay.Start(time.UTC).Date()
	scheduledUTC := time.Date(y, m, d, rule.SendHour, 0, 0, 0, loc).UTC()
	if reEnabledAt != nil && scheduledUTC.Before(reEnabledAt.AddDate(0, 0, -30)) {
		return PlanDecision{SkipCode: "stale_after_reenable", SkipMessage: "Устаревшее напоминание по отложенной работе до повторного включения опции"}
	}
	if scheduledUTC.Before(now) {
		scheduledUTC = now.UTC()
	}

	actualStamp := int64(0)
	if !b.LastActualAt.IsZero() {
		actualStamp = b.LastActualAt.UTC().Unix()
	}
	cycleKey := "def:" + targetDay.String() + ":rem" + strconv.FormatInt(int64(b.RemainingQuantity()), 10) + ":a" + strconv.FormatInt(actualStamp, 10)
	exp := targetDay.Start(loc).UTC()
	return PlanDecision{
		ShouldSchedule:  true,
		ScheduledFor:    scheduledUTC,
		CycleKey:        cycleKey,
		TriggerReason:   triggerReason,
		ExpectedEventAt: &exp,
	}
}
