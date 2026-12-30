package content

import (
	"context"
	"encoding/base64"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/marking_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

const MarkingTrace = "marking_trace"

type markingParams struct {
	ReceiptID *id.ID `json:"receiptId,omitempty" meta:"label:Поступление,ref:goods_receipt"`
	XML       string `json:"xml,omitempty" meta:"label:Файл УПД (Base64)" binding:"max=1000000"`
	Code      string `json:"code" meta:"label:Код Data Matrix"`
}
type markingStep struct {
	At        time.Time `json:"at"`
	Document  string    `json:"document"`
	URL       string    `json:"url"`
	Warehouse string    `json:"warehouse"`
	Bin       string    `json:"bin"`
	Quantity  string    `json:"quantity"`
	Available string    `json:"available"`
	Workshop  string    `json:"workshop"`
	Opened    bool      `json:"opened"`
}

func registerMarking(reg *registry.Registry) {
	reg.RegisterProcessing(registry.Processing[markingParams]{
		Key: MarkingTrace, Label: "История кода маркировки", Subsystem: "Закупки и склад", Description: "Поступление, перемещения, вскрытие и расход по коду Data Matrix.",
		Commands: []processing.Command[markingParams]{{Key: "trace", Label: "Проверить остаток", Preview: traceMarking}, {Key: "match_delivery", Label: "Сверить входящий УПД", Restricted: true, Run: matchDelivery, Recheck: recheckDelivery}},
	})
}
func traceMarking(ctx context.Context, p markingParams) (processing.Result, error) {
	if len(p.Code) < 16 || len(p.Code) > 85 {
		return processing.Result{}, marking.Invalid("Отсканируйте Data Matrix")
	}
	group := marking.Tire
	if len(p.Code) == 38 {
		group = marking.Oil
	}
	ident, err := marking.Parse(p.Code, group, p.Code[2:16])
	if err != nil {
		return processing.Result{}, err
	}
	access := seriesTraceAccess{}
	denied := apperror.NewForbidden("История кода недоступна")
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, denied
	}
	if _, err := access.StockScope(ctx); err != nil {
		return processing.Result{}, err
	}
	rows, err := marking_repo.History(ctx, ident)
	if err != nil {
		return processing.Result{}, err
	}
	if len(rows) == 0 {
		return processing.Result{}, marking.Invalid("Код не найден")
	}
	refs := make([]entity.TypedRef, 0, len(rows))
	for _, r := range rows {
		if !canTrace(ctx, access, r) {
			return processing.Result{}, denied
		}
		refs = append(refs, entity.NewTypedRef(r.Kind, r.ID))
	}
	names, err := access.Present(ctx, refs)
	if err != nil {
		return processing.Result{}, err
	}
	first := rows[0].State
	if err := reads.RequireFields(ctx, "item", "name", "marking_group", "unit", "gtin"); err != nil {
		return processing.Result{}, err
	}
	item, err := reads.ReadOne(ctx, "item", first.Item)
	if err != nil {
		return processing.Result{}, denied
	}
	series := ""
	if !id.IsNil(first.Series) {
		names, err := access.Names(ctx, "item_series", []id.ID{first.Series})
		if err != nil || names[first.Series] == "" {
			return processing.Result{}, denied
		}
		series = names[first.Series]
	}
	candidates := make([]candidate, 0)
	if stringField(item.Fields, "markingGroup") == marking.Oil {
		list, err := marking_repo.OpenPackages(ctx, rows[len(rows)-1].State)
		if err != nil {
			return processing.Result{}, err
		}
		for _, r := range list {
			if canTrace(ctx, access, r) && len(r.Operation.CIS) == 31 {
				candidates = append(candidates, candidate{r.Operation.CIS[27:], r.State.Available.String()})
			}
		}
	}
	steps := make([]markingStep, 0, len(rows))
	for i, r := range rows {
		ref := names[refs[i]]
		if ref.URL() == "" || ref.Presentation == "" {
			return processing.Result{}, denied
		}
		s := r.State
		warehouses, err := access.Names(ctx, "warehouse", []id.ID{s.Warehouse})
		if err != nil || warehouses[s.Warehouse] == "" {
			return processing.Result{}, denied
		}
		bin := ""
		if !id.IsNil(s.Bin) {
			bins, err := access.Names(ctx, "storage_bin", []id.ID{s.Bin})
			if err != nil || bins[s.Bin] == "" {
				return processing.Result{}, denied
			}
			bin = bins[s.Bin]
		}
		amount := r.Operation.Quantity.String()
		if r.Operation.Action == marking.Open {
			amount = "—"
		}
		steps = append(steps, markingStep{r.Date, ref.Presentation, ref.URL(), warehouses[s.Warehouse], bin, amount, s.Available.String(), s.InWorkshop.String(), s.Opened})
	}
	return processing.Output("История кода", struct {
		Item     string        `json:"item"`
		Unit     string        `json:"unit"`
		Series   string        `json:"series"`
		Packages []candidate   `json:"packages"`
		Steps    []markingStep `json:"steps"`
	}{stringField(item.Fields, "name"), stringField(item.Fields, "unit"), series, candidates, steps})
}

func recheckDelivery(ctx context.Context, p markingParams, _ processing.Result) error {
	if p.ReceiptID == nil || !permitted(ctx, "document:goods_receipt:post") {
		return apperror.NewForbidden("Нет доступа к поступлению")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Нет доступа к реквизитам поступления")
	}
	if err := reads.RequireFields(ctx, "goods_receipt", "organization_id", "warehouse_id", "supplier_id", "goods.quantity", "goods.item_id", "goods.marking_codes"); err != nil {
		return err
	}
	receipt, err := reads.ReadOne(ctx, "goods_receipt", *p.ReceiptID)
	if err != nil {
		return err
	}
	for _, ref := range []struct{ field, entity, column string }{
		{"warehouseId", "warehouse", "name"},
		{"supplierId", "counterparty", "inn"},
		{"organizationId", "organization", "inn"},
	} {
		key, ok := uuidField(receipt.Fields, ref.field)
		if !ok || requireSourceAccess(ctx, ref.entity, key, ref.column) != nil {
			return apperror.NewForbidden("Нет доступа к складу или реквизитам сторон поступления")
		}
	}
	return nil
}

func matchDelivery(ctx context.Context, p markingParams) (processing.Result, error) {
	if p.ReceiptID == nil || len(p.XML) == 0 || len(p.XML) > 1000000 || !permitted(ctx, "document:goods_receipt:post") {
		return processing.Result{}, apperror.NewForbidden("Проверьте права на проведение, поступление и размер файла")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(p.XML)
	if err != nil {
		return processing.Result{}, marking.Invalid("Выберите XML УПД")
	}
	if err := recheckDelivery(ctx, p, processing.Result{}); err != nil {
		return processing.Result{}, err
	}
	d, err := marking_repo.Receipt(ctx, *p.ReceiptID)
	if err != nil {
		return processing.Result{}, err
	}
	if err := accessRecord(ctx, "warehouse", d.Warehouse, "name"); err != nil {
		return processing.Result{}, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к реквизитам сторон")
	}
	seller, err := reads.ReadOne(ctx, "counterparty", d.Supplier)
	if err != nil {
		return processing.Result{}, err
	}
	buyer, err := reads.ReadOne(ctx, "organization", d.Organization)
	if err != nil {
		return processing.Result{}, err
	}
	m, err := closing.MatchDelivery(raw, stringField(seller.Fields, "inn"), stringField(buyer.Fields, "inn"), d.Lines)
	if err != nil {
		return processing.Result{}, err
	}
	if err := marking_repo.Attach(ctx, *p.ReceiptID, currentActorID(ctx), m, raw); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Коды УПД совпали с поступлением. Подпись не проверялась", m)
}

type candidate struct {
	Suffix    string `json:"suffix"`
	Available string `json:"available"`
}

func canTrace(ctx context.Context, access seriesTraceAccess, r marking_repo.Entry) bool {
	s := r.State
	if !access.CanAccessOrganization(ctx, s.Organization) || accessRecord(ctx, "warehouse", s.Warehouse, "name") != nil {
		return false
	}
	if from := r.Operation.From.Warehouse; !id.IsNil(from) && from != s.Warehouse && accessRecord(ctx, "warehouse", from, "name") != nil {
		return false
	}
	if !id.IsNil(s.Bin) && (!access.BinsReadable(ctx) || accessRecord(ctx, "storage_bin", s.Bin, "name") != nil) || s.InWorkshop > 0 && !access.WorkshopReadable(ctx) {
		return false
	}
	fields := []string{"marking_codes"}
	if r.Operation.Action != marking.Open {
		part := "goods."
		if r.Operation.Material {
			part = "materials."
		}
		fields = []string{part + "quantity", part + "item_id", part + "marking_codes"}
	}
	return requireSourceAccess(ctx, r.Key, r.ID, fields...) == nil
}
