package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/workshop_place"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// registerWorkshopPlaces adds the department, the workshop and the bay to the
// documents that issue goods to the workshop and take them back.
func registerWorkshopPlaces(reg *registry.Registry, visit func(*work_order.WorkOrder) work_order_automotive.Reception) {
	const group = "Место выполнения"
	hold := registry.HoldOption(reg, AutoService)
	issued := registry.Extend[workshop_issue.WorkshopIssue, workshop_place.Place](Name, group)
	issued.OnWrite(workshop_place.BeforeWrite[*workshop_issue.WorkshopIssue](vehicle_repo.Reader{}, issued.Table, hold))
	reg.RegisterExtension(issued)
	returned := registry.Extend[workshop_return.WorkshopReturn, workshop_place.Place](Name, group)
	returned.OnWrite(workshop_place.BeforeWrite[*workshop_return.WorkshopReturn](vehicle_repo.Reader{}, returned.Table, hold))
	reg.RegisterExtension(returned)

	registry.ReplacePoint(reg, trade.WorkshopDrafts, func(next workshop.DraftCompleter) workshop.DraftCompleter {
		return workshop_place.Drafts{Next: next, Visit: visit, Place: func(doc workshop.Document) *workshop_place.Place {
			switch doc := doc.(type) {
			case *workshop_issue.WorkshopIssue:
				return issued.Of(doc)
			case *workshop_return.WorkshopReturn:
				return returned.Of(doc)
			}
			return nil
		}}
	})

	forms := printforms.Workshop{Issued: issued.Read, Returned: returned.Read}
	registry.DocumentOutputs[workshop_issue.WorkshopIssue](reg, AutoService).Print(forms.Issue, printforms.WorkshopIssue)
	registry.DocumentOutputs[workshop_return.WorkshopReturn](reg, AutoService).Print(forms.Return, printforms.WorkshopReturn)
}
