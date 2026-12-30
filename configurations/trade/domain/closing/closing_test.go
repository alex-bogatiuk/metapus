package closing_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func mskLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	return loc
}

func rubCurrency() closing.CurrencySnapshot {
	return closing.CurrencySnapshot{
		ID:            id.New(),
		Code:          "RUB",
		OKVCode:       "643",
		Name:          "Российский рубль",
		DecimalPlaces: 2,
	}
}

func companySeller() closing.PartySnapshot {
	return closing.PartySnapshot{
		ID:               id.New(),
		Name:             "ООО «Метапус Авто»",
		FullName:         "Общество с ограниченной ответственностью «Метапус Авто»",
		LegalForm:        "company",
		INN:              "7701234567",
		KPP:              "770101001",
		OGRN:             "1157746000001",
		Address:          "125009, г. Москва, ул. Тверская, д. 10, оф. 401",
		Director:         "Иванов Иван Иванович",
		Accountant:       "Петрова Анна Сергеевна",
		EDOParticipantID: "2BM-7701234567-770101001-202601010000001",
	}
}

func soleTraderSeller() closing.PartySnapshot {
	return closing.PartySnapshot{
		ID:               id.New(),
		Name:             "ИП Сидоров Алексей Викторович",
		FullName:         "Индивидуальный предприниматель Сидоров Алексей Викторович",
		LegalForm:        "sole_trader",
		INN:              "770123456789",
		OGRN:             "321774600012345",
		OGRNIPDate:       "15.03.2021",
		Address:          "119019, г. Москва, ул. Арбат, д. 5",
		Director:         "Сидоров Алексей Викторович",
		EDOParticipantID: "2BM-770123456789-202601010000002",
	}
}

func companyBuyer() closing.PartySnapshot {
	return closing.PartySnapshot{
		ID:               id.New(),
		Name:             "ООО «Северная Логистика»",
		FullName:         "Общество с ограниченной ответственностью «Северная Логистика»",
		LegalForm:        "company",
		INN:              "7801234568",
		KPP:              "780101001",
		OGRN:             "1167847000002",
		Address:          "191025, г. Санкт-Петербург, Невский пр., д. 55",
		EDOParticipantID: "2BM-7801234568-780101001-202601010000003",
	}
}

func qty(whole, frac10000 int64) types.Quantity {
	return types.Quantity(whole*types.QuantityScale + frac10000)
}

func TestBuildPrimary_GoodsServicesWorksMixedAndWorkOrderMaterials(t *testing.T) {
	t.Parallel()
	loc := mskLoc(t)
	now := time.Date(2026, 4, 15, 14, 30, 0, 0, loc)
	rate22 := id.New()
	rate10 := id.New()
	rate7 := id.New()
	rate5 := id.New()
	rate0 := id.New()
	payer := companyBuyer()
	customer := closing.PartySnapshot{
		ID:        id.New(),
		Name:      "ООО «Филиал Автопарк»",
		FullName:  "ООО «Филиал Автопарк»",
		LegalForm: "company",
		INN:       "5001234569",
		KPP:       "500101001",
		Address:   "141000, Московская обл., г. Мытищи, ул. Мира, д. 1",
	}

	in := closing.SourcePrimaryInput{
		BasisType:            "WorkOrder",
		BasisID:              id.New(),
		BasisNumber:          "ЗН-2026-00042",
		BasisDate:            now,
		BasisLabel:           "Заказ-наряд",
		Posted:               true,
		WorkOrderClosed:      true,
		VATMode:              vat.Included,
		SellerVATPayer:       true,
		Currency:             rubCurrency(),
		Seller:               companySeller(),
		Buyer:                payer,
		Customer:             &customer,
		PaymentDocRef:        "№ ПП-101 от 14.04.2026",
		AdvanceInvoiceRef:    "№ АСФ-15 от 14.04.2026",
		IncludedMaterialsRef: "Включённые в стоимость работ материалы: Очиститель тормозов (0,5 л), Смазка медная (1 шт.)",
		Lines: []closing.SourcePrimaryLine{
			{
				SourceLineNo: 1, Kind: closing.SourceWork, ItemID: id.New(), ItemCode: "W-01",
				ItemName: "Замена тормозных колодок передних", Unit: "н/ч", Quantity: qty(1, 5000),
				Price: 244000, Amount: 366000, VATRateID: &rate22, VATPercent: qty(22, 0), VATAmount: 66000, Total: 366000,
			},
			{
				SourceLineNo: 2, Kind: closing.SourceGoods, ItemID: id.New(), ItemCode: "G-01",
				ItemName: "Колодки тормозные передние Brembo P85075", Unit: "компл.", Quantity: qty(1, 0),
				Price: 550000, Amount: 550000, VATRateID: &rate10, VATPercent: qty(10, 0), VATAmount: 50000, Total: 550000,
			},
			{
				SourceLineNo: 3, Kind: closing.SourceService, ItemID: id.New(), ItemCode: "S-01",
				ItemName: "Компьютерная диагностика электронных систем", Unit: "усл.", Quantity: qty(0, 1250),
				Price: 856000, Amount: 107000, VATRateID: &rate7, VATPercent: qty(7, 0), VATAmount: 7000, Total: 107000,
			},
			{
				SourceLineNo: 4, Kind: closing.SourceGoods, ItemID: id.New(), ItemCode: "G-02",
				ItemName: "Жидкость тормозная DOT-4 0.5л", Unit: "л", Quantity: qty(1, 5000),
				Price: 70000, Amount: 105000, VATRateID: &rate5, VATPercent: qty(5, 0), VATAmount: 5000, Total: 105000,
			},
			{
				SourceLineNo: 5, Kind: closing.SourceService, ItemID: id.New(), ItemCode: "S-02",
				ItemName: "Международная экспедиция запасных частей", Unit: "усл.", Quantity: qty(1, 0),
				Price: 100000, Amount: 100000, VATRateID: &rate0, VATPercent: qty(0, 0), VATAmount: 0, Total: 100000,
			},
			{
				SourceLineNo: 6, Kind: closing.SourceService, ItemID: id.New(), ItemCode: "S-03",
				ItemName: "Гарантийная диагностика (без НДС)", Unit: "усл.", Quantity: qty(1, 0),
				Price: 50000, Amount: 50000, VATExempt: true, VATAmount: 0, Total: 50000,
			},
		},
	}

	snap, err := closing.BuildPrimary(id.New(), "СФ-2026-00001", now, closing.FuncUPD1, 0, nil, "", in, loc)
	require.NoError(t, err)
	require.Empty(t, closing.ValidatePrimaryRequisites(snap))
	require.Len(t, snap.Lines, 6)
	require.Equal(t, types.MinorUnits(1150000), snap.AmountWithoutVAT)
	require.Equal(t, types.MinorUnits(128000), snap.VATAmount)
	require.Equal(t, types.MinorUnits(1278000), snap.TotalAmount)
	require.Equal(t, "356", snap.Lines[0].OKEICode)
	require.Equal(t, "839", snap.Lines[1].OKEICode)
	require.Equal(t, "22%", snap.Lines[0].VATRateLabel)
	require.Equal(t, "10%", snap.Lines[1].VATRateLabel)
	require.Equal(t, "7%", snap.Lines[2].VATRateLabel)
	require.Equal(t, "5%", snap.Lines[3].VATRateLabel)
	require.Equal(t, "0%", snap.Lines[4].VATRateLabel)
	require.Equal(t, "без НДС", snap.Lines[5].VATRateLabel)
	// Exact unit price without VAT for 1.5 qty and 3000.00 RUB without VAT = 2000.00 RUB (200000 minor units)
	require.Equal(t, types.MinorUnits(200000), snap.Lines[0].PriceWithoutVAT)
	// Exact unit price without VAT for 0.125 qty and 1000.00 RUB without VAT = 8000.00 RUB (800000 minor units)
	require.Equal(t, types.MinorUnits(800000), snap.Lines[2].PriceWithoutVAT)
	require.NotNil(t, snap.Customer)
	require.Contains(t, snap.IncludedMaterialsRef, "Очиститель тормозов")

	art, err := closing.BuildUPDXML(snap, now, loc)
	require.NoError(t, err)
	require.Equal(t, closing.FormatUPD503, art.Format)
	require.NoError(t, closing.ValidateUPDXML(art.Bytes))

	// Fingerprint stability: identical input -> identical hash; modified line -> different hash.
	fp1, err := closing.SourceFingerprint(in)
	require.NoError(t, err)
	fp2, err := closing.SourceFingerprint(in)
	require.NoError(t, err)
	require.Equal(t, fp1, fp2)

	in.Lines[0].Total += 100
	fp3, err := closing.SourceFingerprint(in)
	require.NoError(t, err)
	require.NotEqual(t, fp1, fp3)
}

func TestBuildPrimary_SupplierOwnedRejected(t *testing.T) {
	t.Parallel()
	loc := mskLoc(t)
	now := time.Now().In(loc)
	tests := []struct {
		name string
		give string
	}{
		{name: "goods receipt", give: "GoodsReceipt"},
		{name: "purchase return", give: "PurchaseReturn"},
		{name: "purchase correction", give: "PurchaseCorrection"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := closing.BuildPrimary(id.New(), "СФ-1", now, closing.FuncUPD1, 0, nil, "", closing.SourcePrimaryInput{
				BasisType: tt.give,
				BasisID:   id.New(),
				Posted:    true,
			}, loc)
			require.Error(t, err)
			appErr, ok := apperror.AsAppError(err)
			require.True(t, ok)
			require.Equal(t, closing.CodeSupplierOwned, appErr.Code)
		})
	}
}

func TestValidatePrimaryRequisites_SoleTraderAndMissingFields(t *testing.T) {
	t.Parallel()
	loc := mskLoc(t)
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)

	// Sole trader missing OGRNIP and OGRNIPDate fails Decree 26 check.
	badIP := soleTraderSeller()
	badIP.OGRN = ""
	badIP.OGRNIPDate = ""
	in := closing.SourcePrimaryInput{
		BasisType:      "GoodsIssue",
		BasisID:        id.New(),
		BasisNumber:    "РН-1",
		BasisDate:      now,
		BasisLabel:     "Расходная накладная",
		Posted:         true,
		VATMode:        vat.None,
		SellerVATPayer: false,
		Currency:       rubCurrency(),
		Seller:         badIP,
		Buyer:          companyBuyer(),
		Lines: []closing.SourcePrimaryLine{
			{SourceLineNo: 1, Kind: closing.SourceGoods, ItemID: id.New(), ItemName: "Фильтр масляный", Unit: "шт.", Quantity: qty(2, 0), Price: 50000, Amount: 100000, VATExempt: true, Total: 100000},
		},
	}
	snap, err := closing.BuildPrimary(id.New(), "СФ-2", now, closing.FuncUPD2, 0, nil, "", in, loc)
	require.NoError(t, err)
	issues := closing.ValidatePrimaryRequisites(snap)
	require.GreaterOrEqual(t, len(issues), 2)

	// With OGRNIP + OGRNIPDate populated, passes validation and builds valid XML 5.03.
	in.Seller = soleTraderSeller()
	snapOK, err := closing.BuildPrimary(id.New(), "СФ-2", now, closing.FuncUPD2, 0, nil, "", in, loc)
	require.NoError(t, err)
	require.Empty(t, closing.ValidatePrimaryRequisites(snapOK))
	art, err := closing.BuildUPDXML(snapOK, now, loc)
	require.NoError(t, err)
	require.NoError(t, closing.ValidateUPDXML(art.Bytes))
}

func TestBuildCorrection_S01BeforeAfterAndXML502(t *testing.T) {
	t.Parallel()
	loc := mskLoc(t)
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, loc)
	rate20 := id.New()
	rate22 := id.New()

	in := closing.SourceCorrectionInput{
		BasisType:      "SalesCorrection",
		BasisID:        id.New(),
		BasisNumber:    "КР-2026-00005",
		BasisDate:      now,
		BasisLabel:     "Корректировка реализации",
		Posted:         true,
		VATMode:        vat.Included,
		SellerVATPayer: true,
		Currency:       rubCurrency(),
		Seller:         companySeller(),
		Buyer:          companyBuyer(),
		Original: closing.OriginalInvoiceRef{
			ID:     id.New(),
			Number: "СФ-2026-00001",
			Date:   "01.06.2026",
		},
		PreviousNumber: "КСФ-2026-00001",
		PreviousDate:   "05.06.2026",
		Lines: []closing.SourceCorrectionLine{
			{
				// Quantity decrease (partial return / reduction)
				OriginalLineNo: 1, Kind: closing.SourceGoods, ItemID: id.New(), ItemCode: "A1",
				ItemName: "Масло моторное 5W-30 4л", Unit: "шт.",
				OldQuantity: qty(4, 0), NewQuantity: qty(2, 0),
				OldPrice: 366000, NewPrice: 366000,
				OldAmount: 1464000, NewAmount: 732000,
				OldVATRateID: &rate22, OldVATPercent: qty(22, 0), OldVATAmount: 264000, OldTotal: 1464000,
				NewVATRateID: &rate22, NewVATPercent: qty(22, 0), NewVATAmount: 132000, NewTotal: 732000,
			},
			{
				// Price & VAT rate increase (20% -> 22%)
				OriginalLineNo: 2, Kind: closing.SourceGoods, ItemID: id.New(), ItemCode: "A2",
				ItemName: "Фильтр воздушный", Unit: "шт.",
				OldQuantity: qty(2, 0), NewQuantity: qty(2, 0),
				OldPrice: 120000, NewPrice: 183000,
				OldAmount: 240000, NewAmount: 366000,
				OldVATRateID: &rate20, OldVATPercent: qty(20, 0), OldVATAmount: 40000, OldTotal: 240000,
				NewVATRateID: &rate22, NewVATPercent: qty(22, 0), NewVATAmount: 66000, NewTotal: 366000,
			},
			{
				// Full return (NewQuantity == 0)
				OriginalLineNo: 3, Kind: closing.SourceGoods, ItemID: id.New(), ItemCode: "A3",
				ItemName: "Свеча зажигания NGK", Unit: "шт.",
				OldQuantity: qty(4, 0), NewQuantity: qty(0, 0),
				OldPrice: 61000, NewPrice: 61000,
				OldAmount: 244000, NewAmount: 0,
				OldVATRateID: &rate22, OldVATPercent: qty(22, 0), OldVATAmount: 44000, OldTotal: 244000,
				NewVATRateID: &rate22, NewVATPercent: qty(22, 0), NewVATAmount: 0, NewTotal: 0,
			},
		},
	}

	corrDate := now.AddDate(0, 0, 1)
	snap, err := closing.BuildCorrection(id.New(), "КСФ-2026-00002", now, closing.FuncUKD1, 1, &corrDate, "Уточнение наименования покупателя", in, loc)
	require.NoError(t, err)
	require.Empty(t, closing.ValidateCorrectionRequisites(snap))

	// Increase from line 2: +1000.00 without VAT, +260.00 VAT, +1260.00 total
	require.Equal(t, types.MinorUnits(100000), snap.IncreaseWithoutVAT)
	require.Equal(t, types.MinorUnits(26000), snap.IncreaseVAT)
	require.Equal(t, types.MinorUnits(126000), snap.IncreaseTotal)
	// Decrease from lines 1+3: -(6000+2000)=8000 without VAT, -(1320+440)=1760 VAT, -(7320+2440)=9760 total
	require.Equal(t, types.MinorUnits(800000), snap.DecreaseWithoutVAT)
	require.Equal(t, types.MinorUnits(176000), snap.DecreaseVAT)
	require.Equal(t, types.MinorUnits(976000), snap.DecreaseTotal)
	// Full return keeps OldPriceWithoutVAT in NewPriceWithoutVAT
	require.Equal(t, snap.Lines[2].OldPriceWithoutVAT, snap.Lines[2].NewPriceWithoutVAT)

	art, err := closing.BuildUKDXML(snap, now, loc)
	require.NoError(t, err)
	require.Equal(t, closing.FormatUKD502, art.Format)
	require.NoError(t, closing.ValidateUKDXML(art.Bytes))
}

func TestEDOStateMachine(t *testing.T) {
	t.Parallel()
	sendTests := []struct {
		name    string
		give    closing.EDOState
		wantErr bool
		wantCd  string
	}{
		{name: "prepared allowed", give: closing.EDOPrepared, wantErr: false},
		{name: "error retry allowed", give: closing.EDOError, wantErr: false},
		{name: "unknown blocked until reconcile", give: closing.EDOUnknown, wantErr: true, wantCd: closing.CodeEDOUnknown},
		{name: "sending blocked", give: closing.EDOSending, wantErr: true, wantCd: closing.CodeEDOLocked},
		{name: "sent blocked", give: closing.EDOSent, wantErr: true, wantCd: closing.CodeEDOLocked},
		{name: "accepted blocked", give: closing.EDOAccepted, wantErr: true, wantCd: closing.CodeEDOLocked},
	}
	for _, tt := range sendTests {
		t.Run(tt.name, func(t *testing.T) {
			err := closing.CanSend(tt.give)
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			if tt.wantCd != "" {
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, tt.wantCd, appErr.Code)
			}
		})
	}

	require.True(t, closing.CanTransition(closing.EDOUnknown, closing.EDOSent))
	require.True(t, closing.CanTransition(closing.EDOUnknown, closing.EDOError))
	require.True(t, closing.CanTransition(closing.EDOSent, closing.EDODelivered))
	require.True(t, closing.CanTransition(closing.EDODelivered, closing.EDOAccepted))
	require.True(t, closing.CanTransition(closing.EDODelivered, closing.EDOClarificationRequested))
	require.False(t, closing.CanTransition(closing.EDOAccepted, closing.EDORejected))
	require.False(t, closing.CanTransition(closing.EDORejected, closing.EDOAccepted))
	require.True(t, closing.IsTerminalState(closing.EDOAccepted))
	require.True(t, closing.IsTerminalState(closing.EDORejected))
	require.False(t, closing.IsTerminalState(closing.EDOUnknown))
}
