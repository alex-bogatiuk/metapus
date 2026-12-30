package content

import (
	"context"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle_equipment"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/choice"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	service "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/inspection_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

const _revisions = "inspection_revisions"

type revisionRequest struct {
	InspectionID id.ID `json:"inspectionId" meta:"label:Акт осмотра,ref:vehicle_inspection" binding:"required"`
	Revision     int   `json:"revision" meta:"label:Редакция" binding:"omitempty,gt=0"`
}

func registerInspections(reg *registry.Registry, visit func(*work_order.WorkOrder) service.Reception) {
	registerInspectionLists()
	reg.RegisterCatalog(registry.Catalog[vehicle_equipment.VehicleEquipment](registry.Presentation{
		Singular: "Предмет комплектности", Plural: "Комплектность автомобиля", NewLabel: "Новый предмет комплектности", Genitive: "предмет комплектности", GenitivePlural: "предметов комплектности",
		Description: "Что мастер проверяет при приёмке. Список попадает в новые акты осмотра.",
	}).Option(AutoService))

	hold := registry.HoldOption(reg, AutoService)
	store := inspection_repo.Store{}
	docs := registry.Document[inspection.VehicleInspection](registry.Presentation{
		Singular: "Акт осмотра", Plural: "Акты осмотра", NewLabel: "Новый акт осмотра", Genitive: "акт осмотра", GenitivePlural: "актов осмотра",
		Description: "Проведение подписывает акт: его содержание и фотографии сохраняются такими, какими их увидел клиент.",
	}).Option(AutoService)
	content := func(ctx context.Context, act *inspection.VehicleInspection) (inspection.Content, error) {
		c, err := inspection_repo.Describe(ctx, act)
		if err != nil {
			return c, err
		}
		reader, err := docs.Files(ctx)
		if err != nil {
			return c, err
		}
		files, err := reader.List(ctx, act.ID)
		if err != nil {
			return c, err
		}
		for _, f := range files {
			c.Files = append(c.Files, inspection.File{ID: f.ID, Name: f.Name, MediaType: f.MediaType, SHA256: hex.EncodeToString(f.SHA256)})
		}
		return c, nil
	}
	forms := printforms.Inspection{Revisions: store, Content: content, Files: docs.Files}
	docs.FixedWhenPosted().
		Print(forms.Print, printforms.InspectionForm).
		ProtectFiles(inspection.KeepSigned(store)).
		FillPart("equipment", "Заполнить", fillEquipment).
		Configure(func(s *domain.BaseDocumentService[*inspection.VehicleInspection]) {
			prepare := func(ctx context.Context, act *inspection.VehicleInspection) error {
				on, err := hold(ctx)
				if err != nil {
					return err
				}
				if !on {
					return apperror.NewValidation("Включите автосервис")
				}
				org := settlement_parties_repo.Reader{}
				if act.OrganizationID == nil {
					act.OrganizationID, err = settlement_parties.DefaultOrganization(ctx, org)
				} else {
					err = settlement_parties.Check(ctx, org, settlement_parties.Parties{OrganizationID: act.OrganizationID})
				}
				if err != nil {
					return err
				}
				refs := references{}
				refs.add("vehicle", act.VehicleID)
				refs.add("counterparty", act.CustomerID)
				refs.add("employee", act.AdvisorID)
				for _, l := range act.Equipment {
					refs.add(vehicle_equipment.Definition.Key, &l.EquipmentID)
				}
				for _, l := range act.Findings {
					refs.add("repair_reason", l.ReasonID)
				}
				if err := refs.check(ctx, "Проверьте доступность автомобиля, сотрудника и справочников акта"); err != nil {
					return err
				}
				return checkInspectionBasis(ctx, act)
			}
			hooks := s.GetHooks()
			hooks.OnBeforeCreate(prepare)
			hooks.OnBeforeUpdate(func(ctx context.Context, act *inspection.VehicleInspection) error {
				stored, err := s.GetByIDForUpdate(ctx, act.ID)
				if err != nil {
					return err
				}
				if err := inspection.Editable(stored); err != nil {
					return err
				}
				act.Revision = stored.Revision
				return prepare(ctx, act)
			})
			hooks.OnBeforeDelete(func(ctx context.Context, act *inspection.VehicleInspection) error {
				last, err := store.Last(ctx, act.ID)
				if err != nil || last == nil {
					return err
				}
				return apperror.NewConflict("Акт был подписан, поэтому его нельзя удалить. Поставьте пометку удаления")
			})
			hooks.On(domain.TransactionPost, func(ctx context.Context, act *inspection.VehicleInspection) error {
				if err := checkInspectionBasis(ctx, act); err != nil {
					return err
				}
				signer, err := id.Parse(appctx.GetUserID(ctx))
				if err != nil || id.IsNil(signer) {
					return apperror.NewForbidden("Не удалось определить сотрудника")
				}
				c, err := content(ctx, act)
				if err != nil {
					return err
				}
				return inspection.Sign(ctx, store, act, c, signer)
			})
			syncRecommendations(func(event domain.HookEvent, sync func(context.Context, *inspection.VehicleInspection) error) {
				hooks.On(event, sync)
			}, inspection.Definition.Name)
		})
	reg.RegisterDocument(docs)
	registerInspectionRevisions(reg, docs, store, forms)

	reg.RegisterBasis(registry.Basis("Акт осмотра", func(ctx context.Context, r *request.RepairRequest, act *inspection.VehicleInspection) error {
		act.OrganizationID, act.ClientName, act.AdvisorID = r.OrganizationID, r.ClientName, r.AdvisorID
		order, err := vehicle_repo.OrderOf(ctx, r)
		if err != nil {
			return err
		}
		var car *id.ID
		if order != nil {
			car = order.VehicleID
			act.CustomerID = &order.CustomerID
		} else if car, err = inspection_repo.VehicleByVIN(ctx, r.VIN); err != nil {
			return err
		}
		return fillInspection(ctx, act, car)
	}))
	reg.RegisterBasis(registry.Basis("Акт осмотра", func(ctx context.Context, o *work_order.WorkOrder, act *inspection.VehicleInspection) error {
		v := visit(o)
		act.OrganizationID, act.CustomerID, act.AdvisorID, act.Mileage = o.OrganizationID, &o.CustomerID, v.AdvisorID, v.Mileage
		return fillInspection(ctx, act, v.VehicleID)
	}))
}

// fillInspection completes an act made for a visit with what its author may read.
func fillInspection(ctx context.Context, act *inspection.VehicleInspection, car *id.ID) error {
	if vehicle_repo.Readable(ctx, "vehicle", car) {
		act.VehicleID = car
		if act.CustomerID == nil && vehicle_repo.Readable(ctx, "vehicle", car, "proprietor_id") {
			card, err := vehicle_repo.CardOf(ctx, *car)
			if err != nil {
				return err
			}
			act.CustomerID = card.Owner
		}
	}
	if act.CustomerID != nil && (id.IsNil(*act.CustomerID) || !vehicle_repo.Readable(ctx, "counterparty", act.CustomerID, "name")) {
		act.CustomerID = nil
	}
	if act.ClientName == "" && act.CustomerID != nil {
		name, _, err := vehicle_repo.Contact(ctx, *act.CustomerID)
		if err != nil {
			return err
		}
		act.ClientName = name
	}
	return fillEquipment(ctx, act)
}

func fillEquipment(ctx context.Context, act *inspection.VehicleInspection) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Недоступны справочники автосервиса")
	}
	items, err := inspection_repo.EquipmentList(ctx)
	if err != nil {
		return err
	}
	rows, err := reads.ReadIDs(ctx, vehicle_equipment.Definition.Key, items)
	if err != nil {
		return err
	}
	readable := make(map[id.ID]bool, len(rows))
	for _, row := range rows {
		readable[row.ID] = true
	}
	act.Equipment = nil
	for _, item := range items {
		if readable[item] {
			act.Equipment = append(act.Equipment, inspection.Equipment{LineID: id.New(), LineNo: len(act.Equipment) + 1, EquipmentID: item, Presence: inspection.Present})
		}
	}
	return nil
}

// checkInspectionBasis keeps the act and the visit it belongs to on one
// organization and one car.
func checkInspectionBasis(ctx context.Context, act *inspection.VehicleInspection) error {
	if act.Basis.IsZero() {
		return nil
	}
	basis, err := inspection_repo.BasisOf(ctx, act.Basis)
	if err != nil {
		return err
	}
	if basis.OrganizationID != nil && act.OrganizationID != nil && *basis.OrganizationID != *act.OrganizationID {
		return apperror.NewValidation("Организация акта отличается от организации основания").WithDetail("field", "organizationId")
	}
	if basis.VehicleID != nil && act.VehicleID != nil && *basis.VehicleID != *act.VehicleID {
		return apperror.NewValidation("Автомобиль акта отличается от автомобиля заказ-наряда").WithDetail("field", "vehicleId")
	}
	return nil
}

type revisionView struct {
	Revision int       `json:"revision"`
	Code     string    `json:"code"`
	SignedAt time.Time `json:"signedAt"`
	SignedBy string    `json:"signedBy"`
	Files    int       `json:"files"`
}

func registerInspectionRevisions(reg *registry.Registry, docs *registry.AutoDocument[inspection.VehicleInspection, *inspection.VehicleInspection], store inspection_repo.Store, forms printforms.Inspection) {
	reg.RegisterProcessing(registry.Processing[revisionRequest]{
		Key: _revisions, Label: "Подписанные редакции акта осмотра", Subsystem: "Продажи", Option: AutoService.Key(), Description: "Каждая редакция печатается такой, какой её подписали.",
		Commands: []processing.Command[revisionRequest]{
			{Key: "list", Label: "Показать редакции", Preview: func(ctx context.Context, p revisionRequest) (processing.Result, error) {
				act, err := docs.ReadForProcessing(ctx, _revisions, p.InspectionID, false)
				if err != nil {
					return processing.Result{}, err
				}
				revisions, err := store.List(ctx, act.ID)
				if err != nil {
					return processing.Result{}, err
				}
				signers := make([]id.ID, len(revisions))
				for i, r := range revisions {
					signers[i] = r.SignedBy
				}
				cards, err := postgres.UserCards(ctx, signers)
				if err != nil {
					return processing.Result{}, err
				}
				rows := make([]revisionView, len(revisions))
				for i, r := range revisions {
					rows[i] = revisionView{Revision: r.Number, Code: r.Code(), SignedAt: r.SignedAt, SignedBy: cards[r.SignedBy].DisplayName, Files: len(r.Content.Files)}
				}
				return processing.Output("Подписанные редакции", struct {
					Rows []revisionView `json:"rows"`
				}{rows})
			}},
			{Key: "print", Label: "Открыть редакцию", Preview: func(ctx context.Context, p revisionRequest) (processing.Result, error) {
				act, err := docs.ReadForProcessing(ctx, _revisions, p.InspectionID, false)
				if err != nil {
					return processing.Result{}, err
				}
				revision, err := store.Find(ctx, act.ID, p.Revision)
				if err != nil {
					return processing.Result{}, err
				}
				data, err := forms.Revision(ctx, act, revision)
				if err != nil {
					return processing.Result{}, err
				}
				renderer, err := render.NewRenderer()
				if err != nil {
					return processing.Result{}, err
				}
				var page strings.Builder
				if err := renderer.Render(&page, printing.TableTemplate, data); err != nil {
					return processing.Result{}, err
				}
				return processing.Result{Message: "Акт № " + act.Number + ", редакция " + strconv.Itoa(revision.Number), Page: page.String()}, nil
			}},
		},
	})
}

func registerInspectionLists() {
	registerChoices(inspection.FuelLevels)
	registerChoices(inspection.Presences)
	registerChoices(inspection.DamageKinds)
	zones := make([]metadata.EnumValue, len(inspection.CarScheme.Zones))
	for i, z := range inspection.CarScheme.Zones {
		zones[i] = metadata.EnumValue{Value: string(z.Key), Label: z.Label}
	}
	metadata.RegisterEnum[inspection.Zone](zones)
}

func registerChoices[T ~string](list choice.List[T]) {
	values := make([]metadata.EnumValue, len(list))
	for i, c := range list {
		values[i] = metadata.EnumValue{Value: string(c.Value), Label: c.Label}
	}
	metadata.RegisterEnum[T](values)
}
