package printforms

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/attachment"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

var InspectionForm = form("vehicle_inspection", "Акт осмотра автомобиля")

// Inspection prints the act: a signed one from its stored revision, a draft
// from what it holds now.
type Inspection struct {
	Revisions inspection.Revisions
	Content   func(context.Context, *inspection.VehicleInspection) (inspection.Content, error)
	Files     func(context.Context) (attachment.Reader, error)
}

func (f Inspection) Print(ctx context.Context, act *inspection.VehicleInspection, _ *security.FieldPolicy) (*printing.PrintData, error) {
	if act.IsPosted() {
		revision, err := f.Revisions.Last(ctx, act.ID)
		if err != nil {
			return nil, err
		}
		if revision == nil {
			return nil, apperror.NewConflict("У проведённого акта нет подписанной редакции. Отмените проведение и подпишите акт заново")
		}
		return f.Revision(ctx, act, revision)
	}
	content, err := f.Content(ctx, act)
	if err != nil {
		return nil, err
	}
	return f.build(ctx, act.ID, content, "Черновик, не подписан")
}

// Revision prints the act as it was signed.
func (f Inspection) Revision(ctx context.Context, act *inspection.VehicleInspection, r *inspection.Revision) (*printing.PrintData, error) {
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	note := fmt.Sprintf("Редакция %d от %s, код %s", r.Number, r.SignedAt.In(loc).Format("02.01.2006 15:04"), r.Code())
	return f.build(ctx, act.ID, r.Content, note)
}

func (f Inspection) build(ctx context.Context, object id.ID, content inspection.Content, note string) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, inspection.Definition.Key, "number", "date", "description", "organization_id", "vehicle_id", "customer_id", "client_name", "advisor_id", "mileage", "fuel_level",
		"equipment.equipment_id", "equipment.presence", "equipment.comment", "damages.zone", "damages.kind", "damages.description", "findings.reason_id", "findings.description") != nil {
		return nil, apperror.NewForbidden("Для печати акта нужен доступ ко всему его содержанию")
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	act := content.Act
	d, plate, vin, err := shownNames(ctx, reads, content)
	if err != nil {
		return nil, err
	}
	named := func(label string, key *id.ID) {
		if key != nil {
			d.add(label, d.name(*key))
		}
	}
	named("Сервис", act.OrganizationID)
	named("Автомобиль", act.VehicleID)
	d.add("Госномер", plate)
	d.add("VIN", vin)
	named("Клиент", act.CustomerID)
	d.add("Автомобиль передал", act.ClientName)
	if act.Mileage > 0 {
		d.add("Пробег", strconv.Itoa(act.Mileage)+" км")
	} else {
		d.add("Пробег", "не указан")
	}
	d.add("Топливо или заряд", inspection.FuelLevels.Label(act.FuelLevel))
	named("Осмотр провёл", act.AdvisorID)
	d.add("Комментарий", act.Description)

	table := &printing.PrintTable{
		Title: InspectionForm.Label, Subtitle: "№ " + act.Number + " от " + act.Date.In(loc).Format("02.01.2006") + ". " + note,
		Columns:        []printing.PrintColumn{{Label: "№"}, {Label: "Что проверено"}, {Label: "Состояние"}, {Label: "Примечание"}},
		SignatureBlock: printing.HorizontalSignatures("Автомобиль осмотрел", "С состоянием автомобиля согласен"),
	}
	section := func(title string, n int, row func(i int) []string) {
		table.Rows = append(table.Rows, printing.PrintTableRow{Values: []string{"", title, "", ""}})
		if n == 0 {
			table.Rows = append(table.Rows, printing.PrintTableRow{Values: []string{"", "Не отмечено", "", ""}})
		}
		for i := range n {
			table.Rows = append(table.Rows, printing.PrintTableRow{Values: append([]string{strconv.Itoa(i + 1)}, row(i)...)})
		}
	}
	section("КОМПЛЕКТНОСТЬ", len(act.Equipment), func(i int) []string {
		l := act.Equipment[i]
		return []string{d.name(l.EquipmentID), inspection.Presences.Label(l.Presence), l.Comment}
	})
	section("ПОВРЕЖДЕНИЯ", len(act.Damages), func(i int) []string {
		l := act.Damages[i]
		zone, _ := inspection.CarScheme.Find(l.Zone)
		return []string{zone.Label, inspection.DamageKinds.Label(l.Kind), l.Description}
	})
	if len(act.Findings) > 0 {
		section("ВЫЯВЛЕНО ПРИ ОСМОТРЕ", len(act.Findings), func(i int) []string {
			l := act.Findings[i]
			if l.ReasonID == nil {
				return []string{l.Description, "Требует решения клиента", ""}
			}
			return []string{d.name(*l.ReasonID), "Требует решения клиента", l.Description}
		})
	}
	table.HeaderRows = d.fields
	scheme, err := damageScheme(act.Damages)
	if err != nil {
		return nil, err
	}
	table.Figures = []printing.PrintPicture{scheme}
	if err := f.photos(ctx, object, content.Files, render.MaxPagePictures-len(scheme.Data), table); err != nil {
		return nil, err
	}
	return &printing.PrintData{FormLabel: InspectionForm.Label, Table: table}, nil
}

// shownNames keeps the names of the act that its reader may see in the records
// they come from.
func shownNames(ctx context.Context, reads *readaccess.Service, content inspection.Content) (d details, plate, vin string, err error) {
	act := content.Act
	d.names = map[id.ID]string{}
	keys := map[string][]id.ID{}
	add := func(key string, value *id.ID) {
		if value != nil {
			keys[key] = append(keys[key], *value)
		}
	}
	add("organization", act.OrganizationID)
	add("vehicle", act.VehicleID)
	add("counterparty", act.CustomerID)
	add("employee", act.AdvisorID)
	for _, l := range act.Equipment {
		add("vehicle_equipment", &l.EquipmentID)
	}
	for _, l := range act.Findings {
		add("repair_reason", l.ReasonID)
	}
	for key, ids := range keys {
		rows, err := reads.ReadIDsWithDeletionMarked(ctx, key, ids)
		if apperror.IsForbidden(err) {
			continue
		}
		if err != nil {
			return d, "", "", err
		}
		for _, row := range rows {
			if _, visible := row.Fields["name"]; visible {
				d.names[row.ID] = content.Name(row.ID)
			}
			if key == "vehicle" {
				if _, visible := row.Fields["plate"]; visible {
					plate = content.Plate
				}
				if _, visible := row.Fields["vin"]; visible {
					vin = content.VIN
				}
			}
		}
	}
	return d, plate, vin, nil
}

// photos puts the photographs of the act after its signatures. Files that are
// no pictures are named: the paper tells everything that was signed with it.
func (f Inspection) photos(ctx context.Context, object id.ID, files []inspection.File, budget int, table *printing.PrintTable) error {
	var pictures, others []inspection.File
	for _, file := range files {
		if attachment.PreviewOf(file.MediaType) == attachment.PreviewImage {
			pictures = append(pictures, file)
		} else {
			others = append(others, file)
		}
	}
	side := 1000
	switch {
	case len(pictures) > 30:
		side = 560
	case len(pictures) > 12:
		side = 800
	}
	if len(pictures) > 0 {
		reader, err := f.Files(ctx)
		if err != nil {
			return err
		}
		for _, file := range pictures {
			picture, err := photo(ctx, reader, object, file, side, min(200_000, budget/len(pictures)))
			if errors.Is(err, render.ErrPicture) {
				others = append(others, file)
				continue
			}
			if err != nil {
				return err
			}
			picture.Caption = strconv.Itoa(len(table.Photos)+1) + ". " + file.Name
			table.Photos = append(table.Photos, picture)
		}
		table.PhotosTitle = "Фотографии к акту: " + strconv.Itoa(len(table.Photos))
	}
	if len(others) > 0 {
		names := make([]string, len(others))
		for i, file := range others {
			names[i] = file.Name
		}
		table.Rows = append(table.Rows, printing.PrintTableRow{Values: []string{"", "ПРИЛОЖЕННЫЕ ФАЙЛЫ", "", strings.Join(names, ", ")}})
	}
	return nil
}

func photo(ctx context.Context, reader attachment.Reader, object id.ID, file inspection.File, side, budget int) (printing.PrintPicture, error) {
	stored, content, err := reader.Open(ctx, object, file.ID)
	if err != nil {
		return printing.PrintPicture{}, err
	}
	if hex.EncodeToString(stored.SHA256) != file.SHA256 {
		return printing.PrintPicture{}, apperror.NewConflict("Фотография «" + file.Name + "» отличается от подписанной")
	}
	return render.Photo(content, side, budget)
}
