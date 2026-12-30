package content

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/counterparty_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/organization_trade"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/sales_return"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/tax_correction"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/tax_invoice"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/edo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/closing_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/counterparty"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/organization"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/operation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// ClosingDocuments is the processing key for closing tax documents and EDO.
const ClosingDocuments = "closing_documents"

// OrganizationExtension adds closing-document and EDO settings to organizations.
var OrganizationExtension = registry.Extend[organization.Organization, organization_trade.OrganizationTrade](Name, "Закрывающие документы и ЭДО").
	OnWrite(checkOrgClosingSettings)

// CounterpartyExtension adds EDO and sole-trader OGRNIP date settings to counterparties.
var CounterpartyExtension = registry.Extend[counterparty.Counterparty, counterparty_trade.CounterpartyTrade](Name, "ЭДО")

type closingRevisionWrite struct{}

type closingDesk struct {
	taxInvoices      *registry.AutoDocument[tax_invoice.TaxInvoice, *tax_invoice.TaxInvoice]
	taxCorrections   *registry.AutoDocument[tax_correction.TaxCorrection, *tax_correction.TaxCorrection]
	goodsIssues      *registry.AutoDocument[goods_issue.GoodsIssue, *goods_issue.GoodsIssue]
	workOrders       *registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder]
	salesCorrections *registry.AutoDocument[sales_correction.SalesCorrection, *sales_correction.SalesCorrection]
	salesReturns     *registry.AutoDocument[sales_return.SalesReturn, *sales_return.SalesReturn]
	workOrderOpt     func(context.Context) (bool, error)
}

func checkOrgClosingSettings(ctx context.Context, org *organization.Organization, ext *organization_trade.OrganizationTrade) error {
	if ext == nil {
		return nil
	}
	if fn := strings.TrimSpace(string(ext.DefaultClosingFunction)); fn != "" && !closing.DocFunction(fn).IsPrimary() {
		return apperror.NewValidation("Выберите вид закрывающего документа по умолчанию: Счёт-фактура, УПД (статус 1) или УПД (статус 2)").
			WithDetail("field", "defaultClosingFunction")
	}
	stored, err := closing_repo.OrgSettings(ctx, org.ID)
	if err != nil {
		return err
	}
	if !sameID(stored.EDOAccountID, ext.EDOAccountID) {
		if !permitted(ctx, "catalog:integration_account:update") {
			return apperror.NewForbidden("Нет права настройки подключения ЭДО")
		}
	}
	if ext.EDOAccountID != nil {
		if _, err := edo.ValidateAccount(ctx, *ext.EDOAccountID, false); err != nil {
			return err
		}
	}
	return nil
}

func registerClosing(
	reg *registry.Registry,
	goodsIssues *registry.AutoDocument[goods_issue.GoodsIssue, *goods_issue.GoodsIssue],
	workOrders *registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder],
	salesCorrections *registry.AutoDocument[sales_correction.SalesCorrection, *sales_correction.SalesCorrection],
	salesReturns *registry.AutoDocument[sales_return.SalesReturn, *sales_return.SalesReturn],
	onWorkOrderClosed *func(context.Context, *work_order.WorkOrder) error,
) {
	metadata.RegisterEnum[closing.DocKind]([]metadata.EnumValue{
		{Value: string(closing.KindTaxInvoice), Label: "Счёт-фактура / УПД"},
		{Value: string(closing.KindTaxCorrection), Label: "КСФ / УКД"},
	})
	metadata.RegisterEnum[closing.DocFunction]([]metadata.EnumValue{
		{Value: string(closing.FuncSF), Label: "Счёт-фактура"},
		{Value: string(closing.FuncUPD1), Label: "УПД (статус 1 — СФ и передаточный)"},
		{Value: string(closing.FuncUPD2), Label: "УПД (статус 2 — передаточный)"},
		{Value: string(closing.FuncKSF), Label: "Корректировочный счёт-фактура"},
		{Value: string(closing.FuncUKD1), Label: "УКД (статус 1 — КСФ и изменение стоимости)"},
		{Value: string(closing.FuncUKD2), Label: "УКД (статус 2 — изменение стоимости)"},
	})
	metadata.RegisterEnum[organization_trade.DefaultClosingFunction]([]metadata.EnumValue{
		{Value: string(organization_trade.FuncSF), Label: "Счёт-фактура"},
		{Value: string(organization_trade.FuncUPD1), Label: "УПД (статус 1 — СФ и передаточный)"},
		{Value: string(organization_trade.FuncUPD2), Label: "УПД (статус 2 — передаточный)"},
	})
	metadata.RegisterEnum[closing.EDOState]([]metadata.EnumValue{
		{Value: string(closing.EDODraft), Label: "Черновик"},
		{Value: string(closing.EDOReady), Label: "Готов к отправке"},
		{Value: string(closing.EDOPrepared), Label: "Подготовлен к ЭДО"},
		{Value: string(closing.EDOSignatureRequired), Label: "Требуется подпись"},
		{Value: string(closing.EDOSending), Label: "Отправляется"},
		{Value: string(closing.EDOUnknown), Label: "Требуется сверка"},
		{Value: string(closing.EDOSent), Label: "Отправлен"},
		{Value: string(closing.EDODelivered), Label: "Доставлен"},
		{Value: string(closing.EDOAccepted), Label: "Подписан контрагентом"},
		{Value: string(closing.EDOClarificationRequested), Label: "Запрошено уточнение"},
		{Value: string(closing.EDORejected), Label: "Отклонён"},
		{Value: string(closing.EDOError), Label: "Ошибка отправки"},
	})
	metadata.RegisterEnum[closing.SigningMode]([]metadata.EnumValue{
		{Value: string(closing.SignNone), Label: "Не подписан"},
		{Value: string(closing.SignExternalDetached), Label: "Откреплённая подпись (УКЭП)"},
		{Value: string(closing.SignStagingTestSign), Label: "Тестовая подпись стейджинга"},
	})
	metadata.RegisterEnum[closing.SourceKind]([]metadata.EnumValue{
		{Value: string(closing.SourceGoods), Label: "Товар"},
		{Value: string(closing.SourceService), Label: "Услуга"},
		{Value: string(closing.SourceWork), Label: "Работа"},
	})

	reg.RegisterExtension(OrganizationExtension)
	reg.RegisterExtension(CounterpartyExtension)

	var primaryService atomic.Pointer[domain.BaseDocumentService[*tax_invoice.TaxInvoice]]
	desk := &closingDesk{
		goodsIssues:      goodsIssues,
		workOrders:       workOrders,
		salesCorrections: salesCorrections,
		salesReturns:     salesReturns,
		workOrderOpt:     registry.HoldOption(reg, WorkOrders),
	}

	desk.taxInvoices = registry.Document[tax_invoice.TaxInvoice](registry.Presentation{
		Singular: "Счёт-фактура / УПД", Plural: "Счета-фактуры и УПД",
		NewLabel: "Новый счёт-фактура / УПД", Genitive: "счёт-фактуру / УПД", GenitivePlural: "счетов-фактур и УПД",
		Description: "Первичные закрывающие документы (СФ, УПД статус 1 и 2) по расходным накладным и закрытым заказ-нарядам. Не создают повторных движений по складу, продажам и расчётам.",
	}).FixedWhenPosted().
		Print(desk.printTaxInvoice("upd"), printforms.TaxInvoiceUPDForm).
		Print(desk.printTaxInvoice("sf"), printforms.TaxInvoiceSFForm).
		Configure(func(s *domain.BaseDocumentService[*tax_invoice.TaxInvoice]) {
			if s.PostingEngine != nil {
				primaryService.Store(s)
			}
			s.GetHooks().OnBeforeCreate(desk.beforeCreatePrimary)
			s.GetHooks().OnBeforeUpdate(desk.beforeUpdatePrimary)
			s.GetHooks().On(domain.TransactionPost, desk.onPostPrimary)
			s.GetHooks().On(domain.TransactionUnpost, func(ctx context.Context, doc *tax_invoice.TaxInvoice) error {
				return guardIssuedRevision(ctx, closing.KindTaxInvoice, doc.ID)
			})
			s.GetHooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, doc *tax_invoice.TaxInvoice) error {
				return guardIssuedRevision(ctx, closing.KindTaxInvoice, doc.ID)
			})
			s.GetHooks().OnBeforeDelete(func(ctx context.Context, doc *tax_invoice.TaxInvoice) error {
				return guardIssuedRevision(ctx, closing.KindTaxInvoice, doc.ID)
			})
		})
	reg.RegisterDocument(desk.taxInvoices)

	desk.taxCorrections = registry.Document[tax_correction.TaxCorrection](registry.Presentation{
		Singular: "Корректировочный СФ / УКД", Plural: "Корректировочные СФ и УКД",
		NewLabel: "Новый КСФ / УКД", Genitive: "корректировочный СФ / УКД", GenitivePlural: "корректировочных СФ и УКД",
		Description: "Корректировочные закрывающие документы (КСФ, УКД статус 1 и 2) по возвратам и корректировкам реализации S01 с сохранёнными значениями «было» и «стало».",
	}).FixedWhenPosted().
		Print(desk.printTaxCorrection("ukd"), printforms.TaxCorrectionUKDForm).
		Print(desk.printTaxCorrection("ksf"), printforms.TaxCorrectionKSFForm).
		Configure(func(s *domain.BaseDocumentService[*tax_correction.TaxCorrection]) {
			s.GetHooks().OnBeforeCreate(desk.beforeCreateCorrection)
			s.GetHooks().OnBeforeUpdate(desk.beforeUpdateCorrection)
			s.GetHooks().On(domain.TransactionPost, desk.onPostCorrection)
			s.GetHooks().On(domain.TransactionUnpost, func(ctx context.Context, doc *tax_correction.TaxCorrection) error {
				return guardIssuedRevision(ctx, closing.KindTaxCorrection, doc.ID)
			})
			s.GetHooks().On(domain.TransactionSetDeletionMark, func(ctx context.Context, doc *tax_correction.TaxCorrection) error {
				return guardIssuedRevision(ctx, closing.KindTaxCorrection, doc.ID)
			})
			s.GetHooks().OnBeforeDelete(func(ctx context.Context, doc *tax_correction.TaxCorrection) error {
				return guardIssuedRevision(ctx, closing.KindTaxCorrection, doc.ID)
			})
		})
	reg.RegisterDocument(desk.taxCorrections)

	// Basis rules ("Создать на основании")
	reg.RegisterBasis(registry.Basis("Счёт-фактура / УПД", func(ctx context.Context, src *goods_issue.GoodsIssue, target *tax_invoice.TaxInvoice) error {
		return desk.fillPrimaryBasis(ctx, entity.NewTypedRef("GoodsIssue", src.ID), target)
	}))
	reg.RegisterBasis(registry.Basis("Счёт-фактура / УПД", func(ctx context.Context, src *work_order.WorkOrder, target *tax_invoice.TaxInvoice) error {
		return desk.fillPrimaryBasis(ctx, entity.NewTypedRef("WorkOrder", src.ID), target)
	}))
	reg.RegisterBasis(registry.Basis("Корректировочный СФ / УКД", func(ctx context.Context, src *sales_correction.SalesCorrection, target *tax_correction.TaxCorrection) error {
		return desk.fillCorrectionBasis(ctx, entity.NewTypedRef("SalesCorrection", src.ID), target)
	}))
	reg.RegisterBasis(registry.Basis("Корректировочный СФ / УКД", func(ctx context.Context, src *sales_return.SalesReturn, target *tax_correction.TaxCorrection) error {
		return desk.fillCorrectionBasis(ctx, entity.NewTypedRef("SalesReturn", src.ID), target)
	}))

	// Auto-issue closing document on work order closing when enabled in organization settings.
	// Re-closing an already-closed or reopened work order never creates a second set.
	if onWorkOrderClosed != nil {
		*onWorkOrderClosed = func(ctx context.Context, wo *work_order.WorkOrder) error {
			if wo.Status != state.Closed || wo.OrganizationID == nil || (len(wo.Works) == 0 && len(wo.Goods) == 0) {
				return nil
			}
			settings, err := closing_repo.OrgSettings(ctx, *wo.OrganizationID)
			if err != nil || !settings.AutoIssueOnWorkOrderClose {
				return err
			}
			basis := entity.NewTypedRef("WorkOrder", wo.ID)
			existing, err := closing_repo.FindActivePrimaryByBasis(ctx, basis, true)
			if err != nil || existing != nil {
				return err
			}
			svc := primaryService.Load()
			if svc == nil {
				return nil
			}
			if !permitted(ctx, "document:tax_invoice:create") || !permitted(ctx, "document:tax_invoice:post") {
				return nil
			}
			invDate := wo.Date
			if wo.ClosedAt != nil && !wo.ClosedAt.IsZero() {
				invDate = *wo.ClosedAt
			}
			sellerVATPayer, err := orgVATPayer(ctx, *wo.OrganizationID)
			if err != nil {
				return err
			}
			inv := &tax_invoice.TaxInvoice{
				Document:    entity.NewDocument(),
				Basis:       basis,
				DocFunction: closing.DefaultPrimaryFunction(settings.DefaultClosingFunction, sellerVATPayer, wo.VATMode),
				EDOStatus:   closing.EDODraft,
			}
			inv.Date = invDate
			audit.EnrichCreatedByDirect(ctx, &inv.CreatedBy, &inv.UpdatedBy)
			return svc.CreateAndPost(ctx, inv)
		}
	}

	queueKey := func(_ context.Context, p closingParams) string {
		if p.DocumentID != nil && !id.IsNil(*p.DocumentID) {
			return string(p.DocKind) + ":" + p.DocumentID.String()
		}
		if p.BasisID != nil && !id.IsNil(*p.BasisID) {
			return p.BasisType + ":" + p.BasisID.String()
		}
		return ClosingDocuments
	}

	reg.RegisterProcessing(registry.Processing[closingParams]{
		Key: ClosingDocuments, Label: "Закрывающие документы и ЭДО", Subsystem: "Продажи",
		Description: "Выпуск СФ/УПД и КСФ/УКД, исправления редакций, печать комплекта, выгрузка XML ФНС 5.03/5.02 и обмен через ЭДО.",
		Commands: []processing.Command[closingParams]{
			{Key: "state", Label: "Проверить готовность и статус", Preview: desk.state},
			{Key: "issue", Label: "Оформить закрывающий документ", Restricted: true, Run: desk.issue},
			{Key: "revise", Label: "Оформить исправление редакции", Restricted: true, Run: desk.revise},
			{Key: "print_revision", Label: "Печать редакции / комплекта", Preview: desk.printRevision},
			{Key: "download_xml", Label: "Выгрузить XML ФНС", Preview: desk.downloadXML},
			{Key: "edo_sign", Label: "Подготовить подпись ЭДО", Restricted: true, Run: desk.edoSign},
			{Key: "edo_send", Label: "Отправить в ЭДО", Restricted: true, Mode: operation.External, Background: desk.edoSend, QueueKey: queueKey},
			{Key: "edo_sync", Label: "Сверить и обновить статус ЭДО", Restricted: true, Mode: operation.External, Background: desk.edoSync, QueueKey: queueKey},
			{Key: "edo_event", Label: "Применить событие оператора ЭДО", Restricted: true, Run: desk.edoEvent},
		},
	})

	// Roles: Accountant owns full closing lifecycle & EDO; Manager can issue & inspect; Storekeeper can read/print UPD.
	registry.DeclareRole(reg, registry.Role{
		Code: registry.RoleAccountant,
		Grants: slices.Concat(
			allow(_full, tax_invoice.Definition, tax_correction.Definition),
			[]string{
				"processing:" + ClosingDocuments + ":run",
				"processing:" + ClosingDocuments + ":issue",
				"processing:" + ClosingDocuments + ":revise",
				"processing:" + ClosingDocuments + ":edo_sign",
				"processing:" + ClosingDocuments + ":edo_send",
				"processing:" + ClosingDocuments + ":edo_sync",
				"processing:" + ClosingDocuments + ":edo_event",
			},
		),
	})
	registry.DeclareRole(reg, registry.Role{
		Code: registry.RoleManager,
		Grants: slices.Concat(
			allow([]string{"read", "create", "update", "post"}, tax_invoice.Definition, tax_correction.Definition),
			[]string{
				"processing:" + ClosingDocuments + ":run",
				"processing:" + ClosingDocuments + ":issue",
			},
		),
	})
	registry.DeclareRole(reg, registry.Role{
		Code:   RoleStorekeeper,
		Grants: allow(_read, tax_invoice.Definition),
	})
}

func guardIssuedRevision(ctx context.Context, kind closing.DocKind, docID id.ID) error {
	if allowed, ok := ctx.Value(closingRevisionWrite{}).(id.ID); ok && allowed == docID {
		return nil
	}
	has, err := closing_repo.HasRevisions(ctx, kind, docID)
	if err != nil {
		return err
	}
	if has {
		return apperror.NewBusinessRule(
			closing.CodeRevisionConflict,
			"По закрывающему документу уже зафиксирована редакция. Для правки реквизитов оформите исправление, для изменения цены, количества или НДС — корректировочный документ (КСФ/УКД)",
		)
	}
	return nil
}

func (d *closingDesk) beforeCreatePrimary(ctx context.Context, doc *tax_invoice.TaxInvoice) error {
	if err := closing_repo.LockSource(ctx, doc.Basis); err != nil {
		return err
	}
	existing, err := closing_repo.FindActivePrimaryByBasis(ctx, doc.Basis, true)
	if err != nil {
		return err
	}
	if existing != nil && existing.ID != doc.ID {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этому основанию уже оформлен закрывающий документ № "+existing.Number).
			WithDetail("existingId", existing.ID.String()).
			WithDetail("existingNumber", existing.Number)
	}
	return d.preparePrimary(ctx, doc, true)
}

func (d *closingDesk) beforeUpdatePrimary(ctx context.Context, doc *tax_invoice.TaxInvoice) error {
	if err := guardIssuedRevision(ctx, closing.KindTaxInvoice, doc.ID); err != nil {
		return err
	}
	if err := closing_repo.LockSource(ctx, doc.Basis); err != nil {
		return err
	}
	existing, err := closing_repo.FindActivePrimaryByBasis(ctx, doc.Basis, true)
	if err != nil {
		return err
	}
	if existing != nil && existing.ID != doc.ID {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этому основанию уже оформлен закрывающий документ № "+existing.Number).
			WithDetail("existingId", existing.ID.String())
	}
	return d.preparePrimary(ctx, doc, false)
}

func (d *closingDesk) preparePrimary(ctx context.Context, doc *tax_invoice.TaxInvoice, isNew bool) error {
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return err
	}
	if isNew && strings.TrimSpace(doc.PaymentDocRef) == "" {
		if refs, err := closing_repo.FindPaymentDocRefs(ctx, doc.Basis, loc); err == nil && refs != "" {
			doc.PaymentDocRef = refs
		}
	}
	src, err := d.loadPrimarySource(ctx, doc.Basis, doc.ShipperID, doc.ConsigneeID, doc.PaymentDocRef, doc.AdvanceInvoiceRef, doc.StateContractID)
	if err != nil {
		return err
	}
	if !doc.DocFunction.IsPrimary() {
		orgSettings, err := closing_repo.OrgSettings(ctx, src.Seller.ID)
		if err != nil {
			return err
		}
		doc.DocFunction = closing.DefaultPrimaryFunction(orgSettings.DefaultClosingFunction, src.SellerVATPayer, src.VATMode)
	}
	fp, err := closing.SourceFingerprint(src)
	if err != nil {
		return err
	}
	snap, err := closing.BuildPrimary(doc.ID, doc.Number, doc.Date, doc.DocFunction, doc.RevisionNo, doc.CorrectionDate, doc.CorrectionReason, src, loc)
	if err != nil {
		return err
	}
	doc.ApplySnapshot(snap, fp)
	return nil
}

func (d *closingDesk) onPostPrimary(ctx context.Context, doc *tax_invoice.TaxInvoice) error {
	if err := closing_repo.LockSource(ctx, doc.Basis); err != nil {
		return err
	}
	existing, err := closing_repo.FindActivePrimaryByBasis(ctx, doc.Basis, true)
	if err != nil {
		return err
	}
	if existing != nil && existing.ID != doc.ID {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этому основанию уже оформлен закрывающий документ № "+existing.Number)
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return err
	}
	src, err := d.loadPrimarySource(ctx, doc.Basis, doc.ShipperID, doc.ConsigneeID, doc.PaymentDocRef, doc.AdvanceInvoiceRef, doc.StateContractID)
	if err != nil {
		return err
	}
	fp, err := closing.SourceFingerprint(src)
	if err != nil {
		return err
	}
	if doc.SourceHash != "" && doc.SourceHash != fp {
		return apperror.NewBusinessRule(closing.CodeRevisionConflict, "Исходный документ изменился после сохранения черновика. Пересохраните закрывающий документ перед проведением")
	}
	snap, err := closing.BuildPrimary(doc.ID, doc.Number, doc.Date, doc.DocFunction, doc.RevisionNo, doc.CorrectionDate, doc.CorrectionReason, src, loc)
	if err != nil {
		return err
	}
	// Preserve manual line country/customs annotations from saved lines.
	for i := range snap.Lines {
		if i < len(doc.Lines) {
			snap.Lines[i].CountryCode = strings.TrimSpace(doc.Lines[i].CountryCode)
			snap.Lines[i].CustomsDeclNo = strings.TrimSpace(doc.Lines[i].CustomsDeclNo)

		}
	}
	if issues := closing.ValidatePrimaryRequisites(snap); len(issues) > 0 {
		return requisitesError(issues)
	}
	snapBytes, snapSHA, err := closing.CanonicalJSON(snap)
	if err != nil {
		return err
	}
	art, err := closing.BuildUPDXML(snap, time.Now(), loc)
	if err != nil {
		return err
	}
	if err := closing.ValidateUPDXML(art.Bytes); err != nil {
		return err
	}
	revDate := doc.Date
	if doc.RevisionNo > 0 && doc.CorrectionDate != nil {
		revDate = *doc.CorrectionDate
	}
	rec := closing_repo.RevisionRecord{
		ID:             id.New(),
		DocKind:        closing.KindTaxInvoice,
		DocumentID:     doc.ID,
		RevisionNo:     doc.RevisionNo,
		RevisionDate:   revDate,
		DocFunction:    doc.DocFunction,
		Reason:         doc.CorrectionReason,
		SnapshotJSON:   snapBytes,
		SnapshotSHA256: snapSHA,
		XMLFormat:      art.Format,
		XMLFileID:      art.FileID,
		XMLBytes:       art.Bytes,
		XMLSHA256:      art.SHA256,
		IssuedBy:       currentActorID(ctx),
	}
	if err := closing_repo.InsertRevision(ctx, rec); err != nil {
		return err
	}
	doc.EDOStatus = closing.EDOReady
	return closing_repo.SyncDocumentEDOStatus(ctx, closing.KindTaxInvoice, doc.ID, closing.EDOReady)
}

func (d *closingDesk) beforeCreateCorrection(ctx context.Context, doc *tax_correction.TaxCorrection) error {
	if err := closing_repo.LockSource(ctx, doc.Basis); err != nil {
		return err
	}
	existing, err := closing_repo.FindActiveCorrectionByBasis(ctx, doc.Basis, true)
	if err != nil {
		return err
	}
	if existing != nil && existing.ID != doc.ID {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этой корректировке или возврату уже оформлен КСФ/УКД № "+existing.Number).
			WithDetail("existingId", existing.ID.String()).
			WithDetail("existingNumber", existing.Number)
	}
	return d.prepareCorrection(ctx, doc)
}

func (d *closingDesk) beforeUpdateCorrection(ctx context.Context, doc *tax_correction.TaxCorrection) error {
	if err := guardIssuedRevision(ctx, closing.KindTaxCorrection, doc.ID); err != nil {
		return err
	}
	if err := closing_repo.LockSource(ctx, doc.Basis); err != nil {
		return err
	}
	existing, err := closing_repo.FindActiveCorrectionByBasis(ctx, doc.Basis, true)
	if err != nil {
		return err
	}
	if existing != nil && existing.ID != doc.ID {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этой корректировке или возврату уже оформлен КСФ/УКД № "+existing.Number).
			WithDetail("existingId", existing.ID.String())
	}
	return d.prepareCorrection(ctx, doc)
}

func (d *closingDesk) prepareCorrection(ctx context.Context, doc *tax_correction.TaxCorrection) error {
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return err
	}
	src, origFunc, prevID, err := d.loadCorrectionSource(ctx, doc.Basis, doc.ID)
	if err != nil {
		return err
	}
	if !doc.DocFunction.IsCorrective() {
		doc.DocFunction = closing.DefaultCorrectionFunction(origFunc, src.SellerVATPayer, src.VATMode)
	}
	fp, err := closing.CorrectionSourceFingerprint(src)
	if err != nil {
		return err
	}
	snap, err := closing.BuildCorrection(doc.ID, doc.Number, doc.Date, doc.DocFunction, doc.RevisionNo, doc.CorrectionDate, doc.CorrectionReason, src, loc)
	if err != nil {
		return err
	}
	doc.ApplySnapshot(snap, prevID, fp)
	return nil
}

func (d *closingDesk) onPostCorrection(ctx context.Context, doc *tax_correction.TaxCorrection) error {
	if err := closing_repo.LockSource(ctx, doc.Basis); err != nil {
		return err
	}
	existing, err := closing_repo.FindActiveCorrectionByBasis(ctx, doc.Basis, true)
	if err != nil {
		return err
	}
	if existing != nil && existing.ID != doc.ID {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этой корректировке или возврату уже оформлен КСФ/УКД № "+existing.Number)
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return err
	}
	src, _, _, err := d.loadCorrectionSource(ctx, doc.Basis, doc.ID)
	if err != nil {
		return err
	}
	fp, err := closing.CorrectionSourceFingerprint(src)
	if err != nil {
		return err
	}
	if doc.SourceHash != "" && doc.SourceHash != fp {
		return apperror.NewBusinessRule(closing.CodeRevisionConflict, "Основание изменилось после сохранения черновика. Пересохраните КСФ/УКД перед проведением")
	}
	snap, err := closing.BuildCorrection(doc.ID, doc.Number, doc.Date, doc.DocFunction, doc.RevisionNo, doc.CorrectionDate, doc.CorrectionReason, src, loc)
	if err != nil {
		return err
	}
	if issues := closing.ValidateCorrectionRequisites(snap); len(issues) > 0 {
		return requisitesError(issues)
	}
	snapBytes, snapSHA, err := closing.CanonicalJSON(snap)
	if err != nil {
		return err
	}
	art, err := closing.BuildUKDXML(snap, time.Now(), loc)
	if err != nil {
		return err
	}
	if err := closing.ValidateUKDXML(art.Bytes); err != nil {
		return err
	}
	revDate := doc.Date
	if doc.RevisionNo > 0 && doc.CorrectionDate != nil {
		revDate = *doc.CorrectionDate
	}
	rec := closing_repo.RevisionRecord{
		ID:             id.New(),
		DocKind:        closing.KindTaxCorrection,
		DocumentID:     doc.ID,
		RevisionNo:     doc.RevisionNo,
		RevisionDate:   revDate,
		DocFunction:    doc.DocFunction,
		Reason:         doc.CorrectionReason,
		SnapshotJSON:   snapBytes,
		SnapshotSHA256: snapSHA,
		XMLFormat:      art.Format,
		XMLFileID:      art.FileID,
		XMLBytes:       art.Bytes,
		XMLSHA256:      art.SHA256,
		IssuedBy:       currentActorID(ctx),
	}
	if err := closing_repo.InsertRevision(ctx, rec); err != nil {
		return err
	}
	doc.EDOStatus = closing.EDOReady
	return closing_repo.SyncDocumentEDOStatus(ctx, closing.KindTaxCorrection, doc.ID, closing.EDOReady)
}

func (d *closingDesk) fillPrimaryBasis(ctx context.Context, basis entity.TypedRef, target *tax_invoice.TaxInvoice) error {
	existing, err := closing_repo.FindActivePrimaryByBasis(ctx, basis, false)
	if err != nil {
		return err
	}
	if existing != nil {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этому документу уже оформлен закрывающий документ № "+existing.Number).
			WithDetail("existingId", existing.ID.String())
	}
	target.Basis = basis
	target.EDOStatus = closing.EDODraft
	return d.preparePrimary(ctx, target, true)
}

func (d *closingDesk) fillCorrectionBasis(ctx context.Context, basis entity.TypedRef, target *tax_correction.TaxCorrection) error {
	existing, err := closing_repo.FindActiveCorrectionByBasis(ctx, basis, false)
	if err != nil {
		return err
	}
	if existing != nil {
		return apperror.NewBusinessRule(closing.CodeAlreadyExists, "По этому документу уже оформлен КСФ/УКД № "+existing.Number).
			WithDetail("existingId", existing.ID.String())
	}
	target.Basis = basis
	target.EDOStatus = closing.EDODraft
	return d.prepareCorrection(ctx, target)
}

func (d *closingDesk) printTaxInvoice(variant string) registry.PrintDataBuilder[*tax_invoice.TaxInvoice] {
	return func(ctx context.Context, doc *tax_invoice.TaxInvoice, policy *security.FieldPolicy) (*printing.PrintData, error) {
		if rev, err := closing_repo.GetRevision(ctx, closing.KindTaxInvoice, doc.ID, -1); err != nil {
			return nil, err
		} else if rev != nil {
			var snap closing.PrimarySnapshot
			if err := json.Unmarshal(rev.SnapshotJSON, &snap); err != nil {
				return nil, err
			}
			return printforms.PrimaryClosingPrintData(snap, variant, policy), nil
		}
		// Draft preview: build snapshot directly from the stored document and references.
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			return nil, err
		}
		src, err := d.loadPrimarySource(ctx, doc.Basis, doc.ShipperID, doc.ConsigneeID, doc.PaymentDocRef, doc.AdvanceInvoiceRef, doc.StateContractID)
		if err != nil {
			return nil, err
		}
		snap, err := closing.BuildPrimary(doc.ID, doc.Number, doc.Date, doc.DocFunction, doc.RevisionNo, doc.CorrectionDate, doc.CorrectionReason, src, loc)
		if err != nil {
			return nil, err
		}
		return printforms.PrimaryClosingPrintData(snap, variant, policy), nil
	}
}

func (d *closingDesk) printTaxCorrection(variant string) registry.PrintDataBuilder[*tax_correction.TaxCorrection] {
	return func(ctx context.Context, doc *tax_correction.TaxCorrection, policy *security.FieldPolicy) (*printing.PrintData, error) {
		if rev, err := closing_repo.GetRevision(ctx, closing.KindTaxCorrection, doc.ID, -1); err != nil {
			return nil, err
		} else if rev != nil {
			var snap closing.CorrectionSnapshot
			if err := json.Unmarshal(rev.SnapshotJSON, &snap); err != nil {
				return nil, err
			}
			return printforms.CorrectionClosingPrintData(snap, variant, policy), nil
		}
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			return nil, err
		}
		src, _, _, err := d.loadCorrectionSource(ctx, doc.Basis, doc.ID)
		if err != nil {
			return nil, err
		}
		snap, err := closing.BuildCorrection(doc.ID, doc.Number, doc.Date, doc.DocFunction, doc.RevisionNo, doc.CorrectionDate, doc.CorrectionReason, src, loc)
		if err != nil {
			return nil, err
		}
		return printforms.CorrectionClosingPrintData(snap, variant, policy), nil
	}
}

func requisitesError(issues []closing.RequisiteIssue) error {
	msgs := make([]string, 0, len(issues))
	for _, is := range issues {
		msgs = append(msgs, is.Message)
	}
	return apperror.NewBusinessRule(
		closing.CodeRequisitesMissing,
		"Не заполнены обязательные реквизиты для выпуска закрывающего документа: "+strings.Join(msgs, "; "),
	).WithDetail("issues", issues)
}

func currentActorID(ctx context.Context) id.ID {
	if u := appctx.GetUser(ctx); u != nil {
		if uid, err := id.Parse(u.UserID); err == nil {
			return uid
		}
	}
	return id.Nil()
}
