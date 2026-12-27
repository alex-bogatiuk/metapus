package printforms

import (
	"context"
	"strconv"
	"strings"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var OfferForm = form("repair_offer", "Предложение на ремонт")

func Offer(ctx context.Context, r *request.RepairRequest, _ *security.FieldPolicy) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, "repair_request", "currency_id", "estimate_version", "total_amount", "agreed_amount", "reasons.reason_code", "reasons.reason_id", "reasons.complaint", "reasons.source", "lines.reason_code", "lines.item_id", "lines.quantity", "lines.item_kind", "lines.price", "lines.amount", "lines.vat_amount", "lines.total", "lines.decision") != nil {
		return nil, apperror.NewForbidden("Для печати предложения нужен доступ к составу и стоимости сметы")
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{r.CurrencyID})
	if err != nil {
		return nil, err
	}
	currency, ok := units[r.CurrencyID]
	if !ok {
		return nil, apperror.NewValidation("Проверьте валюту заявки")
	}
	money := func(v types.MinorUnits) string { return render.FormatMoney(v, currency.DecimalPlaces) }
	ids := map[string][]id.ID{}
	if r.OrganizationID != nil {
		ids["organization"] = []id.ID{*r.OrganizationID}
	}
	if r.AdvisorID != nil {
		ids["employee"] = []id.ID{*r.AdvisorID}
	}
	for _, v := range r.Reasons {
		if v.ReasonID != nil {
			ids["repair_reason"] = append(ids["repair_reason"], *v.ReasonID)
		}
	}
	groups := map[int][]request.Line{}
	for _, l := range r.Lines {
		ids["item"] = append(ids["item"], l.ItemID)
		groups[l.ReasonCode] = append(groups[l.ReasonCode], l)
	}
	d := details{names: map[id.ID]string{}}
	for key, keys := range ids {
		rows, err := reads.ReadIDs(ctx, key, keys)
		if apperror.IsForbidden(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			d.names[row.ID], _ = row.Fields["name"].(string)
		}
	}
	if r.OrganizationID != nil {
		d.add("Сервис", d.name(*r.OrganizationID))
	}
	if r.AdvisorID != nil {
		d.add("Мастер-приёмщик", d.name(*r.AdvisorID))
	}
	d.add("Клиент", r.ClientName)
	d.add("Телефон", r.Phone)
	d.add("Автомобиль", r.Model)
	d.add("VIN (по данным клиента)", r.VIN)
	if r.PlannedAt != nil {
		d.add("Заезд", r.PlannedAt.In(loc).Format("02.01.2006 15:04"))
	}
	if r.DueAt != nil {
		d.add("Готовность", r.DueAt.In(loc).Format("02.01.2006 15:04"))
	}
	subtitle := "Заявка № " + r.Number
	if !r.Date.IsZero() {
		subtitle += " от " + r.Date.In(loc).Format("02.01.2006")
	}
	if r.EstimateVersion > 0 {
		subtitle += ". Смета, версия " + strconv.Itoa(r.EstimateVersion)
	}
	table := &printing.PrintTable{Title: OfferForm.Label, Subtitle: subtitle, HeaderRows: d.fields, SignatureBlock: printing.HorizontalSignatures("Мастер-приёмщик", "Клиент"),
		Columns: []printing.PrintColumn{{Label: "Работы и детали"}, {Label: "Кол-во", Number: true}, {Label: "Цена", Number: true}, {Label: "НДС", Number: true}, {Label: "Всего", Number: true}, {Label: "Решение"}},
		Totals:  []printing.PrintTotalLine{{Label: "Сумма предложения без отказов", Value: money(r.TotalAmount) + " " + currency.Code, Grand: true}, {Label: "Согласовано", Value: money(r.AgreedAmount) + " " + currency.Code}}}
	for _, v := range r.Reasons {
		title := v.Complaint
		if v.ReasonID != nil {
			title = strings.TrimSuffix(d.name(*v.ReasonID)+" · "+title, " · ")
		}
		if v.Source != request.FromClient {
			title += " (источник: " + strings.ToLower(request.SourceNames.Label(v.Source)) + ")"
		}
		table.Rows = append(table.Rows, printing.PrintTableRow{Values: []string{strconv.Itoa(v.ReasonCode) + ". " + title, "", "", "", "", ""}})
		for _, l := range groups[v.ReasonCode] {
			kind := "Работа"
			if l.ItemKind == item.Goods {
				kind = "Деталь"
			}
			table.Rows = append(table.Rows, printing.PrintTableRow{Values: []string{kind + " · " + d.name(l.ItemID), quantity(l.Quantity), money(l.Price), money(l.VATAmount), money(l.Total), request.Decisions.Label(l.Decision)}})
		}
	}
	return &printing.PrintData{FormLabel: OfferForm.Label, Table: table}, nil
}
