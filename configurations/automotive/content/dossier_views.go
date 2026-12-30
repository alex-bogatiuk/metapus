package content

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/dossier"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/vehicle_history"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/dossier_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Search views (bidirectional: counterparties and vehicles).
type dossierSearchResult struct {
	Customers []customerHit `json:"customers"`
	Vehicles  []vehicleHit  `json:"vehicles"`
}

type customerHit struct {
	ID         id.ID  `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Phone      string `json:"phone,omitempty"`
	Email      string `json:"email,omitempty"`
	INN        string `json:"inn,omitempty"`
	MatchedCar string `json:"matchedCar,omitempty"`
}

type vehicleHit struct {
	ID         id.ID  `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	VIN        string `json:"vin,omitempty"`
	Plate      string `json:"plate,omitempty"`
	OwnerID    *id.ID `json:"ownerId,omitempty"`
	OwnerName  string `json:"ownerName,omitempty"`
	OwnerPhone string `json:"ownerPhone,omitempty"`
}

// Customer dossier view.
type customerDossierView struct {
	Profile          customerProfileView   `json:"profile"`
	Vehicles         []vehicleSummaryView  `json:"vehicles"`
	Trustees         []trusteeView         `json:"trustees"`
	VehicleDocuments []vehicleDocumentView `json:"vehicleDocuments"`
	Equipment        []equipmentView       `json:"equipment"`
	Contacts         []trade.ContactView   `json:"contacts"`
	Interactions     []interactionSummary  `json:"interactions"`
	Documents        []dossierDocView      `json:"documents"`
	WorkHistory      []dossier.WorkVisit   `json:"workHistory"`
	Recommendations  []recommendationView  `json:"recommendations"`
	Contracts        []contractSummaryView `json:"contracts"`
	Settlements      []settlementView      `json:"settlements"`
	ServiceEnabled   bool                  `json:"serviceEnabled"`
	SchedulingOn     bool                  `json:"schedulingEnabled"`
}

type customerProfileView struct {
	ID            id.ID  `json:"id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	FullName      string `json:"fullName,omitempty"`
	INN           string `json:"inn,omitempty"`
	Phone         string `json:"phone,omitempty"`
	Email         string `json:"email,omitempty"`
	ContactPerson string `json:"contactPerson,omitempty"`
}

type vehicleSummaryView struct {
	ID                 id.ID       `json:"id"`
	Code               string      `json:"code"`
	Name               string      `json:"name"`
	VIN                string      `json:"vin,omitempty"`
	Plate              string      `json:"plate,omitempty"`
	Make               string      `json:"make,omitempty"`
	Model              string      `json:"model,omitempty"`
	Trim               string      `json:"trim,omitempty"`
	Year               int         `json:"year,omitempty"`
	Color              string      `json:"color,omitempty"`
	Mileage            int         `json:"mileage"`
	WarrantyUntil      *types.Date `json:"warrantyUntil,omitempty"`
	NextServiceDate    *types.Date `json:"nextServiceDate,omitempty"`
	NextServiceMileage int         `json:"nextServiceMileage"`
	NextServiceNote    string      `json:"nextServiceNote,omitempty"`
	Version            int         `json:"version"`
}

type trusteeView struct {
	dossier.Trustee
	VehicleName string `json:"vehicleName,omitempty"`
}

type vehicleDocumentView struct {
	dossier.VehicleDocument
	KindLabel   string `json:"kindLabel"`
	VehicleName string `json:"vehicleName,omitempty"`
}

type equipmentView struct {
	dossier.InstalledEquipment
	VehicleName     string `json:"vehicleName,omitempty"`
	WorkOrderNumber string `json:"workOrderNumber,omitempty"`
}

type interactionSummary struct {
	ID              id.ID      `json:"id"`
	CreatedAt       time.Time  `json:"createdAt"`
	Organization    string     `json:"organization"`
	Channel         string     `json:"channel"`
	State           string     `json:"state"`
	Subject         string     `json:"subject"`
	Employee        string     `json:"employee,omitempty"`
	Person          string     `json:"person,omitempty"`
	Goal            string     `json:"goal,omitempty"`
	DueAt           *time.Time `json:"dueAt,omitempty"`
	Result          string     `json:"result,omitempty"`
	Refusal         string     `json:"refusal,omitempty"`
	RepairRequestID *id.ID     `json:"repairRequestId,omitempty"`
	RepairRequest   string     `json:"repairRequest,omitempty"`
}

type dossierDocView struct {
	Kind        string    `json:"kind"` // work_order | repair_request | vehicle_inspection | resource_booking | customer_order | goods_issue
	KindLabel   string    `json:"kindLabel"`
	ID          id.ID     `json:"id"`
	Number      string    `json:"number"`
	Date        time.Time `json:"date"`
	Status      string    `json:"status,omitempty"`
	TotalAmount string    `json:"totalAmount,omitempty"`
	Currency    string    `json:"currency,omitempty"`
	URL         string    `json:"url"`
}

type contractSummaryView struct {
	ID       id.ID  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Currency string `json:"currency,omitempty"`
}

type settlementView struct {
	OrganizationID id.ID  `json:"organizationId"`
	Organization   string `json:"organization"`
	ContractID     *id.ID `json:"contractId,omitempty"`
	Contract       string `json:"contract,omitempty"`
	Currency       string `json:"currency"`
	Kind           string `json:"kind"`
	Amount         string `json:"amount"`
}

// Vehicle dossier view.
type vehicleDossierView struct {
	Vehicle         vehicleSummaryView         `json:"vehicle"`
	Owner           *customerProfileView       `json:"owner,omitempty"`
	History         []dossier.HistoryMilestone `json:"history"`
	Trustees        []trusteeView              `json:"trustees"`
	Documents       []vehicleDocumentView      `json:"documents"`
	Equipment       []equipmentView            `json:"equipment"`
	WorkHistory     []dossier.WorkVisit        `json:"workHistory"`
	Recommendations []recommendationView       `json:"recommendations"`
	ServiceEnabled  bool                       `json:"serviceEnabled"`
	SchedulingOn    bool                       `json:"schedulingEnabled"`
}

// Event transition status view.
type eventTransitionView struct {
	EventID         id.ID                `json:"eventId"`
	State           string               `json:"state"`
	ServiceEnabled  bool                 `json:"serviceEnabled"`
	CanCreate       bool                 `json:"canCreate"`
	RepairRequestID *id.ID               `json:"repairRequestId,omitempty"`
	RepairRequest   string               `json:"repairRequest,omitempty"`
	AlreadyLinked   bool                 `json:"alreadyLinked"`
	ClientName      string               `json:"clientName,omitempty"`
	Phone           string               `json:"phone,omitempty"`
	Subject         string               `json:"subject,omitempty"`
	CustomerID      *id.ID               `json:"customerId,omitempty"`
	AdvisorID       *id.ID               `json:"advisorId,omitempty"`
	Vehicles        []vehicleSummaryView `json:"vehicles"`
}

// search finds counterparties and vehicles bidirectionally: a plate or VIN
// surfaces both the vehicle and its current proprietor, and an owner's phone
// or name surfaces both the counterparty and their vehicles.
func (s *dossierService) search(ctx context.Context, p dossierParams) (processing.Result, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к поиску в досье")
	}
	query := strings.TrimSpace(p.Query)
	out := dossierSearchResult{Customers: []customerHit{}, Vehicles: []vehicleHit{}}
	if query == "" {
		return processing.Output("Поиск в досье", out)
	}

	seenCustomers := map[id.ID]int{}
	// 1. Search counterparties directly through readaccess.
	if canReadEntity(ctx, reads, "counterparty") {
		searchCols := make([]string, 0, 6)
		for _, col := range []string{"name", "full_name", "code", "inn", "phone", "email"} {
			if dossierFieldAllowed(ctx, "counterparty", "read", col) {
				searchCols = append(searchCols, col)
			}
		}
		if len(searchCols) > 0 {
			found, err := reads.SearchEntities(ctx, []readaccess.SearchTarget{{
				Key:            "counterparty",
				SearchColumns:  searchCols,
				DisplayColumns: []string{"name", "code", "inn", "phone", "email", "is_folder"},
			}}, query, 30)
			if err != nil && !apperror.IsForbidden(err) {
				return processing.Result{}, err
			}
			if len(found) > 0 {
				for _, r := range found[0] {
					if r.Fields["isFolder"] == true {
						continue
					}
					hit := customerHit{
						ID:    r.ID,
						Code:  stringField(r.Fields, "code"),
						Name:  stringField(r.Fields, "name"),
						Phone: stringField(r.Fields, "phone"),
						Email: stringField(r.Fields, "email"),
						INN:   stringField(r.Fields, "inn"),
					}
					if hit.Name == "" {
						continue
					}
					seenCustomers[hit.ID] = len(out.Customers)
					out.Customers = append(out.Customers, hit)
				}
			}
		}
	}

	// 2. Search vehicles across only fields allowed by FLS.
	if canReadEntity(ctx, reads, vehicle.Definition.Key) {
		canName := dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "name")
		canCode := dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "code")
		canVIN := dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "vin")
		canPlate := dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "plate")
		canProp := dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "proprietor_id") && canReadEntity(ctx, reads, "counterparty")
		canOwnerName := canProp && dossierFieldAllowed(ctx, "counterparty", "read", "name", "full_name")
		canOwnerPhone := canProp && dossierFieldAllowed(ctx, "counterparty", "read", "phone")

		normVIN := vehicle.NormalizeVIN(query)
		if !vehicle.IsVINFragment(normVIN) {
			normVIN = ""
		}
		normPlate := vehicle.NormalizePlate(query)
		digits := digitsOnly(query)

		matches, err := dossier_repo.SearchVehicles(ctx, query, normVIN, normPlate, digits,
			canName, canCode, canVIN, canPlate, canOwnerName, canOwnerPhone, 30)
		if err != nil {
			return processing.Result{}, err
		}
		if len(matches) > 0 {
			carIDs := make([]id.ID, len(matches))
			var ownerIDs []id.ID
			for i, m := range matches {
				carIDs[i] = m.ID
				if m.ProprietorID != nil && canProp {
					ownerIDs = append(ownerIDs, *m.ProprietorID)
				}
			}
			carRows, err := readableRows(ctx, reads, vehicle.Definition.Key, carIDs)
			if err != nil {
				return processing.Result{}, err
			}
			ownerRows, err := readableRows(ctx, reads, "counterparty", ownerIDs)
			if err != nil {
				return processing.Result{}, err
			}
			for _, m := range matches {
				row, ok := carRows[m.ID]
				if !ok {
					continue
				}
				vh := vehicleHit{
					ID:    m.ID,
					Code:  stringField(row.Fields, "code"),
					Name:  stringField(row.Fields, "name"),
					VIN:   stringField(row.Fields, "vin"),
					Plate: stringField(row.Fields, "plate"),
				}
				if m.ProprietorID != nil && canProp {
					if owner, ok := ownerRows[*m.ProprietorID]; ok && owner.Fields["isFolder"] != true {
						oid := *m.ProprietorID
						vh.OwnerID = &oid
						vh.OwnerName = stringField(owner.Fields, "name")
						vh.OwnerPhone = stringField(owner.Fields, "phone")
						carLabel := strings.TrimSpace(vh.Name + " " + vh.Plate)
						if idx, exists := seenCustomers[oid]; exists {
							if out.Customers[idx].MatchedCar == "" {
								out.Customers[idx].MatchedCar = carLabel
							}
						} else if vh.OwnerName != "" {
							seenCustomers[oid] = len(out.Customers)
							out.Customers = append(out.Customers, customerHit{
								ID:         oid,
								Code:       stringField(owner.Fields, "code"),
								Name:       vh.OwnerName,
								Phone:      vh.OwnerPhone,
								Email:      stringField(owner.Fields, "email"),
								INN:        stringField(owner.Fields, "inn"),
								MatchedCar: carLabel,
							})
						}
					}
				}
				out.Vehicles = append(out.Vehicles, vh)
			}
		}
	}

	return processing.Output("Поиск в досье", out)
}

func (s *dossierService) customer(ctx context.Context, p dossierParams) (processing.Result, error) {
	if p.CustomerID == nil || id.IsNil(*p.CustomerID) {
		return processing.Result{}, apperror.NewValidation("Выберите клиента").WithDetail("field", "customerId")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к досье клиента")
	}
	custRows, err := reads.ReadIDs(ctx, "counterparty", []id.ID{*p.CustomerID})
	if err != nil {
		return processing.Result{}, err
	}
	if len(custRows) == 0 || custRows[0].Fields["isFolder"] == true {
		return processing.Result{}, apperror.NewForbidden("Карточка клиента недоступна")
	}

	serviceOn, err := s.service(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	workOrdersOn, err := s.workOrders(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	schedulingOn, err := s.scheduling(ctx)
	if err != nil {
		return processing.Result{}, err
	}

	cid := *p.CustomerID
	view := customerDossierView{
		Profile:          projectCustomerProfile(custRows[0]),
		Vehicles:         []vehicleSummaryView{},
		Trustees:         []trusteeView{},
		VehicleDocuments: []vehicleDocumentView{},
		Equipment:        []equipmentView{},
		Contacts:         []trade.ContactView{},
		Interactions:     []interactionSummary{},
		Documents:        []dossierDocView{},
		WorkHistory:      []dossier.WorkVisit{},
		Recommendations:  []recommendationView{},
		Contracts:        []contractSummaryView{},
		Settlements:      []settlementView{},
		ServiceEnabled:   serviceOn,
		SchedulingOn:     serviceOn && schedulingOn,
	}

	// 1. Current vehicles of this customer.
	var vehicleIDs []id.ID
	vehicleNames := map[id.ID]string{}
	if canReadEntity(ctx, reads, vehicle.Definition.Key) && dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "proprietor_id") {
		rawCarIDs, err := dossier_repo.VehiclesOfOwner(ctx, cid)
		if err != nil {
			return processing.Result{}, err
		}
		view.Vehicles, err = s.projectVehicles(ctx, reads, rawCarIDs)
		if err != nil {
			return processing.Result{}, err
		}
		for _, v := range view.Vehicles {
			vehicleIDs = append(vehicleIDs, v.ID)
			vehicleNames[v.ID] = v.Name
		}
	}

	// 2. Trustees granted strictly by this customer.
	if view.Trustees, err = s.loadTrustees(ctx, cid, nil, vehicleNames); err != nil {
		return processing.Result{}, err
	}

	// 3. Vehicle documents (filtered strictly to vehicle-level + this owner's).
	if len(vehicleIDs) > 0 {
		if view.VehicleDocuments, err = s.loadVehicleDocuments(ctx, vehicleIDs, &cid, vehicleNames); err != nil {
			return processing.Result{}, err
		}
		if view.Equipment, err = s.loadEquipment(ctx, reads, vehicleIDs, &cid, vehicleNames); err != nil {
			return processing.Result{}, err
		}
	}

	// 4. Contacts & consents from trade (strictly this customer).
	if contacts, err := trade.CustomerContacts(ctx, cid, p.OrganizationID); err == nil {
		view.Contacts = contacts
	} else if !apperror.IsForbidden(err) {
		return processing.Result{}, err
	}

	// 5. Interactions from trade (strictly this customer) + linked repair requests.
	if events, err := trade.CustomerInteractions(ctx, cid, p.OrganizationID, 25); err == nil {
		evIDs := make([]id.ID, len(events))
		for i, ev := range events {
			evIDs[i] = ev.ID
		}
		links, err := dossier_repo.EventRequestsByEvents(ctx, evIDs)
		if err != nil {
			return processing.Result{}, err
		}
		var reqIDs []id.ID
		for _, l := range links {
			reqIDs = append(reqIDs, l.RepairRequestID)
		}
		readableReqs := map[id.ID]bool{}
		if serviceOn && len(reqIDs) > 0 {
			rows, err := readableRows(ctx, reads, request.Definition.Key, reqIDs)
			if err != nil {
				return processing.Result{}, err
			}
			for k := range rows {
				readableReqs[k] = true
			}
		}
		for _, ev := range events {
			item := interactionSummary{
				ID: ev.ID, CreatedAt: ev.CreatedAt, Organization: ev.Organization, Channel: ev.Channel,
				State: ev.State, Subject: ev.Subject, Employee: ev.Employee, Person: ev.Person,
				Goal: ev.Goal, DueAt: ev.DueAt, Result: ev.Result, Refusal: ev.Refusal,
			}
			if l, ok := links[ev.ID]; ok && readableReqs[l.RepairRequestID] {
				rid := l.RepairRequestID
				item.RepairRequestID = &rid
				item.RepairRequest = l.Number
			}
			view.Interactions = append(view.Interactions, item)
		}
	} else if !apperror.IsForbidden(err) {
		return processing.Result{}, err
	}

	// 6. Business documents of this customer (never previous owner's!).
	if view.Documents, err = s.loadCustomerDocuments(ctx, reads, cid, vehicleIDs, workOrdersOn, serviceOn, schedulingOn); err != nil {
		return processing.Result{}, err
	}

	// 7. Work history on customer's vehicles (strictly masking any previous owner's visits!).
	if workOrdersOn && len(vehicleIDs) > 0 {
		if view.WorkHistory, err = s.loadWorkHistory(ctx, reads, vehicleIDs, &cid, vehicleNames); err != nil {
			return processing.Result{}, err
		}
	}

	// 8. Recommendations on customer's vehicles (stay on vehicle across owners).
	if serviceOn && len(vehicleIDs) > 0 && userHasPermission(ctx, "processing:"+_recommendations+":run") {
		desk := recommendationDesk{requests: s.requests}
		for _, carID := range vehicleIDs {
			cidCopy := carID
			list, err := desk.list(ctx, recommendationRequest{VehicleID: &cidCopy})
			if apperror.IsForbidden(err) {
				continue
			}
			if err != nil {
				return processing.Result{}, err
			}
			view.Recommendations = append(view.Recommendations, list.Rows...)
		}
	}

	// 9. Contracts & settlements (strictly this customer!).
	if view.Contracts, err = s.loadContracts(ctx, reads, cid); err != nil {
		return processing.Result{}, err
	}
	if view.Settlements, err = s.loadSettlements(ctx, reads, cid, p.OrganizationID); err != nil {
		return processing.Result{}, err
	}

	return processing.Output("Досье клиента", view)
}

func (s *dossierService) vehicle(ctx context.Context, p dossierParams) (processing.Result, error) {
	if p.VehicleID == nil || id.IsNil(*p.VehicleID) {
		return processing.Result{}, apperror.NewValidation("Выберите автомобиль").WithDetail("field", "vehicleId")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к досье автомобиля")
	}
	carID := *p.VehicleID
	carSummaries, err := s.projectVehicles(ctx, reads, []id.ID{carID})
	if err != nil {
		return processing.Result{}, err
	}
	if len(carSummaries) == 0 {
		return processing.Result{}, apperror.NewForbidden("Карточка автомобиля недоступна")
	}
	rawCars, err := dossier_repo.VehiclesByIDs(ctx, []id.ID{carID})
	if err != nil || len(rawCars) == 0 {
		return processing.Result{}, apperror.NewForbidden("Карточка автомобиля недоступна")
	}
	currentOwner := rawCars[0].ProprietorID

	serviceOn, err := s.service(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	workOrdersOn, err := s.workOrders(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	schedulingOn, err := s.scheduling(ctx)
	if err != nil {
		return processing.Result{}, err
	}

	carNames := map[id.ID]string{carID: carSummaries[0].Name}
	view := vehicleDossierView{
		Vehicle:         carSummaries[0],
		History:         []dossier.HistoryMilestone{},
		Trustees:        []trusteeView{},
		Documents:       []vehicleDocumentView{},
		Equipment:       []equipmentView{},
		WorkHistory:     []dossier.WorkVisit{},
		Recommendations: []recommendationView{},
		ServiceEnabled:  serviceOn,
		SchedulingOn:    serviceOn && schedulingOn,
	}

	// Current owner only (never previous owner!).
	if currentOwner != nil && dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "proprietor_id") {
		rows, err := reads.ReadIDs(ctx, "counterparty", []id.ID{*currentOwner})
		if err != nil && !apperror.IsForbidden(err) {
			return processing.Result{}, err
		}
		if len(rows) == 1 && rows[0].Fields["isFolder"] != true {
			prof := projectCustomerProfile(rows[0])
			view.Owner = &prof
		}
	}

	// Ownership/plate/mileage history with previous owners masked.
	if dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "plate", "mileage") {
		histRows, err := vehicle_history.Register.Records(ctx, information.Filter{"vehicle_id": carID}, time.Time{}, time.Time{})
		if err != nil {
			return processing.Result{}, err
		}
		ownerName := ""
		if view.Owner != nil {
			ownerName = view.Owner.Name
		}
		milestones := make([]dossier.HistoryMilestone, 0, len(histRows))
		for _, hr := range histRows {
			m := dossier.HistoryMilestone{
				Period:  hr.Period,
				Plate:   hr.Plate,
				Mileage: int(int64(hr.Mileage) / types.QuantityScale),
			}
			if !id.IsNil(hr.ProprietorID) {
				pid := hr.ProprietorID
				m.ProprietorID = &pid
				if currentOwner != nil && pid == *currentOwner {
					m.Proprietor = ownerName
				}
			}
			milestones = append(milestones, m)
		}
		slices.SortFunc(milestones, func(a, b dossier.HistoryMilestone) int {
			return b.Period.Compare(a.Period)
		})
		view.History = dossier.MaskHistoryForOwner(milestones, currentOwner)
	}

	// Trustees: ONLY current owner's trustees for this vehicle (or all vehicles of current owner).
	if currentOwner != nil && dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "proprietor_id") {
		if view.Trustees, err = s.loadTrustees(ctx, *currentOwner, &carID, carNames); err != nil {
			return processing.Result{}, err
		}
	}

	// Vehicle documents (vehicle-level + current owner's only).
	if view.Documents, err = s.loadVehicleDocuments(ctx, []id.ID{carID}, currentOwner, carNames); err != nil {
		return processing.Result{}, err
	}

	// Installed equipment (stays with vehicle).
	if view.Equipment, err = s.loadEquipment(ctx, reads, []id.ID{carID}, currentOwner, carNames); err != nil {
		return processing.Result{}, err
	}

	// Work history (full for current owner, technical-only masked for previous owners).
	if workOrdersOn {
		if view.WorkHistory, err = s.loadWorkHistory(ctx, reads, []id.ID{carID}, currentOwner, carNames); err != nil {
			return processing.Result{}, err
		}
	}

	// Recommendations (stay with vehicle).
	if serviceOn && userHasPermission(ctx, "processing:"+_recommendations+":run") {
		desk := recommendationDesk{requests: s.requests}
		list, err := desk.list(ctx, recommendationRequest{VehicleID: &carID})
		if err == nil {
			view.Recommendations = list.Rows
		} else if !apperror.IsForbidden(err) {
			return processing.Result{}, err
		}
	}

	return processing.Output("Досье автомобиля", view)
}

func (s *dossierService) eventStatus(ctx context.Context, p dossierParams) (processing.Result, error) {
	if p.EventID == nil || id.IsNil(*p.EventID) {
		return processing.Result{}, apperror.NewValidation("Выберите обращение").WithDetail("field", "eventId")
	}
	ev, err := trade.ReadInteraction(ctx, *p.EventID)
	if err != nil {
		return processing.Result{}, err
	}
	serviceOn, err := s.service(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	view := eventTransitionView{
		EventID:        ev.ID,
		State:          ev.State,
		ServiceEnabled: serviceOn,
		ClientName:     firstText(ev.Person, ev.Caller, ev.Customer),
		Phone:          ev.Phone,
		Subject:        ev.Subject,
		CustomerID:     ev.CustomerID,
		AdvisorID:      ev.EmployeeID,
		Vehicles:       []vehicleSummaryView{},
	}
	if link, found, err := dossier_repo.ActiveEventRequest(ctx, ev.ID); err != nil {
		return processing.Result{}, err
	} else if found {
		view.AlreadyLinked = true
		if vehicle_repo.Readable(ctx, request.Definition.Key, &link.RepairRequestID, "number") {
			rid := link.RepairRequestID
			view.RepairRequestID = &rid
			view.RepairRequest = link.Number
		}
	}
	view.CanCreate = serviceOn && !view.AlreadyLinked && ev.State != "cancelled" && ev.State != "refused" &&
		userHasPermission(ctx, "processing:"+ClientDossier+":create_request") &&
		userHasPermission(ctx, request.Definition.Permission()+":create") &&
		userHasPermission(ctx, request.Definition.Permission()+":post")

	if reads, ok := readaccess.FromContext(ctx); ok && ev.CustomerID != nil &&
		canReadEntity(ctx, reads, vehicle.Definition.Key) &&
		dossierFieldAllowed(ctx, vehicle.Definition.Key, "read", "proprietor_id") {
		rawIDs, err := dossier_repo.VehiclesOfOwner(ctx, *ev.CustomerID)
		if err != nil {
			return processing.Result{}, err
		}
		if view.Vehicles, err = s.projectVehicles(ctx, reads, rawIDs); err != nil {
			return processing.Result{}, err
		}
	}
	return processing.Output("Переход из обращения", view)
}

func (s *dossierService) projectVehicles(ctx context.Context, reads *readaccess.Service, ids []id.ID) ([]vehicleSummaryView, error) {
	if len(ids) == 0 {
		return []vehicleSummaryView{}, nil
	}
	allowed, err := readableRows(ctx, reads, vehicle.Definition.Key, ids)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return []vehicleSummaryView{}, nil
	}
	rawRows, err := dossier_repo.VehiclesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	var makes, models, trims []id.ID
	for _, r := range rawRows {
		if _, ok := allowed[r.ID]; !ok {
			continue
		}
		if r.MakeID != nil {
			makes = append(makes, *r.MakeID)
		}
		if r.ModelID != nil {
			models = append(models, *r.ModelID)
		}
		if r.TrimID != nil {
			trims = append(trims, *r.TrimID)
		}
	}
	makeNames, err := readableNames(ctx, reads, "vehicle_make", makes)
	if err != nil {
		return nil, err
	}
	modelNames, err := readableNames(ctx, reads, "vehicle_model", models)
	if err != nil {
		return nil, err
	}
	trimNames, err := readableNames(ctx, reads, "vehicle_trim", trims)
	if err != nil {
		return nil, err
	}
	policy := security.GetFieldPolicy(ctx, vehicle.Definition.Key, "read")
	sees := func(col string) bool { return policy == nil || policy.IsFieldAllowed(col) }

	out := make([]vehicleSummaryView, 0, len(allowed))
	for _, r := range rawRows {
		if _, ok := allowed[r.ID]; !ok {
			continue
		}
		v := vehicleSummaryView{ID: r.ID, Version: r.Version}
		if sees("code") {
			v.Code = r.Code
		}
		if sees("name") {
			v.Name = r.Name
		}
		if sees("vin") {
			v.VIN = r.VIN
		}
		if sees("plate") {
			v.Plate = r.Plate
		}
		if sees("make_id") && r.MakeID != nil {
			v.Make = makeNames[*r.MakeID]
		}
		if sees("model_id") && r.ModelID != nil {
			v.Model = modelNames[*r.ModelID]
		}
		if sees("trim_id") && r.TrimID != nil {
			v.Trim = trimNames[*r.TrimID]
		}
		if sees("year") {
			v.Year = r.Year
		}
		if sees("color") {
			v.Color = r.Color
		}
		if sees("mileage") {
			v.Mileage = r.Mileage
		}
		if sees("warranty_until") {
			v.WarrantyUntil = r.WarrantyUntil
		}
		if sees("next_service_date") {
			v.NextServiceDate = r.NextServiceDate
		}
		if sees("next_service_mileage") {
			v.NextServiceMileage = r.NextServiceMileage
		}
		if sees("next_service_note") {
			v.NextServiceNote = r.NextServiceNote
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *dossierService) loadTrustees(ctx context.Context, ownerID id.ID, vehicleID *id.ID, carNames map[id.ID]string) ([]trusteeView, error) {
	rows, err := dossier_repo.TrusteesByOwner(ctx, ownerID, vehicleID)
	if err != nil {
		return nil, err
	}
	out := make([]trusteeView, 0, len(rows))
	for _, t := range rows {
		if err := dossierRecordAccess(ctx, dossier.TrusteeKey, t, "read", trusteeFields...); apperror.IsForbidden(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		tv := trusteeView{Trustee: t}
		if t.VehicleID != nil {
			tv.VehicleName = carNames[*t.VehicleID]
		}
		out = append(out, tv)
	}
	return out, nil
}

func (s *dossierService) loadVehicleDocuments(ctx context.Context, vehicleIDs []id.ID, viewerOwner *id.ID, carNames map[id.ID]string) ([]vehicleDocumentView, error) {
	rows, err := dossier_repo.DocumentsByVehicles(ctx, vehicleIDs)
	if err != nil {
		return nil, err
	}
	out := make([]vehicleDocumentView, 0, len(rows))
	for _, d := range rows {
		if !d.VisibleToOwner(viewerOwner) {
			continue
		}
		if err := dossierRecordAccess(ctx, dossier.DocumentKey, d, "read", documentFields...); apperror.IsForbidden(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, vehicleDocumentView{
			VehicleDocument: d,
			KindLabel:       dossier.DocKinds.Label(d.Kind),
			VehicleName:     carNames[d.VehicleID],
		})
	}
	return out, nil
}

func (s *dossierService) loadEquipment(ctx context.Context, reads *readaccess.Service, vehicleIDs []id.ID, viewerOwner *id.ID, carNames map[id.ID]string) ([]equipmentView, error) {
	rows, err := dossier_repo.EquipmentByVehicles(ctx, vehicleIDs)
	if err != nil {
		return nil, err
	}
	var orderIDs []id.ID
	for _, e := range rows {
		if e.WorkOrderID != nil {
			orderIDs = append(orderIDs, *e.WorkOrderID)
		}
	}
	orderRows := map[id.ID]readaccess.Projection{}
	if len(orderIDs) > 0 && canReadEntity(ctx, reads, work_order.Definition.Key) {
		if orderRows, err = readableRows(ctx, reads, work_order.Definition.Key, orderIDs); err != nil {
			return nil, err
		}
	}
	out := make([]equipmentView, 0, len(rows))
	for _, e := range rows {
		if err := dossierRecordAccess(ctx, dossier.EquipmentKey, e, "read", equipmentFields...); apperror.IsForbidden(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		ev := equipmentView{InstalledEquipment: e, VehicleName: carNames[e.VehicleID]}
		if e.WorkOrderID != nil {
			if row, ok := orderRows[*e.WorkOrderID]; ok {
				// Only show work order reference if it belongs to the same owner.
				custStr := stringField(row.Fields, "customerId")
				if viewerOwner != nil && custStr == viewerOwner.String() {
					ev.WorkOrderNumber = stringField(row.Fields, "number")
				} else {
					ev.WorkOrderID = nil
				}
			} else {
				ev.WorkOrderID = nil
			}
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *dossierService) loadWorkHistory(ctx context.Context, reads *readaccess.Service, vehicleIDs []id.ID, viewerOwner *id.ID, carNames map[id.ID]string) ([]dossier.WorkVisit, error) {
	if !canReadEntity(ctx, reads, work_order.Definition.Key) {
		return []dossier.WorkVisit{}, nil
	}
	rawOrders, err := dossier_repo.VehicleWorkOrders(ctx, vehicleIDs, 50)
	if err != nil || len(rawOrders) == 0 {
		return []dossier.WorkVisit{}, err
	}
	orderIDs := make([]id.ID, len(rawOrders))
	for i, o := range rawOrders {
		orderIDs[i] = o.ID
	}
	allowed, err := readableRows(ctx, reads, work_order.Definition.Key, orderIDs)
	if err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return []dossier.WorkVisit{}, nil
	}
	visibleIDs := make([]id.ID, 0, len(allowed))
	var repairKinds, states, contracts, currencies, counterparties []id.ID
	for _, o := range rawOrders {
		if _, ok := allowed[o.ID]; !ok {
			continue
		}
		visibleIDs = append(visibleIDs, o.ID)
		if o.RepairKindID != nil {
			repairKinds = append(repairKinds, *o.RepairKindID)
		}
		if o.StateID != nil {
			states = append(states, *o.StateID)
		}
		if o.ContractID != nil {
			contracts = append(contracts, *o.ContractID)
		}
		currencies = append(currencies, o.CurrencyID)
		counterparties = append(counterparties, o.CustomerID)
		if o.PayerID != nil {
			counterparties = append(counterparties, *o.PayerID)
		}
	}

	lineMap, err := dossier_repo.WorkOrderLines(ctx, visibleIDs)
	if err != nil {
		return nil, err
	}
	var itemIDs []id.ID
	for _, lines := range lineMap {
		for _, l := range lines {
			itemIDs = append(itemIDs, l.ItemID)
		}
	}
	itemNames, err := readableNames(ctx, reads, "item", itemIDs)
	if err != nil {
		return nil, err
	}
	repairKindNames, err := readableNames(ctx, reads, "repair_kind", repairKinds)
	if err != nil {
		return nil, err
	}
	stateNames, err := readableNames(ctx, reads, "work_order_state", states)
	if err != nil {
		return nil, err
	}
	contractNames, err := readableNames(ctx, reads, "contract", contracts)
	if err != nil {
		return nil, err
	}
	partyNames, err := readableNames(ctx, reads, "counterparty", counterparties)
	if err != nil {
		return nil, err
	}
	currCodes, err := postgres.CurrencyCodes(ctx, currencies)
	if err != nil {
		return nil, err
	}

	policy := security.GetFieldPolicy(ctx, work_order.Definition.Key, "read")
	sees := func(col string) bool { return policy == nil || policy.IsFieldAllowed(col) }
	seesPart := func(part, col string) bool { return policy == nil || policy.IsTablePartFieldAllowed(part, col) }

	visits := make([]dossier.WorkVisit, 0, len(visibleIDs))
	for _, o := range rawOrders {
		if _, ok := allowed[o.ID]; !ok {
			continue
		}
		oid := o.ID
		custID := o.CustomerID
		v := dossier.WorkVisit{
			OrderID:    &oid,
			Date:       o.Date,
			Status:     o.Status,
			CustomerID: &custID,
			Works:      []dossier.VisitLine{},
			Parts:      []dossier.VisitLine{},
		}
		if o.VehicleID != nil {
			v.VehicleID = *o.VehicleID
			v.VehicleName = carNames[*o.VehicleID]
		}
		if sees("number") {
			v.Number = o.Number
		}
		if sees("mileage") {
			v.Mileage = o.Mileage
		}
		if sees("repair_kind_id") && o.RepairKindID != nil {
			v.RepairKind = repairKindNames[*o.RepairKindID]
		}
		if sees("state_id") && o.StateID != nil {
			v.State = stateNames[*o.StateID]
		}
		if sees("customer_id") {
			v.Customer = partyNames[o.CustomerID]
		}
		if sees("payer_id") && o.PayerID != nil {
			v.Payer = partyNames[*o.PayerID]
		}
		if sees("contract_id") && o.ContractID != nil {
			v.Contract = contractNames[*o.ContractID]
		}
		if sees("total_amount") {
			v.TotalAmount = strconv.FormatInt(int64(o.TotalAmount), 10)
			v.Currency = currCodes[o.CurrencyID]
		}

		for _, l := range lineMap[o.ID] {
			partName := "works"
			switch l.Role {
			case "goods":
				partName = "goods"
			case "material":
				partName = "materials"
			}
			if !seesPart(partName, "item_id") || !seesPart(partName, "quantity") {
				continue
			}
			line := dossier.VisitLine{
				Role:     l.Role,
				ItemID:   l.ItemID,
				ItemName: itemNames[l.ItemID],
				Quantity: l.Quantity,
				Unit:     l.Unit,
			}
			if l.Role != "material" {
				if seesPart(partName, "price") {
					line.Price = strconv.FormatInt(int64(l.Price), 10)
				}
				if seesPart(partName, "total") {
					line.Total = strconv.FormatInt(int64(l.Total), 10)
				}
			}
			if l.Role == "work" {
				v.Works = append(v.Works, line)
			} else {
				v.Parts = append(v.Parts, line)
			}
		}

		// Strictly enforce the ownership-transfer privacy boundary.
		visits = append(visits, dossier.MaskVisitForOwner(v, viewerOwner))
	}
	return visits, nil
}

func (s *dossierService) loadCustomerDocuments(ctx context.Context, reads *readaccess.Service, customerID id.ID, vehicleIDs []id.ID, workOrdersOn, serviceOn, schedulingOn bool) ([]dossierDocView, error) {
	var docs []dossierDocView
	var currencyIDs []id.ID
	type docCurrency struct {
		idx int
		cid id.ID
	}
	var docCurrencies []docCurrency

	appendDocs := func(entityKey, kindLabel, urlPrefix string, ids []id.ID, dateField, statusField, amountField string) error {
		if len(ids) == 0 || !canReadEntity(ctx, reads, entityKey) {
			return nil
		}
		rows, err := readableRows(ctx, reads, entityKey, ids)
		if err != nil {
			return err
		}
		for _, uid := range ids {
			row, ok := rows[uid]
			if !ok {
				continue
			}
			d := dossierDocView{
				Kind:      entityKey,
				KindLabel: kindLabel,
				ID:        uid,
				Number:    stringField(row.Fields, "number"),
				Date:      timeField(row.Fields, dateField),
				Status:    stringField(row.Fields, statusField),
				URL:       urlPrefix + uid.String(),
			}
			if amountField != "" {
				d.TotalAmount = moneyStringField(row.Fields, amountField)
				if cid := uuidField(row.Fields, "currencyId"); cid != nil {
					currencyIDs = append(currencyIDs, *cid)
					docCurrencies = append(docCurrencies, docCurrency{len(docs), *cid})
				}
			}
			docs = append(docs, d)
		}
		return nil
	}

	if workOrdersOn {
		woRows, err := dossier_repo.CustomerWorkOrders(ctx, customerID, 25)
		if err != nil {
			return nil, err
		}
		woIDs := make([]id.ID, len(woRows))
		for i, r := range woRows {
			woIDs[i] = r.ID
		}
		if err := appendDocs(work_order.Definition.Key, "Заказ-наряд", "/documents/work-orders/", woIDs, "date", "status", "totalAmount"); err != nil {
			return nil, err
		}
	}
	if serviceOn {
		reqIDs, err := dossier_repo.RepairRequestIDs(ctx, customerID, vehicleIDs, 25)
		if err != nil {
			return nil, err
		}
		if err := appendDocs(request.Definition.Key, "Заявка на ремонт", "/documents/repair-requests/", reqIDs, "date", "", "totalAmount"); err != nil {
			return nil, err
		}
		inspIDs, err := dossier_repo.InspectionIDs(ctx, customerID, 20)
		if err != nil {
			return nil, err
		}
		if err := appendDocs(inspection.Definition.Key, "Акт осмотра", "/documents/vehicle-inspections/", inspIDs, "date", "", ""); err != nil {
			return nil, err
		}
	}
	if schedulingOn {
		bkIDs, err := dossier_repo.BookingIDs(ctx, customerID, 20)
		if err != nil {
			return nil, err
		}
		if err := appendDocs(resource_booking.Definition.Key, "Запись в сервис", "/documents/resource-bookings/", bkIDs, "startsAt", "status", ""); err != nil {
			return nil, err
		}
	}
	coIDs, err := dossier_repo.CustomerOrderIDs(ctx, customerID, 25)
	if err != nil {
		return nil, err
	}
	if err := appendDocs(customer_order.Definition.Key, "Заказ покупателя", "/documents/customer-orders/", coIDs, "date", "status", "totalAmount"); err != nil {
		return nil, err
	}
	giIDs, err := dossier_repo.GoodsIssueIDs(ctx, customerID, 25)
	if err != nil {
		return nil, err
	}
	if err := appendDocs(goods_issue.Definition.Key, "Расходная накладная", "/documents/goods-issues/", giIDs, "date", "", "totalAmount"); err != nil {
		return nil, err
	}

	if len(currencyIDs) > 0 {
		codes, err := postgres.CurrencyCodes(ctx, currencyIDs)
		if err != nil {
			return nil, err
		}
		for _, dc := range docCurrencies {
			docs[dc.idx].Currency = codes[dc.cid]
		}
	}

	slices.SortFunc(docs, func(a, b dossierDocView) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		return strings.Compare(b.ID.String(), a.ID.String())
	})
	return docs, nil
}

func (s *dossierService) loadContracts(ctx context.Context, reads *readaccess.Service, customerID id.ID) ([]contractSummaryView, error) {
	if !canReadEntity(ctx, reads, "contract") {
		return []contractSummaryView{}, nil
	}
	ids, err := dossier_repo.ContractIDs(ctx, customerID)
	if err != nil || len(ids) == 0 {
		return []contractSummaryView{}, err
	}
	rows, err := readableRows(ctx, reads, "contract", ids)
	if err != nil {
		return nil, err
	}
	var currencyIDs []id.ID
	for _, uid := range ids {
		if row, ok := rows[uid]; ok {
			if cid := uuidField(row.Fields, "currencyId"); cid != nil {
				currencyIDs = append(currencyIDs, *cid)
			}
		}
	}
	codes, err := postgres.CurrencyCodes(ctx, currencyIDs)
	if err != nil {
		return nil, err
	}
	out := make([]contractSummaryView, 0, len(rows))
	for _, uid := range ids {
		row, ok := rows[uid]
		if !ok {
			continue
		}
		item := contractSummaryView{
			ID:   uid,
			Code: stringField(row.Fields, "code"),
			Name: stringField(row.Fields, "name"),
			Type: stringField(row.Fields, "type"),
		}
		if cid := uuidField(row.Fields, "currencyId"); cid != nil {
			item.Currency = codes[*cid]
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *dossierService) loadSettlements(ctx context.Context, reads *readaccess.Service, customerID id.ID, orgID *id.ID) ([]settlementView, error) {
	if !userHasPermission(ctx, "register:customer_settlements:read") {
		return []settlementView{}, nil
	}
	if reads.RequireFields(ctx, "customer_settlements", "organization_id", "counterparty_id", "contract_id", "currency_id", "kind", "amount") != nil {
		return []settlementView{}, nil
	}
	balances, err := customer_settlements.Register.Balances(ctx, accumulation.Filter{"counterparty_id": customerID})
	if err != nil {
		return nil, err
	}
	if len(balances) == 0 {
		return []settlementView{}, nil
	}

	// Aggregate by (organization, contract, currency, kind) within user's RLS scope.
	type aggKey struct {
		org, contract, currency id.ID
		kind                    string
	}
	totals := map[aggKey]types.MinorUnits{}
	var orgs, contracts, currencies []id.ID
	scope := security.GetDataScope(ctx)
	for _, b := range balances {
		if orgID != nil && b.OrganizationID != *orgID {
			continue
		}
		if !scope.CanAccessRecord("customer_settlements", map[string]string{"organization": b.OrganizationID.String()}) {
			continue
		}
		if b.Amount == 0 {
			continue
		}
		k := aggKey{org: b.OrganizationID, contract: b.ContractID, currency: b.CurrencyID, kind: string(b.Kind)}
		totals[k] += b.Amount
		orgs = append(orgs, b.OrganizationID)
		if !id.IsNil(b.ContractID) {
			contracts = append(contracts, b.ContractID)
		}
		currencies = append(currencies, b.CurrencyID)
	}
	if len(totals) == 0 {
		return []settlementView{}, nil
	}
	orgNames, err := readableNames(ctx, reads, "organization", orgs)
	if err != nil {
		return nil, err
	}
	contractNames, err := readableNames(ctx, reads, "contract", contracts)
	if err != nil {
		return nil, err
	}
	currCodes, err := postgres.CurrencyCodes(ctx, currencies)
	if err != nil {
		return nil, err
	}
	out := make([]settlementView, 0, len(totals))
	for k, amount := range totals {
		if amount == 0 {
			continue
		}
		row := settlementView{
			OrganizationID: k.org,
			Organization:   orgNames[k.org],
			Currency:       currCodes[k.currency],
			Kind:           k.kind,
			Amount:         strconv.FormatInt(int64(amount), 10),
		}
		if !id.IsNil(k.contract) {
			cid := k.contract
			row.ContractID = &cid
			row.Contract = contractNames[cid]
		}
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b settlementView) int {
		if c := strings.Compare(a.Organization, b.Organization); c != 0 {
			return c
		}
		if c := strings.Compare(a.Contract, b.Contract); c != 0 {
			return c
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return out, nil
}

func projectCustomerProfile(row readaccess.Projection) customerProfileView {
	return customerProfileView{
		ID:            row.ID,
		Code:          stringField(row.Fields, "code"),
		Name:          stringField(row.Fields, "name"),
		FullName:      stringField(row.Fields, "fullName"),
		INN:           stringField(row.Fields, "inn"),
		Phone:         stringField(row.Fields, "phone"),
		Email:         stringField(row.Fields, "email"),
		ContactPerson: stringField(row.Fields, "contactPerson"),
	}
}

func stringField(fields map[string]any, key string) string {
	v, ok := fields[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if str, ok := v.(interface{ String() string }); ok {
		return str.String()
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return ""
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.String {
		return rv.String()
	}
	return ""
}

func moneyStringField(fields map[string]any, key string) string {
	v, ok := fields[key]
	if !ok || v == nil {
		return ""
	}
	switch n := v.(type) {
	case types.MinorUnits:
		return strconv.FormatInt(int64(n), 10)
	case int64:
		return strconv.FormatInt(n, 10)
	case string:
		return n
	}
	return ""
}

func timeField(fields map[string]any, key string) time.Time {
	v, ok := fields[key]
	if !ok || v == nil {
		return time.Time{}
	}
	switch t := v.(type) {
	case time.Time:
		return t
	case *time.Time:
		if t != nil {
			return *t
		}
	}
	return time.Time{}
}

func uuidField(fields map[string]any, key string) *id.ID {
	v, ok := fields[key]
	if !ok || v == nil {
		return nil
	}
	switch u := v.(type) {
	case id.ID:
		if id.IsNil(u) {
			return nil
		}
		return &u
	case *id.ID:
		if u == nil || id.IsNil(*u) {
			return nil
		}
		return u
	case string:
		parsed, err := id.Parse(u)
		if err != nil || id.IsNil(parsed) {
			return nil
		}
		return &parsed
	}
	return nil
}

func canReadEntity(ctx context.Context, reads *readaccess.Service, key string) bool {
	_, err := reads.Require(ctx, key)
	return err == nil
}

func digitsOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s)
}
