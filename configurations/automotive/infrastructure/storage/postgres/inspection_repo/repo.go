// Package inspection_repo keeps the signed revisions of vehicle inspections
// and reads what an act needs from its references.
package inspection_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Store is the storage of the revisions. An act is locked by its own row,
// which every posting and every change of its files holds.
type Store struct{}

var _ inspection.Revisions = Store{}

func db(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

const selectRevisions = `SELECT revision, signed_at, signed_by, digest, content FROM automotive_inspection_revisions WHERE inspection_id = $1`

func scanRevision(row pgx.CollectableRow) (inspection.Revision, error) {
	var (
		r       inspection.Revision
		content []byte
	)
	if err := row.Scan(&r.Number, &r.SignedAt, &r.SignedBy, &r.Digest, &content); err != nil {
		return r, err
	}
	return r, json.Unmarshal(content, &r.Content)
}

func (Store) Last(ctx context.Context, act id.ID) (*inspection.Revision, error) {
	return one(ctx, selectRevisions+` ORDER BY revision DESC LIMIT 1`, act)
}

// Find gives a revision by its number.
func (Store) Find(ctx context.Context, act id.ID, number int) (*inspection.Revision, error) {
	found, err := one(ctx, selectRevisions+` AND revision = $2`, act, number)
	if err == nil && found == nil {
		return nil, apperror.NewNotFound("Редакция акта", number)
	}
	return found, err
}

func one(ctx context.Context, query string, args ...any) (*inspection.Revision, error) {
	rows, err := db(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read inspection revision: %w", err)
	}
	found, err := pgx.CollectExactlyOneRow(rows, scanRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read inspection revision: %w", err)
	}
	return &found, nil
}

// List gives the revisions of an act, the last one first.
func (Store) List(ctx context.Context, act id.ID) ([]inspection.Revision, error) {
	rows, err := db(ctx).Query(ctx, selectRevisions+` ORDER BY revision DESC`, act)
	if err != nil {
		return nil, fmt.Errorf("list inspection revisions: %w", err)
	}
	found, err := pgx.CollectRows(rows, scanRevision)
	if err != nil {
		return nil, fmt.Errorf("list inspection revisions: %w", err)
	}
	return found, nil
}

func (Store) Add(ctx context.Context, act id.ID, number int, by id.ID, digest string, content []byte, files []id.ID) error {
	if _, err := db(ctx).Exec(ctx, `INSERT INTO automotive_inspection_revisions(inspection_id, revision, signed_by, digest, content, files)
		VALUES ($1, $2, $3, $4, $5, $6)`, act, number, by, digest, content, files); err != nil {
		return fmt.Errorf("sign inspection: %w", err)
	}
	if _, err := db(ctx).Exec(ctx, `UPDATE doc_vehicle_inspections SET revision = $2 WHERE id = $1`, act, number); err != nil {
		return fmt.Errorf("number inspection revision: %w", err)
	}
	return nil
}

func (Store) Signed(ctx context.Context, act id.ID, files []id.ID) ([]id.ID, error) {
	rows, err := db(ctx).Query(ctx, `SELECT DISTINCT file FROM automotive_inspection_revisions, unnest(files) AS file
		WHERE inspection_id = $1 AND file = ANY($2)`, act, files)
	if err != nil {
		return nil, fmt.Errorf("find signed files: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("find signed files: %w", err)
	}
	return found, nil
}

// Describe reads the names an act shows: they are the workshop's record, so the
// rights of whoever signs do not cut them. A print form hides from its reader
// those the reader may not see.
func Describe(ctx context.Context, act *inspection.VehicleInspection) (inspection.Content, error) {
	content := inspection.Content{Act: *act, Names: map[string]string{}}
	content.Act.Extensions = nil
	var equipment, reasons []id.ID
	for _, line := range act.Equipment {
		equipment = append(equipment, line.EquipmentID)
	}
	for _, line := range act.Findings {
		if line.ReasonID != nil {
			reasons = append(reasons, *line.ReasonID)
		}
	}
	rows, err := db(ctx).Query(ctx, `
		SELECT id, name FROM cat_organizations WHERE id = $1
		UNION ALL SELECT id, name FROM cat_counterparties WHERE id = $2
		UNION ALL SELECT id, name FROM cat_employees WHERE id = $3
		UNION ALL SELECT id, name FROM cat_vehicles WHERE id = $4
		UNION ALL SELECT id, name FROM cat_vehicle_equipment WHERE id = ANY($5)
		UNION ALL SELECT id, name FROM cat_repair_reasons WHERE id = ANY($6)`,
		act.OrganizationID, act.CustomerID, act.AdvisorID, act.VehicleID, equipment, reasons)
	if err != nil {
		return content, fmt.Errorf("read inspection references: %w", err)
	}
	var (
		key  id.ID
		name string
	)
	if _, err := pgx.ForEachRow(rows, []any{&key, &name}, func() error {
		content.Names[key.String()] = name
		return nil
	}); err != nil {
		return content, fmt.Errorf("read inspection references: %w", err)
	}
	if act.VehicleID == nil {
		return content, nil
	}
	err = db(ctx).QueryRow(ctx, `SELECT plate, vin FROM cat_vehicles WHERE id = $1`, act.VehicleID).Scan(&content.Plate, &content.VIN)
	if err != nil {
		return content, fmt.Errorf("read inspected vehicle: %w", err)
	}
	return content, nil
}

// Basis is what an act must share with the document it is made for.
type Basis struct {
	OrganizationID, VehicleID *id.ID
}

func BasisOf(ctx context.Context, ref entity.TypedRef) (Basis, error) {
	var b Basis
	query := `SELECT organization_id, NULL::uuid FROM doc_repair_requests WHERE id = $1`
	if ref.Type == work_order.Definition.Name {
		query = `SELECT w.organization_id, a.vehicle_id FROM doc_work_orders w LEFT JOIN doc_work_orders__automotive a ON a.id = w.id WHERE w.id = $1`
	}
	err := db(ctx).QueryRow(ctx, query, ref.ID).Scan(&b.OrganizationID, &b.VehicleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, apperror.NewValidation("Выберите доступное основание акта").WithDetail("field", "basis")
	}
	if err != nil {
		return b, fmt.Errorf("read the basis of an inspection: %w", err)
	}
	return b, nil
}

// EquipmentList is what a new act checks, in the order of the codes.
func EquipmentList(ctx context.Context) ([]id.ID, error) {
	rows, err := db(ctx).Query(ctx, `SELECT id FROM cat_vehicle_equipment WHERE NOT deletion_mark AND NOT is_folder ORDER BY code, name, id LIMIT 200`)
	if err != nil {
		return nil, fmt.Errorf("list vehicle equipment: %w", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("list vehicle equipment: %w", err)
	}
	return found, nil
}

// VehicleByVIN finds the only car with a whole VIN. The caller checks that its
// reader may see it.
func VehicleByVIN(ctx context.Context, vin string) (*id.ID, error) {
	var car id.ID
	err := db(ctx).QueryRow(ctx, `SELECT id FROM cat_vehicles WHERE vin = $1 AND length(vin) = 17 AND NOT deletion_mark`, vin).Scan(&car)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find vehicle by VIN: %w", err)
	}
	return &car, nil
}
