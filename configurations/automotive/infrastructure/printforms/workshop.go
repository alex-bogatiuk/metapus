package printforms

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/workshop_place"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	base "github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

var (
	WorkshopIssue  = form("workshop_issue_place", "Выдача в цех с местом выполнения")
	WorkshopReturn = form("workshop_return_place", "Возврат из цеха с местом выполнения")
)

// Workshop prints the base's forms with the place in the car service.
type Workshop struct {
	Issued   func(*workshop_issue.WorkshopIssue) workshop_place.Place
	Returned func(*workshop_return.WorkshopReturn) workshop_place.Place
}

// Issue fills the form of an issue.
func (w Workshop) Issue(ctx context.Context, doc *workshop_issue.WorkshopIssue, policy *security.FieldPolicy) (*printing.PrintData, error) {
	data, err := base.WorkshopIssue(ctx, doc, policy)
	if err != nil {
		return nil, err
	}
	return data, addPlace(ctx, data, w.Issued(doc), policy)
}

// Return fills the form of a return.
func (w Workshop) Return(ctx context.Context, doc *workshop_return.WorkshopReturn, policy *security.FieldPolicy) (*printing.PrintData, error) {
	data, err := base.WorkshopReturn(ctx, doc, policy)
	if err != nil {
		return nil, err
	}
	return data, addPlace(ctx, data, w.Returned(doc), policy)
}

// addPlace names the place the reader may see; what is hidden is told so.
func addPlace(ctx context.Context, data *printing.PrintData, place workshop_place.Place, policy *security.FieldPolicy) error {
	reader, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Нет доступа к справочникам автосервиса")
	}
	var d details
	for _, ref := range []struct {
		label, column, catalog string
		value                  *id.ID
	}{
		{"Подразделение", "department_id", "department", place.DepartmentID},
		{"Цех", "workshop_id", "workshop", place.WorkshopID},
		{"Пост", "service_bay_id", "service_bay", place.ServiceBayID},
	} {
		if policy != nil && !policy.IsFieldAllowed(ref.column) {
			d.add(ref.label, "скрыто")
			continue
		}
		if ref.value == nil {
			continue
		}
		rows, err := reader.ReadIDsWithDeletionMarked(ctx, ref.catalog, []id.ID{*ref.value})
		if err != nil && !apperror.IsForbidden(err) {
			return err
		}
		name := "скрыто"
		if len(rows) == 1 {
			name, _ = rows[0].Fields["name"].(string)
		}
		d.add(ref.label, name)
	}
	data.Table.HeaderRows = append(data.Table.HeaderRows, d.fields...)
	return nil
}
