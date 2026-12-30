package printforms

import (
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Print form definitions for closing tax documents (A4 landscape for 11-column FNS tables).
var (
	TaxInvoiceUPDForm = printing.PrintFormDef{
		Name: "upd", Label: "УПД (универсальный передаточный документ)", Template: printing.TableTemplate,
		PaperSize: "A4", Landscape: true, Category: printing.CategoryStandard, SortOrder: 1,
	}
	TaxInvoiceSFForm = printing.PrintFormDef{
		Name: "sf", Label: "Счёт-фактура (ПП РФ № 1137 ред. № 26)", Template: printing.TableTemplate,
		PaperSize: "A4", Landscape: true, Category: printing.CategoryStandard, SortOrder: 2,
	}
	TaxCorrectionUKDForm = printing.PrintFormDef{
		Name: "ukd", Label: "УКД (универсальный корректировочный документ)", Template: printing.TableTemplate,
		PaperSize: "A4", Landscape: true, Category: printing.CategoryStandard, SortOrder: 1,
	}
	TaxCorrectionKSFForm = printing.PrintFormDef{
		Name: "ksf", Label: "Корректировочный счёт-фактура (ПП РФ № 1137)", Template: printing.TableTemplate,
		PaperSize: "A4", Landscape: true, Category: printing.CategoryStandard, SortOrder: 2,
	}
)

// PrimaryClosingPrintData builds a PrintData for Счёт-фактура or УПД (status 1/2)
// strictly from an immutable PrimarySnapshot, applying the current reader's FLS
// policy so restricted fields are never disclosed through stored revisions.
func PrimaryClosingPrintData(snap closing.PrimarySnapshot, variant string, policy *security.FieldPolicy) *printing.PrintData {
	isUPD := variant == "upd" || (variant == "" && snap.DocFunction.HasTransferFunction())
	visible := func(col string) bool { return policy == nil || policy.IsFieldAllowed(col) }
	lineVis := func(col string) bool { return policy == nil || policy.IsTablePartFieldAllowed("lines", col) }
	dp := snap.Currency.DecimalPlaces
	money := func(allowed bool, v types.MinorUnits) string {
		if !allowed {
			return hidden
		}
		return render.FormatMoney(v, dp)
	}
	txt := func(allowed bool, v string) string {
		if !allowed {
			return hidden
		}
		if strings.TrimSpace(v) == "" {
			return notSet
		}
		return v
	}

	title := "Счёт-фактура"
	badge := ""
	if isUPD {
		title = "Универсальный передаточный документ"
		status := snap.DocFunction.UPDStatus()
		if status == "" {
			status = "1"
		}
		if status == "1" {
			badge = "Статус: 1 (счёт-фактура и передаточный документ)"
		} else {
			badge = "Статус: 2 (передаточный документ)"
		}
	}

	subtitle := "№ " + txt(visible("number"), snap.Number) + " от " + txt(visible("date"), snap.Date)
	if snap.RevisionNo > 0 {
		subtitle += " · Исправление № " + strconv.Itoa(snap.RevisionNo) + " от " + txt(visible("correction_date"), snap.CorrectionDate)
	} else {
		subtitle += " · Исправление № — от —"
	}

	sellerINN := partyINNKPP(snap.Seller)
	buyerINN := partyINNKPP(snap.Buyer)
	shipperVal := "он же"
	if snap.Shipper != nil {
		shipperVal = partyTitleWithAddr(*snap.Shipper)
	}
	var consigneeVal string
	if snap.Consignee != nil {
		consigneeVal = partyTitleWithAddr(*snap.Consignee)
	} else if snap.Customer != nil {
		consigneeVal = partyTitleWithAddr(*snap.Customer)
	} else {
		consigneeVal = partyTitleWithAddr(snap.Buyer)
	}

	shipmentDoc := notSet
	if snap.Basis.Number != "" {
		shipmentDoc = snap.Basis.Label + " № " + snap.Basis.Number + " от " + snap.Basis.Date
	}
	currencyVal := txt(visible("currency_id"), snap.Currency.Name+", код "+snap.Currency.OKVCode)

	headerRows := [][]printing.PrintHeaderField{
		{
			{Label: "Продавец (2)", Value: txt(visible("organization_id"), snap.Seller.DisplayName())},
			{Label: "ИНН/КПП продавца (2б)", Value: txt(visible("organization_id"), sellerINN)},
		},
		{
			{Label: "Адрес продавца (2а)", Value: txt(visible("organization_id"), snap.Seller.Address)},
			{Label: "Грузоотправитель (3)", Value: txt(visible("shipper_id"), shipperVal)},
		},
		{
			{Label: "Покупатель (6)", Value: txt(visible("customer_id") && visible("payer_id"), snap.Buyer.DisplayName())},
			{Label: "ИНН/КПП покупателя (6б)", Value: txt(visible("customer_id") && visible("payer_id"), buyerINN)},
		},
		{
			{Label: "Адрес покупателя (6а)", Value: txt(visible("customer_id") && visible("payer_id"), snap.Buyer.Address)},
			{Label: "Грузополучатель (4)", Value: txt(visible("consignee_id"), consigneeVal)},
		},
		{
			{Label: "К платёжно-расчётному документу (5)", Value: txt(visible("payment_doc_ref"), snap.PaymentDocRef)},
			{Label: "Документ об отгрузке (5а)", Value: txt(visible("basis"), shipmentDoc)},
		},
		{
			{Label: "К авансовому СФ (5б)", Value: txt(visible("advance_invoice_ref"), snap.AdvanceInvoiceRef)},
			{Label: "Валюта: наименование, код (7)", Value: currencyVal},
		},
	}
	if snap.StateContractID != "" || snap.ContractRef != "" {
		headerRows = append(headerRows, []printing.PrintHeaderField{
			{Label: "Основание / договор", Value: txt(visible("contract_id"), snap.ContractRef)},
			{Label: "Идентификатор госконтракта (8)", Value: txt(visible("state_contract_id"), snap.StateContractID)},
		})
	}
	if snap.Customer != nil {
		headerRows = append(headerRows, []printing.PrintHeaderField{
			{Label: "Заказчик (фактический получатель)", Value: txt(visible("customer_id"), snap.Customer.DisplayName())},
			{Label: "Плательщик по договору", Value: txt(visible("payer_id"), snap.Buyer.DisplayName())},
		})
	}

	columns := []printing.PrintColumn{
		{Label: "№ п/п"},
		{Label: "Наименование товара (описание выполненных работ, оказанных услуг)"},
		{Label: "Код вида"},
		{Label: "ОКЕИ"},
		{Label: "Ед. изм."},
		{Label: "Кол-во", Number: true},
		{Label: "Цена без НДС", Number: true},
		{Label: "Стоимость без НДС", Number: true},
		{Label: "Акциз"},
		{Label: "Ставка НДС"},
		{Label: "Сумма НДС", Number: true},
		{Label: "Стоимость с НДС", Number: true},
	}
	colNumbers := []string{"1", "1а", "1б", "2", "2а", "3", "4", "5", "6", "7", "8", "9"}
	if isUPD {
		columns = append([]printing.PrintColumn{{Label: "Код товара/работ"}}, columns...)
		colNumbers = append([]string{"А"}, colNumbers...)
	}

	amountsAllowed := lineVis("amount_without_vat") && lineVis("total")
	rows := make([]printing.PrintTableRow, 0, len(snap.Lines)+1)
	for _, l := range snap.Lines {
		vatText := hidden
		if lineVis("vat_amount") && amountsAllowed {
			if l.VATExempt {
				vatText = "без НДС"
			} else {
				vatText = render.FormatMoney(l.VATAmount, dp)
			}
		}
		vals := []string{
			strconv.Itoa(l.LineNo),
			txt(lineVis("item_name"), l.ItemName),
			notSet,
			txt(lineVis("okei_code"), l.OKEICode),
			txt(lineVis("unit"), l.Unit),
			formatQtyAllowed(lineVis("quantity"), l.Quantity),
			money(lineVis("price_without_vat"), l.PriceWithoutVAT),
			money(lineVis("amount_without_vat"), l.AmountWithoutVAT),
			"без акциза",
			txt(lineVis("vat_rate_label"), l.VATRateLabel),
			vatText,
			money(amountsAllowed, l.Total),
		}
		if isUPD {
			vals = append([]string{txt(lineVis("item_id"), l.ItemCode)}, vals...)
		}
		rows = append(rows, printing.PrintTableRow{Values: vals})
	}

	// Summary row inside table ("Всего к оплате (9)") matching Decree 1137 layout.
	totalRowVals := []string{
		"", "Всего к оплате (9)", "", "", "", "", "",
		money(visible("amount_without_vat") && amountsAllowed, snap.AmountWithoutVAT),
		"X", "X",
		money(visible("vat_amount") && amountsAllowed && lineVis("vat_amount"), snap.VATAmount),
		money(visible("total_amount") && amountsAllowed, snap.TotalAmount),
	}
	if isUPD {
		totalRowVals = append([]string{""}, totalRowVals...)
	}
	rows = append(rows, printing.PrintTableRow{Values: totalRowVals, Emphasis: true})

	sumWithCur := func(allowed bool, v types.MinorUnits) string {
		if !allowed {
			return hidden
		}
		return render.FormatMoney(v, dp) + " " + snap.Currency.Code
	}
	totals := []printing.PrintTotalLine{
		{Label: "Всего без НДС", Value: sumWithCur(visible("amount_without_vat") && amountsAllowed, snap.AmountWithoutVAT)},
		{Label: "Сумма НДС", Value: sumWithCur(visible("vat_amount") && amountsAllowed && lineVis("vat_amount"), snap.VATAmount)},
		{Label: "Всего к оплате с НДС", Value: sumWithCur(visible("total_amount") && amountsAllowed, snap.TotalAmount), Grand: true},
	}

	sigPrimary := sellerTaxSignatures(snap.Seller, visible("organization_id"))
	var extraSigs []*printing.PrintSignatureBlock
	if isUPD {
		extraSigs = append(extraSigs, &printing.PrintSignatureBlock{
			Layout: printing.SignatureLayoutHorizontal,
			Entries: []printing.PrintSignatureEntry{
				{Role: "Товар (груз) передал / услуги, результаты работ, права сдал", Hint: "должность / подпись / Ф.И.О. · Дата отгрузки: " + snap.Date},
				{Role: "Товар (груз) получил / услуги, результаты работ, права принял", Hint: "должность / подпись / Ф.И.О. · Дата получения: ____________"},
			},
		})
	}

	footnotes := make([]string, 0, 4)
	if snap.IncludedMaterialsRef != "" {
		footnotes = append(footnotes, snap.IncludedMaterialsRef)
	}
	if snap.RevisionNo > 0 && snap.CorrectionReason != "" {
		footnotes = append(footnotes, "Причина исправления № "+strconv.Itoa(snap.RevisionNo)+": "+snap.CorrectionReason)
	}
	footnotes = append(footnotes, "Форма соответствует ПП РФ № 1137 (в ред. ПП РФ № 26 от 23.01.2026) и рекомендациям ФНС России (УПД). Редакция № "+strconv.Itoa(snap.RevisionNo)+".")

	return &printing.PrintData{
		FormLabel: title,
		Table: &printing.PrintTable{
			Title:           title,
			Subtitle:        subtitle,
			Badge:           badge,
			Landscape:       true,
			Compact:         true,
			HeaderRows:      headerRows,
			Columns:         columns,
			ColumnNumbers:   colNumbers,
			Rows:            rows,
			Totals:          totals,
			SignatureBlock:  sigPrimary,
			ExtraSignatures: extraSigs,
			Footnotes:       footnotes,
		},
	}
}

// CorrectionClosingPrintData builds a PrintData for КСФ or УКД (status 1/2)
// from an immutable CorrectionSnapshot with A (before), B (after), V (increase),
// G (decrease) rows and separate total increase / total decrease summaries.
func CorrectionClosingPrintData(snap closing.CorrectionSnapshot, variant string, policy *security.FieldPolicy) *printing.PrintData {
	isUKD := variant == "ukd" || (variant == "" && snap.DocFunction.HasTransferFunction())
	visible := func(col string) bool { return policy == nil || policy.IsFieldAllowed(col) }
	lineVis := func(col string) bool { return policy == nil || policy.IsTablePartFieldAllowed("lines", col) }
	dp := snap.Currency.DecimalPlaces
	money := func(allowed bool, v types.MinorUnits) string {
		if !allowed {
			return hidden
		}
		return render.FormatMoney(v, dp)
	}
	txt := func(allowed bool, v string) string {
		if !allowed {
			return hidden
		}
		if strings.TrimSpace(v) == "" {
			return notSet
		}
		return v
	}

	title := "Корректировочный счёт-фактура"
	badge := ""
	if isUKD {
		title = "Универсальный корректировочный документ"
		status := snap.DocFunction.UPDStatus()
		if status == "" {
			status = "1"
		}
		if status == "1" {
			badge = "Статус: 1 (КСФ и документ об изменении стоимости)"
		} else {
			badge = "Статус: 2 (документ об изменении стоимости)"
		}
	}

	subtitle := "№ " + txt(visible("number"), snap.Number) + " от " + txt(visible("date"), snap.Date)
	if snap.RevisionNo > 0 {
		subtitle += " · Исправление КСФ № " + strconv.Itoa(snap.RevisionNo) + " от " + txt(visible("correction_date"), snap.CorrectionDate)
	}
	origInfo := "№ " + snap.Original.Number + " от " + snap.Original.Date
	if snap.Original.RevisionNo > 0 {
		origInfo += " (с исправлением № " + strconv.Itoa(snap.Original.RevisionNo) + " от " + snap.Original.CorrectionDate + ")"
	}

	headerRows := [][]printing.PrintHeaderField{
		{
			{Label: "К счёту-фактуре (1б)", Value: txt(visible("tax_invoice_id"), origInfo)},
			{Label: "Основание корректировки", Value: txt(visible("basis"), snap.Basis.Label+" № "+snap.Basis.Number+" от "+snap.Basis.Date)},
		},
		{
			{Label: "Продавец (2)", Value: txt(visible("organization_id"), snap.Seller.DisplayName())},
			{Label: "ИНН/КПП продавца (2б)", Value: txt(visible("organization_id"), partyINNKPP(snap.Seller))},
		},
		{
			{Label: "Адрес продавца (2а)", Value: txt(visible("organization_id"), snap.Seller.Address)},
			{Label: "Валюта: наименование, код (4)", Value: txt(visible("currency_id"), snap.Currency.Name+", код "+snap.Currency.OKVCode)},
		},
		{
			{Label: "Покупатель (3)", Value: txt(visible("customer_id") && visible("payer_id"), snap.Buyer.DisplayName())},
			{Label: "ИНН/КПП покупателя (3б)", Value: txt(visible("customer_id") && visible("payer_id"), partyINNKPP(snap.Buyer))},
		},
		{
			{Label: "Адрес покупателя (3а)", Value: txt(visible("customer_id") && visible("payer_id"), snap.Buyer.Address)},
			{Label: "Договор", Value: txt(visible("contract_id"), snap.ContractRef)},
		},
	}
	if snap.PreviousNumber != "" {
		headerRows = append(headerRows, []printing.PrintHeaderField{
			{Label: "Предыдущий КСФ / УКД", Value: "№ " + snap.PreviousNumber + " от " + snap.PreviousDate},
			{Label: "Редакция", Value: strconv.Itoa(snap.RevisionNo)},
		})
	}

	columns := []printing.PrintColumn{
		{Label: "№ стр. исх. СФ"},
		{Label: "Наименование товара (работ, услуг) / показатель"},
		{Label: "ОКЕИ"},
		{Label: "Ед. изм."},
		{Label: "Кол-во", Number: true},
		{Label: "Цена без НДС", Number: true},
		{Label: "Стоимость без НДС", Number: true},
		{Label: "Ставка НДС"},
		{Label: "Сумма НДС", Number: true},
		{Label: "Стоимость с НДС", Number: true},
	}
	colNumbers := []string{"1", "1а / 1б", "2", "2а", "3", "4", "5", "7", "8", "9"}

	amountsAllowed := lineVis("old_total") && lineVis("new_total")
	rows := make([]printing.PrintTableRow, 0, len(snap.Lines)*4+2)
	for _, l := range snap.Lines {
		origNo := strconv.Itoa(l.OriginalLineNo)
		name := txt(lineVis("item_name"), l.ItemName)
		oldVAT := money(lineVis("old_vat_amount") && amountsAllowed, l.OldVATAmount)
		if l.OldVATExempt && lineVis("old_vat_amount") && amountsAllowed {
			oldVAT = "без НДС"
		}
		newVAT := money(lineVis("new_vat_amount") && amountsAllowed, l.NewVATAmount)
		if l.NewVATExempt && lineVis("new_vat_amount") && amountsAllowed {
			newVAT = "без НДС"
		}
		// А (до изменения)
		rows = append(rows, printing.PrintTableRow{Values: []string{
			origNo, name + " · А (до изменения)", txt(lineVis("okei_code"), l.OKEICode), txt(lineVis("unit"), l.Unit),
			formatQtyAllowed(lineVis("old_quantity"), l.OldQuantity),
			money(lineVis("old_price_without_vat"), l.OldPriceWithoutVAT),
			money(lineVis("old_amount_without_vat"), l.OldAmountWithoutVAT),
			txt(lineVis("old_vat_rate_label"), l.OldVATRateLabel),
			oldVAT,
			money(amountsAllowed, l.OldTotal),
		}})
		// Б (после изменения)
		rows = append(rows, printing.PrintTableRow{Values: []string{
			"", "Б (после изменения)", txt(lineVis("okei_code"), l.OKEICode), txt(lineVis("unit"), l.Unit),
			formatQtyAllowed(lineVis("new_quantity"), l.NewQuantity),
			money(lineVis("new_price_without_vat"), l.NewPriceWithoutVAT),
			money(lineVis("new_amount_without_vat"), l.NewAmountWithoutVAT),
			txt(lineVis("new_vat_rate_label"), l.NewVATRateLabel),
			newVAT,
			money(amountsAllowed, l.NewTotal),
		}})
		// В (увеличение)
		if l.IncreaseWithoutVAT > 0 || l.IncreaseVAT > 0 || l.IncreaseTotal > 0 {
			rows = append(rows, printing.PrintTableRow{Values: []string{
				"", "В (увеличение)", "X", "X", "X", "X",
				money(amountsAllowed, l.IncreaseWithoutVAT), "X",
				money(amountsAllowed && lineVis("increase_vat"), l.IncreaseVAT),
				money(amountsAllowed, l.IncreaseTotal),
			}})
		}
		// Г (уменьшение)
		if l.DecreaseWithoutVAT > 0 || l.DecreaseVAT > 0 || l.DecreaseTotal > 0 {
			rows = append(rows, printing.PrintTableRow{Values: []string{
				"", "Г (уменьшение)", "X", "X", "X", "X",
				money(amountsAllowed, l.DecreaseWithoutVAT), "X",
				money(amountsAllowed && lineVis("decrease_vat"), l.DecreaseVAT),
				money(amountsAllowed, l.DecreaseTotal),
			}})
		}
	}

	rows = append(rows,
		printing.PrintTableRow{
			Values: []string{
				"", "Всего увеличение (сумма строк В)", "", "", "", "",
				money(visible("increase_without_vat") && amountsAllowed, snap.IncreaseWithoutVAT), "X",
				money(visible("increase_vat") && amountsAllowed, snap.IncreaseVAT),
				money(visible("increase_total") && amountsAllowed, snap.IncreaseTotal),
			},
			Emphasis: true,
		},
		printing.PrintTableRow{
			Values: []string{
				"", "Всего уменьшение (сумма строк Г)", "", "", "", "",
				money(visible("decrease_without_vat") && amountsAllowed, snap.DecreaseWithoutVAT), "X",
				money(visible("decrease_vat") && amountsAllowed, snap.DecreaseVAT),
				money(visible("decrease_total") && amountsAllowed, snap.DecreaseTotal),
			},
			Emphasis: true,
		},
	)

	sumWithCur := func(allowed bool, v types.MinorUnits) string {
		if !allowed {
			return hidden
		}
		return render.FormatMoney(v, dp) + " " + snap.Currency.Code
	}
	totals := []printing.PrintTotalLine{
		{Label: "Всего увеличение с НДС (строка В)", Value: sumWithCur(visible("increase_total") && amountsAllowed, snap.IncreaseTotal), Grand: snap.IncreaseTotal > 0},
		{Label: "В том числе НДС увеличение", Value: sumWithCur(visible("increase_vat") && amountsAllowed, snap.IncreaseVAT)},
		{Label: "Всего уменьшение с НДС (строка Г)", Value: sumWithCur(visible("decrease_total") && amountsAllowed, snap.DecreaseTotal), Grand: snap.DecreaseTotal > 0},
		{Label: "В том числе НДС уменьшение", Value: sumWithCur(visible("decrease_vat") && amountsAllowed, snap.DecreaseVAT)},
	}

	sigPrimary := sellerTaxSignatures(snap.Seller, visible("organization_id"))
	var extraSigs []*printing.PrintSignatureBlock
	if isUKD {
		extraSigs = append(extraSigs, &printing.PrintSignatureBlock{
			Layout: printing.SignatureLayoutHorizontal,
			Entries: []printing.PrintSignatureEntry{
				{Role: "Уведомление / предложение об изменении стоимости направил (продавец)", Hint: "должность / подпись / Ф.И.О."},
				{Role: "Согласие / уведомление об изменении стоимости получил (покупатель)", Hint: "должность / подпись / Ф.И.О."},
			},
		})
	}
	footnotes := []string{
		"Форма соответствует ПП РФ № 1137 (Приложение № 2, ред. № 26 от 23.01.2026) и формату ФНС УКД 5.02 (Приказ № ЕД-1-26/29@ от 19.01.2026). Редакция № " + strconv.Itoa(snap.RevisionNo) + ".",
	}
	if snap.RevisionNo > 0 && snap.CorrectionReason != "" {
		footnotes = append(footnotes, "Причина исправления № "+strconv.Itoa(snap.RevisionNo)+": "+snap.CorrectionReason)
	}

	return &printing.PrintData{
		FormLabel: title,
		Table: &printing.PrintTable{
			Title:           title,
			Subtitle:        subtitle,
			Badge:           badge,
			Landscape:       true,
			Compact:         true,
			HeaderRows:      headerRows,
			Columns:         columns,
			ColumnNumbers:   colNumbers,
			Rows:            rows,
			Totals:          totals,
			SignatureBlock:  sigPrimary,
			ExtraSignatures: extraSigs,
			Footnotes:       footnotes,
		},
	}
}

func sellerTaxSignatures(seller closing.PartySnapshot, allowed bool) *printing.PrintSignatureBlock {
	if !allowed {
		return printing.HorizontalSignatures("Руководитель организации или иное уполномоченное лицо", "Главный бухгалтер или иное уполномоченное лицо")
	}
	if seller.IsSoleTrader() {
		ogrnipHint := "ОГРНИП " + seller.OGRN
		if seller.OGRNIPDate != "" {
			ogrnipHint += " от " + seller.OGRNIPDate
		}
		return &printing.PrintSignatureBlock{
			Layout: printing.SignatureLayoutHorizontal,
			Entries: []printing.PrintSignatureEntry{
				{
					Role: "Индивидуальный предприниматель или иное уполномоченное лицо",
					Hint: "подпись / " + seller.DisplayName() + " · " + ogrnipHint,
				},
			},
		}
	}
	dirHint := "подпись / Ф.И.О."
	if seller.Director != "" {
		dirHint = "подпись / " + seller.Director
	}
	accHint := "подпись / Ф.И.О."
	if seller.Accountant != "" {
		accHint = "подпись / " + seller.Accountant
	}
	return &printing.PrintSignatureBlock{
		Layout: printing.SignatureLayoutHorizontal,
		Entries: []printing.PrintSignatureEntry{
			{Role: "Руководитель организации или иное уполномоченное лицо", Hint: dirHint},
			{Role: "Главный бухгалтер или иное уполномоченное лицо", Hint: accHint},
		},
	}
}

func partyINNKPP(p closing.PartySnapshot) string {
	inn := strings.TrimSpace(p.INN)
	kpp := strings.TrimSpace(p.KPP)
	switch {
	case inn == "" && kpp == "":
		return notSet
	case kpp == "":
		return inn
	default:
		return inn + " / " + kpp
	}
}

func partyTitleWithAddr(p closing.PartySnapshot) string {
	name := p.DisplayName()
	addr := strings.TrimSpace(p.Address)
	if name == "" {
		return notSet
	}
	if addr == "" {
		return name
	}
	return name + ", " + addr
}

func formatQtyAllowed(allowed bool, q types.Quantity) string {
	if !allowed {
		return hidden
	}
	return formatQuantity(q)
}
