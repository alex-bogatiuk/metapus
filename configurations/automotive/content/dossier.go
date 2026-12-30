package content

import (
	"context"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/dossier"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/dossier_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// ClientDossier is the processing «Досье клиента и автомобиля»: bidirectional
// client/vehicle search, full client & vehicle dossier with ownership-transfer
// privacy boundaries, interaction-to-request transition, trustees, vehicle
// documents, installed equipment and next scheduled maintenance.
const ClientDossier = "client_dossier"

const _codeEventRequestExists = "AUTO_EVENT_REQUEST_EXISTS"

type dossierParams struct {
	// Search & views.
	Query          string `json:"query,omitempty" meta:"label:Поиск" binding:"omitempty,max=200"`
	CustomerID     *id.ID `json:"customerId,omitempty" meta:"label:Клиент,ref:counterparty"`
	VehicleID      *id.ID `json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	OrganizationID *id.ID `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`

	// Interaction -> repair request transition.
	EventID        *id.ID `json:"eventId,omitempty" meta:"type:id,label:Обращение"`
	ClientName     string `json:"clientName,omitempty" meta:"label:Имя клиента" binding:"omitempty,max=200"`
	Phone          string `json:"phone,omitempty" meta:"label:Телефон" binding:"omitempty,max=60"`
	Model          string `json:"model,omitempty" meta:"label:Марка и модель" binding:"omitempty,max=200"`
	VIN            string `json:"vin,omitempty" meta:"label:VIN или его часть" binding:"omitempty,max=32"`
	VehicleModelID *id.ID `json:"vehicleModelId,omitempty" meta:"label:Модель для подбора,ref:vehicle_model"`
	TrimID         *id.ID `json:"trimId,omitempty" meta:"label:Комплектация,ref:vehicle_trim"`
	AdvisorID      *id.ID `json:"advisorId,omitempty" meta:"label:Мастер-приёмщик,ref:employee"`
	ReasonID       *id.ID `json:"reasonId,omitempty" meta:"label:Типовая причина,ref:repair_reason"`
	Complaint      string `json:"complaint,omitempty" meta:"label:Описание обращения" binding:"omitempty,max=2000"`

	// Record mutations (trustee / vehicle document / installed equipment / next service).
	RecordID           *id.ID          `json:"recordId,omitempty" meta:"type:id,label:Запись"`
	Version            int             `json:"version,omitempty" meta:"label:Версия"`
	FullName           string          `json:"fullName,omitempty" meta:"label:ФИО" binding:"omitempty,max=200"`
	Email              string          `json:"email,omitempty" meta:"label:Почта" binding:"omitempty,max=254"`
	Relation           string          `json:"relation,omitempty" meta:"label:Кем приходится" binding:"omitempty,max=120"`
	AuthorityDoc       string          `json:"authorityDoc,omitempty" meta:"label:Доверенность / основание" binding:"omitempty,max=200"`
	ValidFrom          *types.Date     `json:"validFrom,omitempty" meta:"label:Действует с"`
	ValidUntil         *types.Date     `json:"validUntil,omitempty" meta:"label:Действует по"`
	Active             *bool           `json:"active,omitempty" meta:"label:Действует"`
	Notes              string          `json:"notes,omitempty" meta:"label:Примечание" binding:"omitempty,max=1000"`
	DocKind            dossier.DocKind `json:"docKind,omitempty" meta:"label:Вид документа" binding:"omitempty,max=32"`
	Number             string          `json:"number,omitempty" meta:"label:Серия и номер" binding:"omitempty,max=120"`
	Issuer             string          `json:"issuer,omitempty" meta:"label:Кем выдан" binding:"omitempty,max=250"`
	IssuedAt           *types.Date     `json:"issuedAt,omitempty" meta:"label:Дата выдачи"`
	Name               string          `json:"name,omitempty" meta:"label:Наименование" binding:"omitempty,max=200"`
	Category           string          `json:"category,omitempty" meta:"label:Категория" binding:"omitempty,max=120"`
	SerialNumber       string          `json:"serialNumber,omitempty" meta:"label:Серийный номер" binding:"omitempty,max=120"`
	InstalledAt        *types.Date     `json:"installedAt,omitempty" meta:"label:Дата установки"`
	WarrantyUntil      *types.Date     `json:"warrantyUntil,omitempty" meta:"label:Гарантия до"`
	WorkOrderID        *id.ID          `json:"workOrderId,omitempty" meta:"label:Заказ-наряд установки,ref:work_order"`
	NextServiceDate    *types.Date     `json:"nextServiceDate,omitempty" meta:"label:Дата следующего ТО"`
	NextServiceMileage *int            `json:"nextServiceMileage,omitempty" meta:"label:Пробег следующего ТО (км)"`
	NextServiceNote    string          `json:"nextServiceNote,omitempty" meta:"label:Примечание к ТО" binding:"omitempty,max=500"`
}

type dossierService struct {
	service    func(context.Context) (bool, error)
	workOrders func(context.Context) (bool, error)
	scheduling func(context.Context) (bool, error)
	vehicles   *registry.AutoCatalog[vehicle.Vehicle, *vehicle.Vehicle]
	requests   *requestDocuments
}

func registerDossier(reg *registry.Registry, vehicles *registry.AutoCatalog[vehicle.Vehicle, *vehicle.Vehicle], requests *requestDocuments) {
	registerChoices(dossier.DocKinds)
	registry.ProcessingPolicy[dossier.Trustee](reg, dossier.TrusteeKey, "Доверенное лицо", ClientDossier)
	registry.ProcessingPolicy[dossier.VehicleDocument](reg, dossier.DocumentKey, "Документ автомобиля", ClientDossier)
	registry.ProcessingPolicy[dossier.InstalledEquipment](reg, dossier.EquipmentKey, "Оборудование автомобиля", ClientDossier)

	svc := &dossierService{
		service:    registry.HoldOption(reg, AutoService),
		workOrders: registry.HoldOption(reg, trade.WorkOrders),
		scheduling: registry.HoldOption(reg, trade.ResourceScheduling),
		vehicles:   vehicles,
		requests:   requests,
	}
	reg.RegisterProcessing(registry.Processing[dossierParams]{
		Key: ClientDossier, Label: "Досье клиента и автомобиля", Subsystem: "Продажи",
		Description: "Поиск клиента и автомобиля в обе стороны, машины, доверенные лица, документы, работы, оборудование, следующее ТО и переход из обращения в заявку.",
		Commands: []processing.Command[dossierParams]{
			{Key: "search", Label: "Найти клиента или автомобиль", Preview: svc.search},
			{Key: "customer", Label: "Открыть досье клиента", Preview: svc.customer},
			{Key: "vehicle", Label: "Открыть досье автомобиля", Preview: svc.vehicle},
			{Key: "event_status", Label: "Проверить заявку по обращению", Preview: svc.eventStatus},
			{Key: "create_request", Label: "Оформить заявку из обращения", Restricted: true, Run: svc.createRequest, Recheck: svc.recheckRequest},
			{Key: "save_trustee", Label: "Сохранить доверенное лицо", Restricted: true, Run: svc.saveTrustee, Recheck: svc.recheckTrustee},
			{Key: "save_vehicle_document", Label: "Сохранить документ автомобиля", Restricted: true, Run: svc.saveDocument, Recheck: svc.recheckDocument},
			{Key: "save_equipment", Label: "Сохранить оборудование", Restricted: true, Run: svc.saveEquipment, Recheck: svc.recheckEquipment},
			{Key: "set_next_service", Label: "Обновить следующее ТО и гарантию", Restricted: true, Run: svc.setNextService, Recheck: svc.recheckVehicle},
		},
	})
}

type dossierReceipt struct {
	ID     id.ID  `json:"id"`
	Number string `json:"number,omitempty"`
}

func (s *dossierService) recheckRequest(ctx context.Context, _ dossierParams, result processing.Result) error {
	var saved dossierReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	_, err := s.requests.ReadForProcessing(ctx, ClientDossier, saved.ID, false)
	return err
}

func (s *dossierService) recheckTrustee(ctx context.Context, _ dossierParams, result processing.Result) error {
	var saved dossierReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	t, err := dossier_repo.TrusteeByID(ctx, saved.ID)
	if err != nil {
		return err
	}
	return dossierRecordAccess(ctx, dossier.TrusteeKey, t, "read", trusteeFields...)
}

func (s *dossierService) recheckDocument(ctx context.Context, _ dossierParams, result processing.Result) error {
	var saved dossierReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	d, err := dossier_repo.DocumentByID(ctx, saved.ID)
	if err != nil {
		return err
	}
	if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, &d.VehicleID) {
		return apperror.NewForbidden("Нет доступа к автомобилю")
	}
	return dossierRecordAccess(ctx, dossier.DocumentKey, d, "read", documentFields...)
}

func (s *dossierService) recheckEquipment(ctx context.Context, _ dossierParams, result processing.Result) error {
	var saved dossierReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	e, err := dossier_repo.EquipmentByID(ctx, saved.ID)
	if err != nil {
		return err
	}
	if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, &e.VehicleID) {
		return apperror.NewForbidden("Нет доступа к автомобилю")
	}
	return dossierRecordAccess(ctx, dossier.EquipmentKey, e, "read", equipmentFields...)
}

func (s *dossierService) recheckVehicle(ctx context.Context, _ dossierParams, result processing.Result) error {
	var saved dossierReceipt
	if err := json.Unmarshal(result.Data, &saved); err != nil {
		return err
	}
	if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, &saved.ID) {
		return apperror.NewForbidden("Нет доступа к автомобилю")
	}
	return nil
}

// createRequest creates a repair request directly from a customer interaction
// under the auto_service option, preventing duplicates with an advisory lock.
func (s *dossierService) createRequest(ctx context.Context, p dossierParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	on, err := s.service(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	if !on {
		return processing.Result{}, apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Чтобы оформить заявку на ремонт, включите опцию «Автосервис»")
	}
	if p.EventID == nil || id.IsNil(*p.EventID) {
		return processing.Result{}, apperror.NewValidation("Выберите обращение клиента").WithDetail("field", "eventId")
	}
	ev, err := trade.ReadInteraction(ctx, *p.EventID)
	if err != nil {
		return processing.Result{}, err
	}
	if ev.State == "cancelled" || ev.State == "refused" {
		return processing.Result{}, apperror.NewValidation("По отменённому или отклонённому обращению нельзя оформить заявку на ремонт")
	}
	if err := dossier_repo.LockEvent(ctx, ev.ID); err != nil {
		return processing.Result{}, err
	}
	if existing, found, err := dossier_repo.ActiveEventRequest(ctx, ev.ID); err != nil {
		return processing.Result{}, err
	} else if found {
		msg := "По этому обращению уже оформлена заявка на ремонт"
		if vehicle_repo.Readable(ctx, request.Definition.Key, &existing.RepairRequestID, "number") && existing.Number != "" {
			msg += " № " + existing.Number
		}
		return processing.Result{}, apperror.NewConflict(msg).WithDetail("code", _codeEventRequestExists)
	}

	orgID := ev.OrganizationID
	r := &request.RepairRequest{
		Document:       entity.NewDocument(),
		OrganizationID: &orgID,
		ClientName:     firstText(p.ClientName, ev.Person, ev.Caller, ev.Customer),
		Phone:          firstText(p.Phone, ev.Phone),
		Model:          strings.TrimSpace(p.Model),
		VIN:            strings.TrimSpace(p.VIN),
		VehicleID:      p.VehicleID,
		ModelID:        p.VehicleModelID,
		TrimID:         p.TrimID,
		AdvisorID:      first(p.AdvisorID, ev.EmployeeID),
	}

	if r.VehicleID != nil {
		if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, r.VehicleID, "name", "vin", "model_id", "trim_id") {
			return processing.Result{}, apperror.NewForbidden("Нет доступа к выбранному автомобилю")
		}
		card, err := vehicle_repo.CardOf(ctx, *r.VehicleID)
		if err != nil {
			return processing.Result{}, err
		}
		r.Model = firstText(r.Model, card.Name)
		if r.VIN == "" {
			r.VIN = card.VIN
		}
		if r.ModelID == nil {
			r.ModelID = card.ModelID
		}
		if r.TrimID == nil {
			r.TrimID = card.TrimID
		}
	}

	if ev.CustomerID != nil && (r.ClientName == "" || r.Phone == "") && vehicle_repo.Readable(ctx, "counterparty", ev.CustomerID, "name", "phone") {
		name, phone, err := vehicle_repo.Contact(ctx, *ev.CustomerID)
		if err != nil {
			return processing.Result{}, err
		}
		r.ClientName = firstText(r.ClientName, name)
		r.Phone = firstText(r.Phone, phone)
	}

	complaint := firstText(p.Complaint, ev.Subject)
	if complaint != "" || p.ReasonID != nil {
		r.Reasons = []request.Reason{{
			LineID:     id.New(),
			LineNo:     1,
			ReasonCode: 1,
			ReasonID:   p.ReasonID,
			Complaint:  complaint,
			Source:     request.FromClient,
		}}
	}

	audit.EnrichCreatedByDirect(ctx, &r.CreatedBy, &r.UpdatedBy)
	if err := s.requests.CreateAndPostForProcessing(ctx, ClientDossier, r); err != nil {
		return processing.Result{}, err
	}
	if err := dossier_repo.LinkEventRequest(ctx, ev.ID, r.ID); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Заявка на ремонт оформлена", dossierReceipt{ID: r.ID, Number: r.Number})
}

func (s *dossierService) saveTrustee(ctx context.Context, p dossierParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.CustomerID == nil || id.IsNil(*p.CustomerID) {
		return processing.Result{}, apperror.NewValidation("Выберите клиента").WithDetail("field", "customerId")
	}
	if !vehicle_repo.Readable(ctx, "counterparty", p.CustomerID, "name") {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к карточке клиента")
	}
	if p.VehicleID != nil {
		if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, p.VehicleID, "name", "proprietor_id") {
			return processing.Result{}, apperror.NewForbidden("Нет доступа к выбранному автомобилю")
		}
		card, err := vehicle_repo.CardOf(ctx, *p.VehicleID)
		if err != nil {
			return processing.Result{}, err
		}
		if card.Owner != nil && *card.Owner != *p.CustomerID {
			return processing.Result{}, apperror.NewValidation("Автомобиль принадлежит другому владельцу").WithDetail("field", "vehicleId")
		}
	}

	var t dossier.Trustee
	op := "create"
	if p.RecordID != nil && !id.IsNil(*p.RecordID) {
		op = "update"
		var err error
		t, err = dossier_repo.TrusteeByID(ctx, *p.RecordID)
		if err != nil {
			return processing.Result{}, err
		}
		if t.CounterpartyID != *p.CustomerID {
			return processing.Result{}, apperror.NewForbidden("Доверенное лицо относится к другому клиенту")
		}
		if err := dossierRecordAccess(ctx, dossier.TrusteeKey, t, op, trusteeFields...); err != nil {
			return processing.Result{}, err
		}
		if p.Version != t.Version {
			return processing.Result{}, apperror.NewConcurrentModification("Доверенное лицо", t.ID)
		}
		t.Version++
	} else {
		t = dossier.Trustee{ID: id.New(), CounterpartyID: *p.CustomerID, Active: true, Version: 1}
	}

	t.VehicleID = p.VehicleID
	t.FullName = p.FullName
	t.Phone = p.Phone
	t.Email = p.Email
	t.Relation = p.Relation
	t.AuthorityDoc = p.AuthorityDoc
	t.ValidFrom = p.ValidFrom
	t.ValidUntil = p.ValidUntil
	t.Notes = p.Notes
	if p.Active != nil {
		t.Active = *p.Active
	}
	if err := t.Validate(); err != nil {
		return processing.Result{}, err
	}
	if err := dossierRecordAccess(ctx, dossier.TrusteeKey, t, op, trusteeFields...); err != nil {
		return processing.Result{}, err
	}
	if err := dossier_repo.SaveTrustee(ctx, &t); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Доверенное лицо сохранено", dossierReceipt{ID: t.ID})
}

func (s *dossierService) saveDocument(ctx context.Context, p dossierParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.VehicleID == nil || id.IsNil(*p.VehicleID) {
		return processing.Result{}, apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, p.VehicleID, "name", "proprietor_id") {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к автомобилю")
	}
	card, err := vehicle_repo.CardOf(ctx, *p.VehicleID)
	if err != nil {
		return processing.Result{}, err
	}

	var d dossier.VehicleDocument
	op := "create"
	if p.RecordID != nil && !id.IsNil(*p.RecordID) {
		op = "update"
		d, err = dossier_repo.DocumentByID(ctx, *p.RecordID)
		if err != nil {
			return processing.Result{}, err
		}
		if d.VehicleID != *p.VehicleID {
			return processing.Result{}, apperror.NewForbidden("Документ относится к другому автомобилю")
		}
		if !d.VisibleToOwner(card.Owner) {
			return processing.Result{}, apperror.NewForbidden("Нет доступа к документу предыдущего владельца")
		}
		if err := dossierRecordAccess(ctx, dossier.DocumentKey, d, op, documentFields...); err != nil {
			return processing.Result{}, err
		}
		if p.Version != d.Version {
			return processing.Result{}, apperror.NewConcurrentModification("Документ автомобиля", d.ID)
		}
		d.Version++
	} else {
		d = dossier.VehicleDocument{ID: id.New(), VehicleID: *p.VehicleID, Active: true, Version: 1}
	}

	d.Kind = p.DocKind
	d.Number = p.Number
	d.Issuer = p.Issuer
	d.IssuedAt = p.IssuedAt
	d.ValidUntil = p.ValidUntil
	d.Notes = p.Notes
	if p.Active != nil {
		d.Active = *p.Active
	}
	if d.Kind.IsOwnerScoped() {
		owner := first(p.CustomerID, card.Owner)
		if owner != nil && card.Owner != nil && *owner != *card.Owner {
			return processing.Result{}, apperror.NewValidation("Документ можно привязать только к текущему владельцу автомобиля")
		}
		d.CounterpartyID = owner
	} else {
		d.CounterpartyID = nil
	}
	if err := d.Validate(); err != nil {
		return processing.Result{}, err
	}
	if err := dossierRecordAccess(ctx, dossier.DocumentKey, d, op, documentFields...); err != nil {
		return processing.Result{}, err
	}
	if err := dossier_repo.SaveDocument(ctx, &d); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Документ автомобиля сохранён", dossierReceipt{ID: d.ID})
}

func (s *dossierService) saveEquipment(ctx context.Context, p dossierParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if p.VehicleID == nil || id.IsNil(*p.VehicleID) {
		return processing.Result{}, apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	if !vehicle_repo.Readable(ctx, vehicle.Definition.Key, p.VehicleID, "name") {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к автомобилю")
	}
	if p.WorkOrderID != nil && !vehicle_repo.Readable(ctx, "work_order", p.WorkOrderID, "number") {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к выбранному заказ-наряду")
	}

	var e dossier.InstalledEquipment
	op := "create"
	if p.RecordID != nil && !id.IsNil(*p.RecordID) {
		op = "update"
		var err error
		e, err = dossier_repo.EquipmentByID(ctx, *p.RecordID)
		if err != nil {
			return processing.Result{}, err
		}
		if e.VehicleID != *p.VehicleID {
			return processing.Result{}, apperror.NewForbidden("Оборудование относится к другому автомобилю")
		}
		if err := dossierRecordAccess(ctx, dossier.EquipmentKey, e, op, equipmentFields...); err != nil {
			return processing.Result{}, err
		}
		if p.Version != e.Version {
			return processing.Result{}, apperror.NewConcurrentModification("Оборудование автомобиля", e.ID)
		}
		e.Version++
	} else {
		e = dossier.InstalledEquipment{ID: id.New(), VehicleID: *p.VehicleID, Active: true, Version: 1}
	}

	e.Name = p.Name
	e.Category = p.Category
	e.SerialNumber = p.SerialNumber
	e.InstalledAt = p.InstalledAt
	e.WarrantyUntil = p.WarrantyUntil
	e.WorkOrderID = p.WorkOrderID
	e.Notes = p.Notes
	if p.Active != nil {
		e.Active = *p.Active
	}
	if err := e.Validate(); err != nil {
		return processing.Result{}, err
	}
	if err := dossierRecordAccess(ctx, dossier.EquipmentKey, e, op, equipmentFields...); err != nil {
		return processing.Result{}, err
	}
	if err := dossier_repo.SaveEquipment(ctx, &e); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Оборудование автомобиля сохранено", dossierReceipt{ID: e.ID})
}

func (s *dossierService) setNextService(ctx context.Context, p dossierParams) (processing.Result, error) {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return processing.Result{}, err
	}
	if !userHasPermission(ctx, vehicle.Definition.Permission()+":update") {
		return processing.Result{}, apperror.NewForbidden("Нет права на изменение карточки автомобиля")
	}
	if p.VehicleID == nil || id.IsNil(*p.VehicleID) {
		return processing.Result{}, apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	if !dossierFieldAllowed(ctx, vehicle.Definition.Key, "write", "warranty_until", "next_service_date", "next_service_mileage", "next_service_note") {
		return processing.Result{}, apperror.NewForbidden("Нет права на изменение данных следующего ТО")
	}
	mileage := 0
	if p.NextServiceMileage != nil {
		mileage = *p.NextServiceMileage
	}
	note, err := dossier.ValidateNextService(mileage, p.NextServiceNote)
	if err != nil {
		return processing.Result{}, err
	}
	svc, err := s.vehicles.ServiceFor(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	car, err := svc.AuthorizeUpdate(ctx, *p.VehicleID)
	if err != nil {
		return processing.Result{}, err
	}
	if p.Version > 0 && car.Version != p.Version {
		return processing.Result{}, apperror.NewConcurrentModification(vehicle.Definition.Name, car.ID)
	}
	car.WarrantyUntil = p.WarrantyUntil
	car.NextServiceDate = p.NextServiceDate
	car.NextServiceMileage = mileage
	car.NextServiceNote = note
	if err := svc.Update(ctx, car); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Следующее ТО обновлено", dossierReceipt{ID: car.ID})
}

var (
	trusteeFields   = []string{"id", "counterparty_id", "vehicle_id", "full_name", "phone", "email", "relation", "authority_doc", "valid_from", "valid_until", "active", "notes", "version"}
	documentFields  = []string{"id", "vehicle_id", "counterparty_id", "kind", "number", "issuer", "issued_at", "valid_until", "notes", "active", "version"}
	equipmentFields = []string{"id", "vehicle_id", "name", "category", "serial_number", "installed_at", "warranty_until", "work_order_id", "notes", "active", "version"}
)

func dossierFieldAllowed(ctx context.Context, key, action string, fields ...string) bool {
	if policy := security.GetFieldPolicy(ctx, key, action); policy != nil {
		for _, field := range fields {
			if !policy.IsFieldAllowed(field) {
				return false
			}
		}
	}
	return true
}

func dossierRecordAccess[T interface{ GetRLSDimensions() map[string]string }](ctx context.Context, key string, row T, action string, fields ...string) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || security.CheckRLSAccess(ctx, key, row) != nil {
		return apperror.NewForbidden("Нет доступа к записи досье")
	}
	check := func(op string) bool {
		if len(security.GetApplicableRules(ctx, key, op)) == 0 {
			return true
		}
		return reads.PolicyEngine() != nil && security.CheckCELPolicy(ctx, reads.PolicyEngine(), key, op, row) == nil
	}
	if !check("read") || !dossierFieldAllowed(ctx, key, "read", fields...) {
		return apperror.NewForbidden("Нет доступа к записи досье")
	}
	if action != "read" && (security.GetDataScope(ctx).CanMutate() != nil || !check(action) || !dossierFieldAllowed(ctx, key, "write", fields...)) {
		return apperror.NewForbidden("Нет доступа к изменению записи досье")
	}
	return nil
}

func userHasPermission(ctx context.Context, perm string) bool {
	u := appctx.GetUser(ctx)
	return u != nil && (u.IsAdmin || slices.Contains(u.Permissions, perm))
}
