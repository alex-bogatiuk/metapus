package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/workshop_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// WorkshopStock is the option «Цеховой учёт»: goods go to the workshop before
// the work order is closed. Without it closing takes them from the warehouse.
var WorkshopStock = registry.NewOption(work_in_progress.Option, "Цеховой учёт",
	registry.OptionDependsOn(WorkOrders), registry.OptionCanDisable(workshop.CanDisable(workshop_repo.Occupied)))

// registerWorkshop declares what the workshop has of the goods of work orders
// and the documents that move them.
func registerWorkshop(reg *registry.Registry, enabled workshop.Enabled, binsEnabled bins.Enabled, analyticsOpts analyticsOptions) {
	reader, access := workshop_repo.Reader{}, workshopAccess{}
	reg.RegisterAccumulation(work_in_progress.Register)
	work_in_progress.Register.Control(composeControl(workshop.Control(reader, enabled), workshopAnalyticsControl(analyticsOpts)))
	issue, giveBack := workshop.FillIssue(reader, access), workshop.FillReturn(reader, access)
	reg.RegisterDocument(workshopIssueRegistration{registry.Document[workshop_issue.WorkshopIssue](registry.Presentation{
		Singular: "Выдача в цех", Plural: "Выдачи в цех", NewLabel: "Новая выдача в цех", Genitive: "выдачу в цех", GenitivePlural: "выдач в цех",
		Description: "Детали и материалы, которые отдали со склада в работу по заказ-наряду. Проведённая выдача сразу уменьшает остаток склада.",
	}).Option(WorkshopStock).
		FillPart("goods", "Заполнить по заказ-наряду", workshop.FillLines[*workshop_issue.WorkshopIssue](issue), WorkshopStock).
		Print(printforms.WorkshopIssue, printforms.WorkshopIssueForm).
		Configure(func(s *domain.BaseDocumentService[*workshop_issue.WorkshopIssue]) {
			configureStockItems(s, func(d *workshop_issue.WorkshopIssue) []workshop_issue.GoodsLine { return d.Goods },
				func(l *workshop_issue.GoodsLine) id.ID { return l.ItemID })
			configureWorkshop(s, reader, access)
			configureBins(s, storage_bin_repo.StoredIn("doc_workshop_issues__goods", "bin_id"), binsEnabled)
			configureAnalytics(s, analytics_repo.StoredIn("doc_workshop_issues__goods", true, true), analyticsOpts)
		})})
	reg.RegisterDocument(workshopReturnRegistration{registry.Document[workshop_return.WorkshopReturn](registry.Presentation{
		Singular: "Возврат из цеха", Plural: "Возвраты из цеха", NewLabel: "Новый возврат из цеха", Genitive: "возврат из цеха", GenitivePlural: "возвратов из цеха",
		Description: "Выданные по заказ-наряду детали и материалы, которые вернули на склад. Вернуть можно не больше, чем выдали с этого склада.",
	}).Option(WorkshopStock).
		FillPart("goods", "Заполнить по выданному", workshop.FillLines[*workshop_return.WorkshopReturn](giveBack), WorkshopStock).
		Print(printforms.WorkshopReturn, printforms.WorkshopReturnForm).
		Configure(func(s *domain.BaseDocumentService[*workshop_return.WorkshopReturn]) {
			configureStockItems(s, func(d *workshop_return.WorkshopReturn) []workshop_return.GoodsLine { return d.Goods },
				func(l *workshop_return.GoodsLine) id.ID { return l.ItemID })
			configureWorkshop(s, reader, access)
			configureBins(s, storage_bin_repo.StoredIn("doc_workshop_returns__goods", "bin_id"), binsEnabled)
			configureAnalytics(s, analytics_repo.StoredIn("doc_workshop_returns__goods", true, true), analyticsOpts)
		})})
	drafts := registry.DeclarePoint[workshop.DraftCompleter](reg, WorkshopDrafts, workshop.Performer{}).Get
	reg.RegisterBasis(registry.Basis("Выдача в цех", workshop.FromWorkOrder[*workshop_issue.WorkshopIssue](issue, drafts)))
	reg.RegisterBasis(registry.Basis("Возврат из цеха", workshop.FromWorkOrder[*workshop_return.WorkshopReturn](giveBack, drafts)))
}

// configureWorkshop completes an issue or a return by its work order
// (workshop.Save) ahead of the settlement hooks: the organization is the work
// order's, not the default one.
func configureWorkshop[T any, PT interface {
	registry.DocumentModel[T]
	settlement_parties.DefaultOrganizationDocument
	workshop.Document
}](s *domain.BaseDocumentService[PT], reader workshop.Reader, access workshop.Access) {
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error { return workshop.Save(ctx, reader, access, doc, nil) })
	s.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
		stored, err := s.Repo.GetByID(ctx, doc.GetID())
		if err != nil {
			return err
		}
		return workshop.Save(ctx, reader, access, doc, stored)
	})
	configureSettlementHooks(s, settlement_parties_repo.Reader{})
}

// workshopAccess answers workshop.Access by the request's read access.
type workshopAccess struct{ workSupplyAccess }

func (workshopAccess) MayReadWorkshop(ctx context.Context, organization id.ID) bool {
	reads, ok := readaccess.FromContext(ctx)
	return !ok || mayReadBalances(ctx, reads, work_in_progress.Register.Key(), organization,
		"organization_id", "work_order_id", "line_code", "item_id", "warehouse_id", "quantity")
}

var _ workshop.Access = workshopAccess{}

// The registrations below declare the fields behind the movements. The customer
// order is found when the document is posted: no field of it says so.
type workshopIssueRegistration struct {
	*registry.AutoDocument[workshop_issue.WorkshopIssue, *workshop_issue.WorkshopIssue]
}

func (workshopIssueRegistration) MovementSources() map[string][]string { return workshopSources() }

type workshopReturnRegistration struct {
	*registry.AutoDocument[workshop_return.WorkshopReturn, *workshop_return.WorkshopReturn]
}

func (workshopReturnRegistration) MovementSources() map[string][]string { return workshopSources() }

func workshopSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "work_order_id": {"work_order_id"}, "warehouse_id": {"warehouse_id"},
		"line_code": {"goods.work_order_line"}, "item_id": {"goods.item_id"},
		"characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity"}, "bin_id": {"goods.bin_id"},
		"customer_order_id": {}, "order_line": {}, "work_code": {},
	}
}

var (
	_ registry.MovementSourceProvider = workshopIssueRegistration{}
	_ registry.MovementSourceProvider = workshopReturnRegistration{}
)
