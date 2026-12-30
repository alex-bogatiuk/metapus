package printforms_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func buildRichPrimarySnapshot(t *testing.T, fn closing.DocFunction, lineCount int, revNo int) closing.PrimarySnapshot {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	now := time.Date(2026, 4, 25, 15, 0, 0, 0, loc)
	rate22 := id.New()
	rate10 := id.New()
	rate5 := id.New()

	lines := make([]closing.SourcePrimaryLine, 0, lineCount)
	for i := 0; i < lineCount; i++ {
		switch i % 3 {
		case 0:
			lines = append(lines, closing.SourcePrimaryLine{
				SourceLineNo: i + 1, Kind: closing.SourceGoods, ItemID: id.New(),
				ItemName: "Позиция " + strconv.Itoa(i+1) + ": Комплект тормозных дисков и колодок вентилируемых повышенной износостойкости для коммерческого транспорта",
				Unit:     "компл.", Quantity: types.Quantity(15000), // 1.5
				Price: 244000, Amount: 366000, VATRateID: &rate22, VATPercent: types.Quantity(220000), VATAmount: 66000, Total: 366000,
			})
		case 1:
			lines = append(lines, closing.SourcePrimaryLine{
				SourceLineNo: i + 1, Kind: closing.SourceWork, ItemID: id.New(),
				ItemName: "Позиция " + strconv.Itoa(i+1) + ": Регламентное техническое обслуживание ходовой части и диагностика рулевого управления",
				Unit:     "н/ч", Quantity: types.Quantity(22500), // 2.25
				Price: 220000, Amount: 495000, VATRateID: &rate10, VATPercent: types.Quantity(100000), VATAmount: 45000, Total: 495000,
			})
		default:
			lines = append(lines, closing.SourcePrimaryLine{
				SourceLineNo: i + 1, Kind: closing.SourceService, ItemID: id.New(),
				ItemName: "Позиция " + strconv.Itoa(i+1) + ": Техническая мойка агрегатов и утилизация расходных материалов",
				Unit:     "усл.", Quantity: types.Quantity(10000),
				Price: 105000, Amount: 105000, VATRateID: &rate5, VATPercent: types.Quantity(50000), VATAmount: 5000, Total: 105000,
			})
		}
	}
	var corrDate *time.Time
	reason := ""
	if revNo > 0 {
		d := now.AddDate(0, 0, 2)
		corrDate = &d
		reason = "Уточнён юридический адрес и реквизиты авансового счёта-фактуры"
	}
	in := closing.SourcePrimaryInput{
		BasisType:            "WorkOrder",
		BasisID:              id.New(),
		BasisNumber:          "ЗН-2026-00421",
		BasisDate:            now,
		BasisLabel:           "Заказ-наряд",
		Posted:               true,
		WorkOrderClosed:      true,
		VATMode:              vat.Included,
		SellerVATPayer:       true,
		PaymentDocRef:        "№ ПП-901 от 24.04.2026",
		AdvanceInvoiceRef:    "№ АСФ-44 от 24.04.2026",
		StateContractID:      "2626187000010000000000099",
		IncludedMaterialsRef: "Включённые в стоимость работ материалы: Очиститель тормозов (0,5 л), Смазка высокотемпературная (1 шт.)",
		Currency:             closing.CurrencySnapshot{ID: id.New(), Code: "RUB", OKVCode: "643", Name: "Российский рубль", DecimalPlaces: 2},
		Seller: closing.PartySnapshot{
			ID: id.New(), Name: "ООО «Метапус Сервис»",
			FullName: "Общество с ограниченной ответственностью «Метапус Сервис и Торговля Автозапчастями»",
			LegalForm: "company", INN: "7701234567", KPP: "770101001", OGRN: "1157746000001",
			Address:    "125009, Российская Федерация, г. Москва, внутригородская территория муниципальный округ Тверской, ул. Тверская, д. 10, стр. 1, помещ. IV, ком. 401",
			Director:   "Иванов Иван Иванович",
			Accountant: "Петрова Анна Сергеевна",
		},
		Buyer: closing.PartySnapshot{
			ID: id.New(), Name: "ООО «Северная Логистическая Компания»",
			FullName: "Общество с ограниченной ответственностью «Северная Логистическая Компания»",
			LegalForm: "company", INN: "7801234568", KPP: "780101001",
			Address: "191025, Российская Федерация, г. Санкт-Петербург, Невский проспект, дом 55, литера А, офис 210",
		},
		Customer: &closing.PartySnapshot{
			ID: id.New(), Name: "ООО «Автопарк Северо-Запад»", FullName: "ООО «Автопарк Северо-Запад»",
			LegalForm: "company", INN: "4701234569", KPP: "470101001", Address: "г. Всеволожск, ул. Заводская, д. 3",
		},
		Lines: lines,
	}
	snap, err := closing.BuildPrimary(id.New(), "СФ-2026-00421", now, fn, revNo, corrDate, reason, in, loc)
	require.NoError(t, err)
	return snap
}

func TestClosingPrintForms_HTMLDOCXPackAndFLS(t *testing.T) {
	t.Parallel()
	renderer, err := render.NewRenderer()
	require.NoError(t, err)

	// 1. UPD-1 (multipage 30 rows, Cyrillic, long names/addresses, mixed VAT rates, line 5b, included materials)
	updSnap := buildRichPrimarySnapshot(t, closing.FuncUPD1, 30, 1)
	updData := printforms.PrimaryClosingPrintData(updSnap, "upd", nil)
	var updHTML bytes.Buffer
	require.NoError(t, renderer.Render(&updHTML, printing.TableTemplate, updData))
	htmlStr := updHTML.String()
	for _, want := range []string{
		"Универсальный передаточный документ",
		"Статус: 1",
		"№ СФ-2026-00421 от 25.04.2026",
		"Исправление № 1",
		"№ АСФ-44 от 24.04.2026",
		"22%", "10%", "5%",
		"1,5", "2,25",
		"Российский рубль, код 643",
		"Очиститель тормозов",
		"size: A4 landscape",
		"Товар (груз) передал",
		"Товар (груз) получил",
	} {
		require.Contains(t, htmlStr, want)
	}
	// DOCX export works cleanly on landscape/compact closing form.
	var docxBuf bytes.Buffer
	require.NoError(t, render.RenderDOCX(&docxBuf, updData))
	require.Greater(t, docxBuf.Len(), 1000)

	// 2. Pure SF form & sole trader OGRNIP + assignment date
	sfSnap := buildRichPrimarySnapshot(t, closing.FuncSF, 3, 0)
	sfSnap.Seller = closing.PartySnapshot{
		ID: id.New(), Name: "ИП Сидоров А.В.", FullName: "ИП Сидоров Алексей Викторович",
		LegalForm: "sole_trader", INN: "770123456789", OGRN: "321774600012345", OGRNIPDate: "15.03.2021",
		Address: "119019, г. Москва, ул. Арбат, д. 5", Director: "Сидоров Алексей Викторович",
	}
	sfData := printforms.PrimaryClosingPrintData(sfSnap, "sf", nil)
	var sfHTML bytes.Buffer
	require.NoError(t, renderer.Render(&sfHTML, printing.TableTemplate, sfData))
	require.Contains(t, sfHTML.String(), "Счёт-фактура")
	require.Contains(t, sfHTML.String(), "321774600012345")
	require.Contains(t, sfHTML.String(), "15.03.2021")

	// 3. UKD-1 with before/after/increase/decrease (A/B/V/G rows)
	loc, _ := time.LoadLocation("Europe/Moscow")
	now := time.Date(2026, 6, 12, 12, 0, 0, 0, loc)
	rate22 := id.New()
	corrSnap, err := closing.BuildCorrection(id.New(), "КСФ-2026-00015", now, closing.FuncUKD1, 0, nil, "", closing.SourceCorrectionInput{
		BasisType: "SalesCorrection", BasisID: id.New(), BasisNumber: "КР-2026-00015", BasisDate: now, BasisLabel: "Корректировка реализации",
		Posted: true, VATMode: vat.Included, SellerVATPayer: true,
		Currency: updSnap.Currency, Seller: updSnap.Seller, Buyer: updSnap.Buyer,
		Original: closing.OriginalInvoiceRef{ID: updSnap.DocumentID, Number: updSnap.Number, Date: updSnap.Date},
		Lines: []closing.SourceCorrectionLine{
			{
				OriginalLineNo: 1, Kind: closing.SourceGoods, ItemID: id.New(), ItemName: "Комплект тормозных дисков", Unit: "компл.",
				OldQuantity: types.Quantity(20000), NewQuantity: types.Quantity(10000),
				OldPrice: 244000, NewPrice: 244000, OldAmount: 488000, NewAmount: 244000,
				OldVATRateID: &rate22, OldVATPercent: types.Quantity(220000), OldVATAmount: 88000, OldTotal: 488000,
				NewVATRateID: &rate22, NewVATPercent: types.Quantity(220000), NewVATAmount: 44000, NewTotal: 244000,
			},
			{
				OriginalLineNo: 2, Kind: closing.SourceWork, ItemID: id.New(), ItemName: "Замена дисков", Unit: "н/ч",
				OldQuantity: types.Quantity(10000), NewQuantity: types.Quantity(10000),
				OldPrice: 122000, NewPrice: 183000, OldAmount: 122000, NewAmount: 183000,
				OldVATRateID: &rate22, OldVATPercent: types.Quantity(220000), OldVATAmount: 22000, OldTotal: 122000,
				NewVATRateID: &rate22, NewVATPercent: types.Quantity(220000), NewVATAmount: 33000, NewTotal: 183000,
			},
		},
	}, loc)
	require.NoError(t, err)
	ukdData := printforms.CorrectionClosingPrintData(corrSnap, "ukd", nil)
	var ukdHTML bytes.Buffer
	require.NoError(t, renderer.Render(&ukdHTML, printing.TableTemplate, ukdData))
	for _, want := range []string{
		"Универсальный корректировочный документ",
		"№ КСФ-2026-00015 от 12.06.2026",
		"№ СФ-2026-00421 от 25.04.2026",
		"А (до изменения)", "Б (после изменения)", "В (увеличение)", "Г (уменьшение)",
		"Всего увеличение (сумма строк В)", "Всего уменьшение (сумма строк Г)",
	} {
		require.Contains(t, ukdHTML.String(), want)
	}

	// 4. Bundle pack via render.Pack
	packHTML, err := render.Pack("Комплект № СФ-2026-00421", updData, ukdData)
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(packHTML, `<section class="pack-section`))

	// 5. FLS policy masks restricted financial totals & line sums even on immutable snapshot!
	pol := &security.FieldPolicy{
		AllowedFields: []string{"*", "-total_amount", "-vat_amount"},
		TableParts:    map[string][]string{"lines": {"*", "-total", "-vat_amount"}},
	}
	maskedData := printforms.PrimaryClosingPrintData(sfSnap, "upd", pol)
	var maskedHTML bytes.Buffer
	require.NoError(t, renderer.Render(&maskedHTML, printing.TableTemplate, maskedData))
	require.Contains(t, maskedHTML.String(), "скрыто")

	// Optional dump for visual verification in Playwright when METAPUS_PRINT_DUMP_DIR is set.
	if dumpDir := os.Getenv("METAPUS_PRINT_DUMP_DIR"); dumpDir != "" {
		require.NoError(t, os.MkdirAll(dumpDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dumpDir, "upd-30rows.html"), updHTML.Bytes(), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dumpDir, "sf-ip.html"), sfHTML.Bytes(), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dumpDir, "ukd-abvg.html"), ukdHTML.Bytes(), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dumpDir, "pack.html"), []byte(packHTML), 0o600))
	}
}
