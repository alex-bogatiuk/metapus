// Package interaction owns the customer queue. An event keeps its original
// evidence even after an operator identifies the caller.
package interaction

import (
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

const (
	EventKey   = "customer_event"
	ContactKey = "customer_contact"
)

type Event struct {
	ID             id.ID      `json:"id" db:"id" meta:"type:id"`
	OrganizationID id.ID      `json:"organizationId" db:"organization_id" meta:"type:id,label:Организация"`
	CreatedAt      time.Time  `json:"createdAt" db:"created_at" meta:"label:Регистрация"`
	Channel        string     `json:"channel" db:"channel" meta:"label:Канал"`
	Caller         string     `json:"caller" db:"caller" meta:"label:Имя"`
	Phone          string     `json:"phone" db:"phone" meta:"label:Телефон"`
	Email          string     `json:"email" db:"email" meta:"label:Почта"`
	Subject        string     `json:"subject" db:"subject" meta:"label:Обращение"`
	CustomerID     *id.ID     `json:"customerId" db:"customer_id" meta:"type:id,label:Клиент"`
	ContactID      *id.ID     `json:"contactId" db:"contact_id" meta:"type:id,label:Контактное лицо"`
	EmployeeID     *id.ID     `json:"employeeId" db:"employee_id" meta:"type:id,label:Ответственный"`
	Goal           string     `json:"goal" db:"goal" meta:"label:Цель"`
	DueAt          *time.Time `json:"dueAt" db:"due_at" meta:"label:Срок"`
	State          string     `json:"state" db:"state" meta:"label:Состояние"`
	Result         string     `json:"result" db:"result" meta:"label:Результат"`
	Refusal        string     `json:"refusal" db:"refusal" meta:"label:Причина отказа"`
	Version        int        `json:"version" db:"version"`
}

func (e Event) GetRLSDimensions() map[string]string {
	d := map[string]string{"organization": e.OrganizationID.String()}
	if e.CustomerID != nil {
		d["counterparty"] = e.CustomerID.String()
	}
	if e.EmployeeID != nil {
		d["employee"] = e.EmployeeID.String()
	}
	return d
}

func (e *Event) Register(now time.Time) error {
	e.Caller, e.Phone, e.Email, e.Subject = strings.TrimSpace(e.Caller), strings.TrimSpace(e.Phone), strings.TrimSpace(e.Email), strings.TrimSpace(e.Subject)
	if id.IsNil(e.OrganizationID) || !slices.Contains([]string{"phone", "meeting", "email", "sms", "chat"}, e.Channel) {
		return apperror.NewValidation("Укажите организацию и канал обращения")
	}
	if e.Caller+e.Phone+e.Email+e.Subject == "" {
		return apperror.NewValidation("Запишите суть обращения или данные для связи")
	}
	e.ID, e.CreatedAt, e.State, e.Version = id.New(), now, "open", 1
	return nil
}

type Change struct {
	Action, Goal, Note, Result, Refusal string
	EmployeeID, CustomerID, ContactID   *id.ID
	DueAt                               *time.Time
}

func (e *Event) Apply(c Change, now time.Time) error {
	if e.State != "open" && c.Action != "note" && c.Action != "link" && c.Action != "person" {
		return apperror.NewValidation("Обращение уже закрыто")
	}
	switch c.Action {
	case "assign":
		if c.EmployeeID == nil || id.IsNil(*c.EmployeeID) || e.EmployeeID != nil && *e.EmployeeID == *c.EmployeeID {
			return apperror.NewValidation("Выберите другого ответственного")
		}
		e.EmployeeID = c.EmployeeID
	case "link":
		if e.CustomerID != nil || c.CustomerID == nil || id.IsNil(*c.CustomerID) {
			return apperror.NewValidation("Выберите клиента для непривязанного обращения")
		}
		e.CustomerID = c.CustomerID
	case "person":
		if e.CustomerID == nil || c.ContactID == nil || id.IsNil(*c.ContactID) {
			return apperror.NewValidation("Выберите контактное лицо клиента")
		}
		e.ContactID = c.ContactID
	case "note":
		if strings.TrimSpace(c.Note) == "" {
			return apperror.NewValidation("Введите заметку")
		}
	case "plan":
		if strings.TrimSpace(c.Goal) == "" || c.DueAt == nil || !c.DueAt.After(now) {
			return apperror.NewValidation("Укажите цель и будущий срок")
		}
		e.Goal, e.DueAt = strings.TrimSpace(c.Goal), c.DueAt
	case "done", "refused", "cancelled":
		if c.Action != "cancelled" && e.EmployeeID == nil {
			return apperror.NewValidation("Сначала назначьте ответственного")
		}
		if c.Action == "done" && strings.TrimSpace(c.Result) == "" {
			return apperror.NewValidation("Запишите результат")
		}
		if c.Action == "refused" && strings.TrimSpace(c.Refusal) == "" {
			return apperror.NewValidation("Укажите причину отказа")
		}
		if c.Action == "refused" {
			e.Refusal = strings.TrimSpace(c.Refusal)
		}
		e.State, e.Result = c.Action, strings.TrimSpace(c.Result)
	default:
		return apperror.NewValidation("Неизвестное действие с обращением")
	}
	e.Version++
	return nil
}

type Contact struct {
	ID             id.ID  `json:"id" db:"id" meta:"type:id"`
	OrganizationID id.ID  `json:"organizationId" db:"organization_id" meta:"type:id,label:Организация"`
	CustomerID     id.ID  `json:"customerId" db:"customer_id" meta:"type:id,label:Клиент"`
	Principal      bool   `json:"principal" db:"principal" meta:"label:Сам клиент"`
	Name           string `json:"name" db:"name" meta:"label:Контактное лицо"`
	Phone          string `json:"phone" db:"phone" meta:"label:Телефон"`
	Email          string `json:"email" db:"email" meta:"label:Почта"`
	Preferred      string `json:"preferred" db:"preferred" meta:"label:Предпочтительный канал"`
	PhoneConsent   string `json:"phoneConsent" db:"phone_consent" meta:"label:Согласие на звонки"`
	EmailConsent   string `json:"emailConsent" db:"email_consent" meta:"label:Согласие на письма"`
	SMSConsent     string `json:"smsConsent" db:"sms_consent" meta:"label:Согласие на SMS"`
	Version        int    `json:"version" db:"version"`
}

func (c Contact) GetRLSDimensions() map[string]string {
	return map[string]string{"organization": c.OrganizationID.String(), "counterparty": c.CustomerID.String()}
}

func (c *Contact) Edit(name, phone, email string) error {
	name, phone, email = strings.TrimSpace(name), strings.TrimSpace(phone), strings.TrimSpace(email)
	if c.Principal && name != "" || !c.Principal && name == "" {
		return apperror.NewValidation("Проверьте имя контактного лица")
	}
	if email != "" {
		if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
			return apperror.NewValidation("Проверьте адрес почты")
		}
	}
	// A replacement address must never inherit an opt-in.
	if c.Phone != phone {
		c.PhoneConsent, c.SMSConsent = "", ""
		if c.Preferred != "email" {
			c.Preferred = ""
		}
	}
	if c.Email != email {
		c.EmailConsent = ""
		if c.Preferred == "email" {
			c.Preferred = ""
		}
	}
	c.Name, c.Phone, c.Email = name, phone, email
	c.Version++
	return nil
}

func (c *Contact) Communication(action, channel, decision string) error {
	var value *string
	switch channel {
	case "phone":
		value = &c.PhoneConsent
	case "sms":
		value = &c.SMSConsent
	case "email":
		value = &c.EmailConsent
	case "":
		if action == "prefer" {
			c.Preferred = ""
			c.Version++
			return nil
		}
	}
	if value == nil || (channel == "email" && c.Email == "" || channel != "email" && c.Phone == "") {
		return apperror.NewValidation("Сначала укажите адрес или телефон для этого канала")
	}
	switch action {
	case "prefer":
		c.Preferred = channel
	case "consent":
		valid := decision == "granted" || decision == "denied" || decision == "revoked" && *value == "granted"
		if !valid || decision == *value {
			return apperror.NewValidation("Проверьте изменение согласия")
		}
		*value = decision
	default:
		return apperror.NewValidation("Неизвестное действие с контактом")
	}
	c.Version++
	return nil
}
