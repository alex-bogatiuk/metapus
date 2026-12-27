package vehicle_repo

import (
	"context"
	"fmt"
	"time"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	m "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/maintenance"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

func CheckEstimateOwners(ctx context.Context, r *request.RepairRequest) error {
	if r.TrimID == nil && r.WorkshopID == nil {
		return nil
	}
	var trim, shop bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
 SELECT $1::uuid IS NULL OR EXISTS (SELECT 1 FROM cat_vehicle_trims WHERE id=$1 AND owner_id=$2),
 $3::uuid IS NULL OR EXISTS (SELECT 1 FROM cat_workshops WHERE id=$3 AND owner_id=$4)`, r.TrimID, r.ModelID, r.WorkshopID, r.DepartmentID).Scan(&trim, &shop)
	if err != nil {
		return fmt.Errorf("check estimate owners: %w", err)
	}
	if !trim || r.TrimID != nil && !readable(ctx, "vehicle_trim", *r.TrimID, "owner_id") {
		return apperror.NewValidation("Проверьте модель и комплектацию")
	}
	if !shop || r.WorkshopID != nil && !readable(ctx, "workshop", *r.WorkshopID, "owner_id") {
		return apperror.NewValidation("Проверьте подразделение и цех")
	}
	return nil
}

// Packages returns candidates only. The caller projects them through readaccess.
func (Reader) Packages(ctx context.Context, reason id.ID) ([]id.ID, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, "work_package", "reason_id") != nil {
		return nil, apperror.NewForbidden("Нет доступа к пакетам ТО")
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT id FROM cat_work_packages WHERE reason_id=$1 AND NOT deletion_mark ORDER BY name,id`, reason)
	if err != nil {
		return nil, fmt.Errorf("read maintenance packages: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var key id.ID
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		ids = append(ids, key)
	}
	return ids, rows.Err()
}

// workClasses reads the add-on fields of items already authorized by the caller.
func (Reader) workClasses(ctx context.Context, items []id.ID) (map[id.ID]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT id,work_class_id FROM cat_items__automotive WHERE id=ANY($1) AND work_class_id IS NOT NULL`, items)
	if err != nil {
		return nil, fmt.Errorf("read work classes: %w", err)
	}
	defer rows.Close()
	result := make(map[id.ID]id.ID, len(items))
	for rows.Next() {
		var key, class id.ID
		if err := rows.Scan(&key, &class); err != nil {
			return nil, err
		}
		result[key] = class
	}
	return result, rows.Err()
}

func (Reader) Names(ctx context.Context, key string, keys []id.ID) (map[id.ID]string, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || key == "item" && reads.RequireFields(ctx, key, "kind", "unit", "is_folder") != nil {
		return nil, apperror.NewForbidden("Нет доступа к подбору")
	}
	if err := reads.RequireFields(ctx, key, "name"); err != nil {
		return nil, err
	}
	rows, err := reads.ReadIDs(ctx, key, keys)
	if err != nil {
		return nil, err
	}
	result := make(map[id.ID]string, len(rows))
	for _, row := range rows {
		if folder, _ := row.Fields["isFolder"].(bool); !folder {
			result[row.ID], _ = row.Fields["name"].(string)
		}
	}
	return result, nil
}

func (Reader) Components(ctx context.Context, sources []entity.TypedRef) ([]m.Component, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Нет доступа к составу")
	}
	rows, err := m.Components.SliceLast(ctx, time.Time{}, information.Filter{"source": sources})
	if err != nil {
		return nil, err
	}
	return readaccess.ReadableRecords(ctx, reads, m.Components.Key(), rows, "source", "item_id", "model_id", "trim_id", "quantity")
}

func (repo Reader) Conditions(ctx context.Context, r *request.RepairRequest, items []id.ID) (request.Conditions, error) {
	var rules request.Conditions
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, "item", "time_norm", "hourly", "work_class_id") != nil {
		return rules, apperror.NewForbidden("Нет доступа к условиям работы")
	}
	if r.ModelID != nil {
		rows, err := m.Norms.SliceLast(ctx, r.Date, information.Filter{"item_id": items, "model_id": *r.ModelID})
		if err != nil {
			return rules, err
		}
		rows, err = readaccess.ReadableRecords(ctx, reads, m.Norms.Key(), rows, "item_id", "model_id", "trim_id", "hours")
		if err != nil {
			return rules, err
		}
		rules.Norms = map[id.ID][]m.Norm{}
		for _, row := range rows {
			rules.Norms[row.ItemID] = append(rules.Norms[row.ItemID], row)
		}
	}
	classes, err := repo.workClasses(ctx, items)
	if err != nil {
		return rules, err
	}
	if r.TrimID != nil && len(classes) < len(items) {
		if err := reads.RequireFields(ctx, "vehicle_trim", "work_class_id"); err != nil {
			return rules, err
		}
		trim, err := reads.ReadOne(ctx, "vehicle_trim", *r.TrimID)
		if err != nil {
			return rules, err
		}
		if fallback, ok := trim.Fields["workClassId"].(id.ID); ok {
			for _, key := range items {
				if id.IsNil(classes[key]) {
					classes[key] = fallback
				}
			}
		}
	}
	if len(classes) == 0 {
		return rules, err
	}
	ids := make([]id.ID, 0, len(classes))
	unique := map[id.ID]bool{}
	for _, key := range classes {
		if !unique[key] {
			ids = append(ids, key)
			unique[key] = true
		}
	}
	visible, err := reads.ReadIDs(ctx, "work_class", ids)
	if err != nil {
		return rules, err
	}
	rules.Classes = classes
	if len(visible) != len(ids) {
		return rules, apperror.NewValidation("Проверьте доступность класса работ")
	}
	if r.OrganizationID == nil {
		return rules, apperror.NewValidation("Для подбора тарифа укажите организацию")
	}
	rows, err := m.Tariffs.SliceLast(ctx, r.Date, information.Filter{"organization_id": *r.OrganizationID, "currency_id": r.CurrencyID, "work_class_id": ids})
	if err != nil {
		return rules, err
	}
	rows, err = readaccess.ReadableRecords(ctx, reads, m.Tariffs.Key(), rows, "period", "organization_id", "currency_id", "work_class_id", "repair_kind_id", "workshop_id", "price_type_id", "rate")
	if err != nil {
		return rules, err
	}

	rules.Tariffs = rows
	rules.Location, err = postgres.TenantLocation(ctx)
	return rules, err
}
