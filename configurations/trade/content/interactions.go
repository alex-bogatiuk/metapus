package content

import (
	"context"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/interaction"
	repo "github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/interaction_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const _inbox = "customer_events"

type eventPolicy struct {
	interaction.Event
	Note    string `db:"note" json:"note" meta:"label:Заметки"`
	History string `db:"history" json:"history" meta:"label:История"`
}
type contactPolicy struct {
	interaction.Contact
	History string `db:"history" json:"history" meta:"label:История"`
}

type eventParams struct {
	EventID        *id.ID     `json:"eventId,omitempty" meta:"type:id,label:Обращение"`
	OrganizationID *id.ID     `json:"organizationId,omitempty" meta:"type:id,label:Организация"`
	CustomerID     *id.ID     `json:"customerId,omitempty" meta:"type:id,label:Клиент"`
	EmployeeID     *id.ID     `json:"employeeId,omitempty" meta:"type:id,label:Ответственный"`
	ContactID      *id.ID     `json:"contactId,omitempty" meta:"type:id,label:Контакт"`
	Before         *id.ID     `json:"before,omitempty" meta:"type:id,label:Продолжение списка"`
	Version        int        `json:"version,omitempty" meta:"label:Версия"`
	Action         string     `json:"action,omitempty" meta:"label:Действие" binding:"max=30"`
	Query          string     `json:"query,omitempty" meta:"label:Поиск" binding:"max=200"`
	Filter         string     `json:"filter,omitempty" meta:"label:Состояние" binding:"max=20"`
	Channel        string     `json:"channel,omitempty" meta:"label:Канал" binding:"max=20"`
	Source         string     `json:"source,omitempty" meta:"label:Источник" binding:"max=120"`
	MessageID      string     `json:"messageId,omitempty" meta:"label:Внешний номер" binding:"max=300"`
	Caller         string     `json:"caller,omitempty" meta:"label:Имя" binding:"max=200"`
	Phone          string     `json:"phone,omitempty" meta:"label:Телефон" binding:"max=60"`
	Email          string     `json:"email,omitempty" meta:"label:Почта" binding:"max=254"`
	Subject        string     `json:"subject,omitempty" meta:"label:Суть обращения" binding:"max=4000"`
	Goal           string     `json:"goal,omitempty" meta:"label:Цель" binding:"max=500"`
	DueAt          *time.Time `json:"dueAt,omitempty" meta:"label:Срок"`
	Note           string     `json:"note,omitempty" meta:"label:Заметка" binding:"max=4000"`
	Result         string     `json:"result,omitempty" meta:"label:Результат" binding:"max=1000"`
	Refusal        string     `json:"refusal,omitempty" meta:"label:Причина отказа" binding:"max=500"`
	Principal      bool       `json:"principal,omitempty" meta:"label:Сам клиент"`
	Decision       string     `json:"decision,omitempty" meta:"label:Согласие на рассылку" binding:"max=20"`
}

func registerInteractions(reg *registry.Registry) {
	registry.ProcessingPolicy[eventPolicy](reg, interaction.EventKey, "Обращение клиента", _inbox)
	registry.ProcessingPolicy[contactPolicy](reg, interaction.ContactKey, "Контакт клиента", _inbox)
	reg.RegisterProcessing(registry.Processing[eventParams]{
		Key: _inbox, Label: "Обращения клиентов", Subsystem: "Продажи", Description: "Регистрация, назначение ответственных и история общения с клиентом.",
		Commands: []processing.Command[eventParams]{
			{Key: "list", Label: "Найти обращения", Preview: eventList},
			{Key: "open", Label: "Открыть обращение", Preview: eventDetail},
			{Key: "find", Label: "Найти в справочнике", Preview: eventLookup},
			{Key: "register", Label: "Зарегистрировать", Restricted: true, Run: registerEvent, Recheck: recheckEvent},
			{Key: "change", Label: "Обработать обращение", Restricted: true, Run: changeEvent, Recheck: recheckEvent},
			{Key: "contacts", Label: "Контакты и согласия", Restricted: true, Preview: contactList, Run: changeContact, Recheck: recheckContact},
		}})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleManager, Grants: []string{"processing:customer_events:run", "processing:customer_events:register", "processing:customer_events:change", "processing:customer_events:contacts"}})
}

// Never cache a preview or personal data in an idempotency response.
func receipt(key id.ID) (processing.Result, error) {
	return processing.Output("Записано", interactionReceipt{key})
}

type interactionReceipt struct {
	ID id.ID `json:"id"`
}

func recheckEvent(ctx context.Context, _ eventParams, result processing.Result) error {
	var saved interactionReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	_, err := getEvent(ctx, &saved.ID)
	return err
}
func recheckContact(ctx context.Context, p eventParams, result processing.Result) error {
	var saved interactionReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	if p.OrganizationID == nil || p.CustomerID == nil {
		return unavailable()
	}
	c, err := repo.Contact(ctx, *p.OrganizationID, *p.CustomerID, saved.ID)
	if err != nil {
		return err
	}
	return contactAccess(ctx, c, "read")
}

func registerEvent(ctx context.Context, p eventParams) (processing.Result, error) {
	var out processing.Result
	if p.OrganizationID == nil {
		return out, apperror.NewValidation("Выберите организацию")
	}
	e := interaction.Event{OrganizationID: *p.OrganizationID, CustomerID: p.CustomerID, Caller: p.Caller, Phone: p.Phone, Email: p.Email, Subject: p.Subject, Channel: p.Channel}
	if err := e.Register(time.Now().UTC()); err != nil {
		return out, err
	}
	if err := authorizeEventWrite(ctx, e, "create"); err != nil {
		return out, err
	}
	source, message := strings.TrimSpace(p.Source), strings.TrimSpace(p.MessageID)
	if source != "" || message != "" || p.Source != "" || p.MessageID != "" {
		if source == "" || message == "" {
			return out, apperror.NewValidation("Для входящего сообщения нужны источник и идентификатор")
		}
		key, err := repo.Reserve(ctx, source, message, e.ID)
		if err != nil {
			return out, err
		}
		if key != e.ID {
			v, err := getEvent(ctx, &key)
			if err != nil {
				return out, err
			}
			if v.OrganizationID != e.OrganizationID {
				return out, unavailable()
			}
			return receipt(key)
		}
	}
	return saveInteraction(ctx, e, "", time.Now().UTC(), "register", "")
}

func changeEvent(ctx context.Context, p eventParams) (processing.Result, error) {
	var out processing.Result
	v, err := getEvent(ctx, p.EventID)
	if err != nil {
		return out, err
	}
	e := v.Event
	previousState := e.State
	if err := authorizeEventWrite(ctx, e, "update"); err != nil {
		return out, err
	}
	if p.Version != e.Version {
		return out, apperror.NewConcurrentModification("Обращение", e.ID)
	}
	if p.Action == "note" && (!allows(ctx, interaction.EventKey, "write", "note") || !allows(ctx, interaction.EventKey, "read", "note", "history")) {
		return out, unavailable()
	}
	now := time.Now().UTC()
	if err := e.Apply(interaction.Change{Action: p.Action, EmployeeID: p.EmployeeID, CustomerID: p.CustomerID, ContactID: p.ContactID, Goal: p.Goal, DueAt: p.DueAt, Note: p.Note, Result: p.Result, Refusal: p.Refusal}, now); err != nil {
		return out, err
	}
	if err := authorizeEventWrite(ctx, e, "update"); err != nil {
		return out, err
	}
	var detail string
	switch p.Action {
	case "note":
		detail = strings.TrimSpace(p.Note)
	case "assign":
		detail = e.EmployeeID.String()
	case "plan":
		detail = e.Goal + " · " + e.DueAt.Format(time.RFC3339)
	case "done", "cancelled":
		detail = e.Result
	case "refused":
		detail = e.Refusal
	}
	return saveInteraction(ctx, e, previousState, now, p.Action, detail)
}

func saveInteraction(ctx context.Context, e interaction.Event, previousState string, at time.Time, action, detail string) (processing.Result, error) {
	if err := repo.SaveEventTransition(ctx, e, previousState, at); err != nil {
		return processing.Result{}, err
	}
	if err := repo.Record(ctx, interaction.EventKey, e.ID, e.Version, action, detail); err != nil {
		return processing.Result{}, err
	}
	return receipt(e.ID)
}

func changeContact(ctx context.Context, p eventParams) (processing.Result, error) {
	var out processing.Result
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return out, err
	}
	if p.CustomerID == nil || p.OrganizationID == nil {
		return out, apperror.NewValidation("Выберите организацию и клиента")
	}
	c := interaction.Contact{ID: id.New(), CustomerID: *p.CustomerID, OrganizationID: *p.OrganizationID, Principal: p.Principal}
	op := "create"
	if p.ContactID != nil {
		op = "update"
		var err error
		c, err = repo.Contact(ctx, c.OrganizationID, c.CustomerID, *p.ContactID)
		if err != nil {
			return out, err
		}
		if err := contactAccess(ctx, c, op); err != nil {
			return out, err
		}
	}
	if c.Version != p.Version {
		return out, apperror.NewConcurrentModification("Контакт", c.ID)
	}
	var detail string
	if p.Action == "edit" {
		if err := c.Edit(p.Caller, p.Phone, p.Email); err != nil {
			return out, err
		}
	} else {
		if op == "create" {
			return out, apperror.NewValidation("Сначала запишите контакт")
		}
		if err := c.Communication(p.Action, p.Channel, p.Decision); err != nil {
			return out, err
		}
		detail = p.Channel
		if p.Action == "consent" {
			detail += " " + p.Decision
		}
	}
	if err := contactAccess(ctx, c, op); err != nil {
		return out, err
	}
	if err := repo.SaveContact(ctx, c); err != nil {
		return out, err
	}
	if err := repo.Record(ctx, interaction.ContactKey, c.ID, c.Version, p.Action, detail); err != nil {
		return out, err
	}
	return receipt(c.ID)
}
