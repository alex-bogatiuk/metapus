// Package dossier defines the client and vehicle dossier domain models,
// validation rules, and ownership-transfer privacy boundaries.
package dossier

import (
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/choice"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	TrusteeKey   = "client_trustee"
	DocumentKey  = "vehicle_document"
	EquipmentKey = "vehicle_equipment_item"
)

// DocKind classifies a registration, insurance or maintenance document of a car.
type DocKind string

const (
	DocPTS            DocKind = "pts"
	DocSTS            DocKind = "sts"
	DocOSAGO          DocKind = "osago"
	DocKASKO          DocKind = "kasko"
	DocDiagnosticCard DocKind = "diagnostic_card"
	DocServiceBook    DocKind = "service_book"
	DocOther          DocKind = "other"
)

var DocKinds = choice.List[DocKind]{
	{Value: DocPTS, Label: "ПТС / ЭПТС"},
	{Value: DocSTS, Label: "СТС"},
	{Value: DocOSAGO, Label: "ОСАГО"},
	{Value: DocKASKO, Label: "КАСКО"},
	{Value: DocDiagnosticCard, Label: "Диагностическая карта"},
	{Value: DocServiceBook, Label: "Сервисная книжка"},
	{Value: DocOther, Label: "Прочий документ"},
}

// IsOwnerScoped reports whether a document belongs to a specific proprietor
// rather than traveling with the vehicle across ownership changes.
func (k DocKind) IsOwnerScoped() bool {
	switch k {
	case DocPTS, DocDiagnosticCard, DocServiceBook:
		return false
	default:
		return true
	}
}

// Trustee is an authorized person or driver acting on behalf of a client.
type Trustee struct {
	ID             id.ID       `json:"id" db:"id" meta:"type:id"`
	CounterpartyID id.ID       `json:"counterpartyId" db:"counterparty_id" meta:"type:id,label:Клиент"`
	VehicleID      *id.ID      `json:"vehicleId,omitempty" db:"vehicle_id" meta:"type:id,label:Автомобиль"`
	FullName       string      `json:"fullName" db:"full_name" meta:"label:ФИО"`
	Phone          string      `json:"phone" db:"phone" meta:"label:Телефон"`
	Email          string      `json:"email" db:"email" meta:"label:Почта"`
	Relation       string      `json:"relation" db:"relation" meta:"label:Кем приходится"`
	AuthorityDoc   string      `json:"authorityDoc" db:"authority_doc" meta:"label:Доверенность / основание"`
	ValidFrom      *types.Date `json:"validFrom,omitempty" db:"valid_from" meta:"label:Действует с"`
	ValidUntil     *types.Date `json:"validUntil,omitempty" db:"valid_until" meta:"label:Действует по"`
	Active         bool        `json:"active" db:"active" meta:"label:Действует"`
	Notes          string      `json:"notes" db:"notes" meta:"label:Примечание"`
	Version        int         `json:"version" db:"version"`
}

func (t Trustee) GetRLSDimensions() map[string]string {
	return map[string]string{"counterparty": t.CounterpartyID.String()}
}

func (t *Trustee) Validate() error {
	t.FullName = strings.TrimSpace(t.FullName)
	t.Phone = strings.TrimSpace(t.Phone)
	t.Email = strings.TrimSpace(t.Email)
	t.Relation = strings.TrimSpace(t.Relation)
	t.AuthorityDoc = strings.TrimSpace(t.AuthorityDoc)
	t.Notes = strings.TrimSpace(t.Notes)
	if id.IsNil(t.CounterpartyID) {
		return apperror.NewValidation("Выберите клиента").WithDetail("field", "counterpartyId")
	}
	if t.FullName == "" {
		return apperror.NewValidation("Укажите ФИО доверенного лица").WithDetail("field", "fullName")
	}
	if len([]rune(t.FullName)) > 200 {
		return apperror.NewValidation("ФИО доверенного лица слишком длинное").WithDetail("field", "fullName")
	}
	if t.Email != "" {
		if a, err := mail.ParseAddress(t.Email); err != nil || a.Address != t.Email {
			return apperror.NewValidation("Проверьте адрес почты").WithDetail("field", "email")
		}
	}
	if t.ValidFrom != nil && t.ValidUntil != nil && t.ValidUntil.Before(*t.ValidFrom) {
		return apperror.NewValidation("Дата окончания действия раньше даты начала").WithDetail("field", "validUntil")
	}
	return nil
}

// VehicleDocument is a registration, insurance or service document of a vehicle.
type VehicleDocument struct {
	ID             id.ID       `json:"id" db:"id" meta:"type:id"`
	VehicleID      id.ID       `json:"vehicleId" db:"vehicle_id" meta:"type:id,label:Автомобиль"`
	CounterpartyID *id.ID      `json:"counterpartyId,omitempty" db:"counterparty_id" meta:"type:id,label:Владелец"`
	Kind           DocKind     `json:"kind" db:"kind" meta:"label:Вид документа"`
	Number         string      `json:"number" db:"number" meta:"label:Серия и номер"`
	Issuer         string      `json:"issuer" db:"issuer" meta:"label:Кем выдан"`
	IssuedAt       *types.Date `json:"issuedAt,omitempty" db:"issued_at" meta:"label:Дата выдачи"`
	ValidUntil     *types.Date `json:"validUntil,omitempty" db:"valid_until" meta:"label:Действует до"`
	Notes          string      `json:"notes" db:"notes" meta:"label:Примечание"`
	Active         bool        `json:"active" db:"active" meta:"label:Действует"`
	Version        int         `json:"version" db:"version"`
}

func (d VehicleDocument) GetRLSDimensions() map[string]string {
	dims := map[string]string{}
	if d.CounterpartyID != nil {
		dims["counterparty"] = d.CounterpartyID.String()
	}
	return dims
}

func (d *VehicleDocument) Validate() error {
	d.Number = strings.TrimSpace(d.Number)
	d.Issuer = strings.TrimSpace(d.Issuer)
	d.Notes = strings.TrimSpace(d.Notes)
	if id.IsNil(d.VehicleID) {
		return apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	if !DocKinds.Has(d.Kind) {
		return apperror.NewValidation("Выберите вид документа").WithDetail("field", "kind")
	}
	if d.Number == "" {
		return apperror.NewValidation("Укажите серию и номер документа").WithDetail("field", "number")
	}
	if d.IssuedAt != nil && d.ValidUntil != nil && d.ValidUntil.Before(*d.IssuedAt) {
		return apperror.NewValidation("Срок действия документа раньше даты выдачи").WithDetail("field", "validUntil")
	}
	if !d.Kind.IsOwnerScoped() {
		d.CounterpartyID = nil
	}
	return nil
}

// VisibleToOwner reports whether the document may be shown in the context of
// currentOwner. Owner-scoped documents of a previous proprietor are hidden.
func (d VehicleDocument) VisibleToOwner(currentOwner *id.ID) bool {
	if d.CounterpartyID == nil {
		return true
	}
	return currentOwner != nil && *d.CounterpartyID == *currentOwner
}

// InstalledEquipment is additional equipment installed on a vehicle (alarm,
// LPG, preheater, towbar, etc.) that stays with the vehicle across owners.
type InstalledEquipment struct {
	ID            id.ID       `json:"id" db:"id" meta:"type:id"`
	VehicleID     id.ID       `json:"vehicleId" db:"vehicle_id" meta:"type:id,label:Автомобиль"`
	Name          string      `json:"name" db:"name" meta:"label:Наименование"`
	Category      string      `json:"category" db:"category" meta:"label:Категория"`
	SerialNumber  string      `json:"serialNumber" db:"serial_number" meta:"label:Серийный номер"`
	InstalledAt   *types.Date `json:"installedAt,omitempty" db:"installed_at" meta:"label:Дата установки"`
	WarrantyUntil *types.Date `json:"warrantyUntil,omitempty" db:"warranty_until" meta:"label:Гарантия до"`
	WorkOrderID   *id.ID      `json:"workOrderId,omitempty" db:"work_order_id" meta:"type:id,label:Заказ-наряд установки"`
	Notes         string      `json:"notes" db:"notes" meta:"label:Примечание"`
	Active        bool        `json:"active" db:"active" meta:"label:Установлено"`
	Version       int         `json:"version" db:"version"`
}

func (InstalledEquipment) GetRLSDimensions() map[string]string { return map[string]string{} }

func (e *InstalledEquipment) Validate() error {
	e.Name = strings.TrimSpace(e.Name)
	e.Category = strings.TrimSpace(e.Category)
	e.SerialNumber = strings.TrimSpace(e.SerialNumber)
	e.Notes = strings.TrimSpace(e.Notes)
	if id.IsNil(e.VehicleID) {
		return apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	if e.Name == "" {
		return apperror.NewValidation("Укажите наименование оборудования").WithDetail("field", "name")
	}
	if e.InstalledAt != nil && e.WarrantyUntil != nil && e.WarrantyUntil.Before(*e.InstalledAt) {
		return apperror.NewValidation("Дата окончания гарантии раньше даты установки").WithDetail("field", "warrantyUntil")
	}
	return nil
}

// VisitLine is a performed work or installed part in a vehicle's repair history.
type VisitLine struct {
	Role     string         `json:"role"` // work | goods | material
	ItemID   id.ID          `json:"itemId"`
	ItemName string         `json:"itemName"`
	Quantity types.Quantity `json:"quantity"`
	Unit     string         `json:"unit,omitempty"`
	Price    string         `json:"price,omitempty"`
	Total    string         `json:"total,omitempty"`
}

// WorkVisit is one service visit on a vehicle. When PreviousOwner is true,
// all counterparty contacts and financial fields are stripped while preserving
// the technical service history of the vehicle.
type WorkVisit struct {
	OrderID       *id.ID      `json:"orderId,omitempty"`
	Number        string      `json:"number,omitempty"`
	Date          time.Time   `json:"date"`
	VehicleID     id.ID       `json:"vehicleId"`
	VehicleName   string      `json:"vehicleName"`
	Mileage       int         `json:"mileage"`
	RepairKind    string      `json:"repairKind,omitempty"`
	State         string      `json:"state,omitempty"`
	Status        string      `json:"status,omitempty"`
	CustomerID    *id.ID      `json:"customerId,omitempty"`
	Customer      string      `json:"customer,omitempty"`
	Payer         string      `json:"payer,omitempty"`
	Contract      string      `json:"contract,omitempty"`
	TotalAmount   string      `json:"totalAmount,omitempty"`
	Currency      string      `json:"currency,omitempty"`
	PreviousOwner bool        `json:"previousOwner"`
	Works         []VisitLine `json:"works"`
	Parts         []VisitLine `json:"parts"`
}

// MaskVisitForOwner enforces the ownership-transfer privacy boundary:
// repair history stays on the vehicle, while a previous proprietor's identity,
// contacts, contract, prices and totals are never disclosed to the new owner.
func MaskVisitForOwner(v WorkVisit, ownerID *id.ID) WorkVisit {
	out := v
	out.Works = slices.Clone(v.Works)
	out.Parts = slices.Clone(v.Parts)
	if out.Works == nil {
		out.Works = []VisitLine{}
	}
	if out.Parts == nil {
		out.Parts = []VisitLine{}
	}
	if ownerID != nil && v.CustomerID != nil && *ownerID == *v.CustomerID {
		out.PreviousOwner = false
		return out
	}
	out.PreviousOwner = true
	out.OrderID = nil
	out.Number = ""
	out.CustomerID = nil
	out.Customer = ""
	out.Payer = ""
	out.Contract = ""
	out.TotalAmount = ""
	out.Currency = ""
	for i := range out.Works {
		out.Works[i].Price = ""
		out.Works[i].Total = ""
	}
	for i := range out.Parts {
		out.Parts[i].Price = ""
		out.Parts[i].Total = ""
	}
	return out
}

// HistoryMilestone is one point in a vehicle's plate/mileage/ownership timeline.
type HistoryMilestone struct {
	Period        time.Time `json:"period"`
	Plate         string    `json:"plate"`
	Mileage       int       `json:"mileage"`
	ProprietorID  *id.ID    `json:"proprietorId,omitempty"`
	Proprietor    string    `json:"proprietor,omitempty"`
	PreviousOwner bool      `json:"previousOwner"`
}

// MaskHistoryForOwner hides previous owners' names and IDs in a vehicle's
// timeline while keeping dates, plates and mileage milestones intact.
func MaskHistoryForOwner(rows []HistoryMilestone, currentOwner *id.ID) []HistoryMilestone {
	out := make([]HistoryMilestone, len(rows))
	for i, row := range rows {
		m := row
		if m.ProprietorID != nil && (currentOwner == nil || *m.ProprietorID != *currentOwner) {
			m.PreviousOwner = true
			m.ProprietorID = nil
			m.Proprietor = ""
		}
		out[i] = m
	}
	return out
}

// NextServiceValidation validates the next scheduled maintenance parameters.
func ValidateNextService(mileage int, note string) (string, error) {
	note = strings.TrimSpace(note)
	if mileage < 0 {
		return "", apperror.NewValidation("Пробег следующего ТО не может быть отрицательным").WithDetail("field", "nextServiceMileage")
	}
	if len([]rune(note)) > 500 {
		return "", apperror.NewValidation("Примечание к следующему ТО слишком длинное").WithDetail("field", "nextServiceNote")
	}
	return note, nil
}
