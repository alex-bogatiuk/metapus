package edo_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/edo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func msk(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	return loc
}

func samplePrimarySnapshot(t *testing.T, fn closing.DocFunction, revNo int, seller closing.PartySnapshot) closing.PrimarySnapshot {
	t.Helper()
	loc := msk(t)
	now := time.Date(2026, 4, 20, 11, 0, 0, 0, loc)
	var corrDate *time.Time
	reason := ""
	if revNo > 0 {
		d := now.AddDate(0, 0, 1)
		corrDate = &d
		reason = "Исправление адреса грузополучателя"
	}
	rate22 := id.New()
	rate10 := id.New()
	in := closing.SourcePrimaryInput{
		BasisType:         "GoodsIssue",
		BasisID:           id.New(),
		BasisNumber:       "РН-2026-00100",
		BasisDate:         now,
		BasisLabel:        "Расходная накладная",
		Posted:            true,
		VATMode:           vat.Included,
		SellerVATPayer:    fn != closing.FuncUPD2,
		PaymentDocRef:     "№ 145 от 19.04.2026",
		AdvanceInvoiceRef: "№ АСФ-77 от 19.04.2026",
		StateContractID:   "2626187000010000000000001",
		Currency: closing.CurrencySnapshot{
			ID: id.New(), Code: "RUB", OKVCode: "643", Name: "Российский рубль", DecimalPlaces: 2,
		},
		Seller: seller,
		Buyer: closing.PartySnapshot{
			ID: id.New(), Name: "ООО «Покупатель-Тест»", FullName: "Общество с ограниченной ответственностью «Покупатель-Тест»",
			LegalForm: "company", INN: "7801234568", KPP: "780101001",
			Address: "191025, г. Санкт-Петербург, Невский пр., д. 55", EDOParticipantID: "2BM-7801234568-780101001-0001",
		},
		Lines: []closing.SourcePrimaryLine{
			{
				SourceLineNo: 1, Kind: closing.SourceGoods, ItemID: id.New(), ItemCode: "OIL-5W30",
				ItemName: "Масло моторное синтетическое 5W-30 (длинное наименование кириллицей, упаковка 4 л)", Unit: "шт.",
				Quantity: types.Quantity(25000), Price: 488000, Amount: 1220000,
				VATRateID: &rate22, VATPercent: types.Quantity(220000), VATAmount: 220000, Total: 1220000,
			},
			{
				SourceLineNo: 2, Kind: closing.SourceWork, ItemID: id.New(), ItemCode: "SRV-01",
				ItemName: "Техническое обслуживание и замена масла", Unit: "н/ч",
				Quantity: types.Quantity(15000), Price: 220000, Amount: 330000,
				VATRateID: &rate10, VATPercent: types.Quantity(100000), VATAmount: 30000, Total: 330000,
			},
		},
	}
	if fn == closing.FuncUPD2 {
		in.VATMode = vat.None
		in.Lines[0].VATExempt, in.Lines[0].VATAmount = true, 0
		in.Lines[1].VATExempt, in.Lines[1].VATAmount = true, 0
	}
	snap, err := closing.BuildPrimary(id.New(), "СФ-2026-00100", now, fn, revNo, corrDate, reason, in, loc)
	require.NoError(t, err)
	return snap
}

func TestValidateXML_XSD_UPD503_AllVariants(t *testing.T) {
	t.Parallel()
	loc := msk(t)
	now := time.Date(2026, 4, 20, 11, 0, 0, 0, loc)
	company := closing.PartySnapshot{
		ID: id.New(), Name: "ООО «Метапус»", FullName: "Общество с ограниченной ответственностью «Метапус»",
		LegalForm: "company", INN: "7701234567", KPP: "770101001", OGRN: "1157746000001",
		Address: "125009, г. Москва, ул. Тверская, д. 10", Director: "Иванов Иван Иванович",
		EDOParticipantID: "2BM-7701234567-770101001-0001",
	}
	soleTrader := closing.PartySnapshot{
		ID: id.New(), Name: "ИП Смирнов Пётр Николаевич", FullName: "ИП Смирнов Пётр Николаевич",
		LegalForm: "sole_trader", INN: "770123456789", OGRN: "321774600012345", OGRNIPDate: "12.02.2021",
		Address: "119019, г. Москва, ул. Арбат, д. 5", Director: "Смирнов Пётр Николаевич",
		EDOParticipantID: "2BM-770123456789-0001",
	}

	tests := []struct {
		name   string
		fn     closing.DocFunction
		revNo  int
		seller closing.PartySnapshot
	}{
		{name: "SF company rev0", fn: closing.FuncSF, revNo: 0, seller: company},
		{name: "UPD1 company rev0", fn: closing.FuncUPD1, revNo: 0, seller: company},
		{name: "UPD1 company rev1 correction", fn: closing.FuncUPD1, revNo: 1, seller: company},
		{name: "UPD2 sole trader no VAT", fn: closing.FuncUPD2, revNo: 0, seller: soleTrader},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := samplePrimarySnapshot(t, tt.fn, tt.revNo, tt.seller)
			require.Empty(t, closing.ValidatePrimaryRequisites(snap))
			art, err := closing.BuildUPDXML(snap, now, loc)
			require.NoError(t, err)
			require.NoError(t, edo.ValidateXML(t.Context(), closing.FormatUPD503, art.Bytes, true))
		})
	}
}

func TestValidateXML_XSD_UKD502_AllVariants(t *testing.T) {
	t.Parallel()
	loc := msk(t)
	now := time.Date(2026, 6, 15, 16, 0, 0, 0, loc)
	rate22 := id.New()

	tests := []struct {
		name  string
		fn    closing.DocFunction
		revNo int
	}{
		{name: "KSF rev0", fn: closing.FuncKSF, revNo: 0},
		{name: "UKD1 rev0", fn: closing.FuncUKD1, revNo: 0},
		{name: "UKD1 rev1", fn: closing.FuncUKD1, revNo: 1},
		{name: "UKD2 rev0", fn: closing.FuncUKD2, revNo: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var corrDate *time.Time
			reason := ""
			if tt.revNo > 0 {
				d := now.AddDate(0, 0, 1)
				corrDate = &d
				reason = "Исправление реквизитов"
			}
			in := closing.SourceCorrectionInput{
				BasisType:      "SalesCorrection",
				BasisID:        id.New(),
				BasisNumber:    "КР-2026-00010",
				BasisDate:      now,
				BasisLabel:     "Корректировка реализации",
				Posted:         true,
				VATMode:        vat.Included,
				SellerVATPayer: tt.fn != closing.FuncUKD2,
				Currency:       closing.CurrencySnapshot{ID: id.New(), Code: "RUB", OKVCode: "643", Name: "Российский рубль", DecimalPlaces: 2},
				Seller: closing.PartySnapshot{
					ID: id.New(), Name: "ООО «Метапус»", FullName: "ООО «Метапус»", LegalForm: "company",
					INN: "7701234567", KPP: "770101001", Address: "г. Москва, ул. Тверская, д. 10", Director: "Иванов И.И.",
					EDOParticipantID: "2BM-7701234567-770101001-0001",
				},
				Buyer: closing.PartySnapshot{
					ID: id.New(), Name: "ООО «Покупатель»", FullName: "ООО «Покупатель»", LegalForm: "company",
					INN: "7801234568", KPP: "780101001", Address: "г. Санкт-Петербург, Невский пр., д. 55",
					EDOParticipantID: "2BM-7801234568-780101001-0001",
				},
				Original: closing.OriginalInvoiceRef{ID: id.New(), Number: "СФ-2026-00100", Date: "20.04.2026"},
				Lines: []closing.SourceCorrectionLine{
					{
						OriginalLineNo: 1, Kind: closing.SourceGoods, ItemID: id.New(), ItemName: "Масло 5W-30", Unit: "шт.",
						OldQuantity: types.Quantity(30000), NewQuantity: types.Quantity(20000),
						OldPrice: 122000, NewPrice: 122000, OldAmount: 366000, NewAmount: 244000,
						OldVATRateID: &rate22, OldVATPercent: types.Quantity(220000), OldVATAmount: 66000, OldTotal: 366000,
						NewVATRateID: &rate22, NewVATPercent: types.Quantity(220000), NewVATAmount: 44000, NewTotal: 244000,
					},
					{
						OriginalLineNo: 2, Kind: closing.SourceGoods, ItemID: id.New(), ItemName: "Фильтр масляный", Unit: "шт.",
						OldQuantity: types.Quantity(10000), NewQuantity: types.Quantity(10000),
						OldPrice: 122000, NewPrice: 183000, OldAmount: 122000, NewAmount: 183000,
						OldVATRateID: &rate22, OldVATPercent: types.Quantity(220000), OldVATAmount: 22000, OldTotal: 122000,
						NewVATRateID: &rate22, NewVATPercent: types.Quantity(220000), NewVATAmount: 33000, NewTotal: 183000,
					},
				},
			}
			if tt.fn == closing.FuncUKD2 {
				in.VATMode = vat.None
				for i := range in.Lines {
					in.Lines[i].OldVATExempt, in.Lines[i].OldVATAmount = true, 0
					in.Lines[i].NewVATExempt, in.Lines[i].NewVATAmount = true, 0
				}
			}
			snap, err := closing.BuildCorrection(id.New(), "КСФ-2026-00010", now, tt.fn, tt.revNo, corrDate, reason, in, loc)
			require.NoError(t, err)
			require.Empty(t, closing.ValidateCorrectionRequisites(snap))
			art, err := closing.BuildUKDXML(snap, now, loc)
			require.NoError(t, err)
			require.NoError(t, edo.ValidateXML(t.Context(), closing.FormatUKD502, art.Bytes, true))
		})
	}
}

func TestValidateXML_RejectsTamperedPayload(t *testing.T) {
	t.Parallel()
	loc := msk(t)
	now := time.Date(2026, 4, 20, 11, 0, 0, 0, loc)
	snap := samplePrimarySnapshot(t, closing.FuncUPD1, 0, closing.PartySnapshot{
		ID: id.New(), Name: "ООО «А»", FullName: "ООО «А»", LegalForm: "company",
		INN: "7701234567", KPP: "770101001", Address: "Москва", Director: "Иванов И.И.",
	})
	art, err := closing.BuildUPDXML(snap, now, loc)
	require.NoError(t, err)
	tampered := bytes.Replace(art.Bytes, []byte(`15500.00`), []byte(`99999.00`), 1)
	require.Error(t, edo.ValidateXML(t.Context(), closing.FormatUPD503, tampered, true))
}

func TestEmulator_LifecycleIdempotencyAndTimeoutRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("normal send and idempotent retry", func(t *testing.T) {
		em := edo.DefaultEmulator("test-normal")
		em.Reset()
		msgID := id.New()
		req := closing.SendRequest{
			ClientMessageID: msgID, DocKind: closing.KindTaxInvoice, DocFunction: closing.FuncUPD1,
			SenderEDOID: "2BM-sender", RecipientEDOID: "2BM-buyer", XMLFileName: "ON_NSCHFDOPPR_test.xml",
			XMLBytes: []byte("<xml/>"), SigningMode: closing.SignStagingTestSign,
		}
		res1, err := em.Send(ctx, req)
		require.NoError(t, err)
		require.Equal(t, closing.EDOSent, res1.State)
		require.Equal(t, 1, em.SendCount(msgID))

		// Second Send with the same ClientMessageID returns the exact same operator message without creating a duplicate record.
		res2, err := em.Send(ctx, req)
		require.NoError(t, err)
		require.Equal(t, res1.OperatorMessageID, res2.OperatorMessageID)
		require.Equal(t, res1.OperatorEntityID, res2.OperatorEntityID)
		require.Equal(t, 2, em.SendCount(msgID))

		em.PushStatus(msgID, closing.EDODelivered, "ev-1", "Доставлено", "")
		em.PushStatus(msgID, closing.EDOAccepted, "ev-2", "Подписано", "")
		st, err := em.CheckStatus(ctx, closing.StatusRequest{ClientMessageID: msgID, OperatorMessageID: res1.OperatorMessageID})
		require.NoError(t, err)
		require.Equal(t, closing.EDOAccepted, st.State)
		require.Len(t, st.Events, 3)
	})

	t.Run("timeout with lost response recovers via reconcile without resending", func(t *testing.T) {
		em := edo.DefaultEmulator("test-timeout-lost")
		em.Reset()
		msgID := id.New()
		em.SetFault(edo.FaultTimeoutLost)
		res, err := em.Send(ctx, closing.SendRequest{
			ClientMessageID: msgID, DocKind: closing.KindTaxInvoice, DocFunction: closing.FuncUPD1,
			SenderEDOID: "2BM-sender", RecipientEDOID: "2BM-buyer", XMLFileName: "doc.xml",
			XMLBytes: []byte("<xml/>"), SigningMode: closing.SignStagingTestSign,
		})
		require.NoError(t, err)
		require.Equal(t, closing.EDOUnknown, res.State)

		rec, err := em.Reconcile(ctx, closing.StatusRequest{ClientMessageID: msgID})
		require.NoError(t, err)
		require.True(t, rec.Found)
		require.Equal(t, closing.EDOSent, rec.State)
		require.NotEmpty(t, rec.OperatorMessageID)
		require.Equal(t, 1, em.SendCount(msgID))
	})

	t.Run("timeout where operator never received message allows retry", func(t *testing.T) {
		em := edo.DefaultEmulator("test-timeout-absent")
		em.Reset()
		msgID := id.New()
		em.SetFault(edo.FaultTimeoutAbsent)
		res, err := em.Send(ctx, closing.SendRequest{
			ClientMessageID: msgID, DocKind: closing.KindTaxInvoice, DocFunction: closing.FuncUPD1,
			SenderEDOID: "2BM-sender", RecipientEDOID: "2BM-buyer", XMLFileName: "doc.xml",
			XMLBytes: []byte("<xml/>"), SigningMode: closing.SignStagingTestSign,
		})
		require.NoError(t, err)
		require.Equal(t, closing.EDOUnknown, res.State)

		rec, err := em.Reconcile(ctx, closing.StatusRequest{ClientMessageID: msgID})
		require.NoError(t, err)
		require.False(t, rec.Found)
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDiadocStagingClient_HTTPContract(t *testing.T) {
	var seenPaths []string
	edo.SetTestTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "diadoc-api-staging.kontur.ru", req.URL.Host, "must only call staging host")
		seenPaths = append(seenPaths, req.Method+" "+req.URL.Path)
		switch req.URL.Path {
		case "/V3/Authenticate":
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("staging-token-123")), Header: http.Header{}}, nil
		case "/V3/PostMessage":
			require.Contains(t, req.Header.Get("Authorization"), "ddauth_token=staging-token-123")
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"MessageId":"msg-diadoc-01","Entities":[{"EntityId":"ent-diadoc-01","AttachmentType":"UniversalTransferDocument"}]}`)),
				Header:     http.Header{"Content-Type": {"application/json"}},
			}, nil
		case "/V3/GetDocuments":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"Documents":[{"MessageId":"msg-diadoc-01","EntityId":"ent-diadoc-01","DocflowStatus":{"PrimaryStatus":{"Severity":"Success","StatusText":"Документооборот завершен"}}}]}`)),
				Header:     http.Header{"Content-Type": {"application/json"}},
			}, nil
		case "/V6/GetMessage":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"MessageId":"msg-diadoc-01","Entities":[{"EntityId":"ent-diadoc-01","DocumentInfo":{"DocflowStatus":{"PrimaryStatus":{"Severity":"Success","StatusText":"Документооборот завершен"}}}}]}`)),
				Header:     http.Header{"Content-Type": {"application/json"}},
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("not found")), Header: http.Header{}}, nil
		}
	}))
	t.Cleanup(func() { edo.SetTestTransport(nil) })

	client := edo.NewDiadocStaging("api-key-test", "test-login", "test-pass", "box-01")
	msgID := id.New()
	sendRes, err := client.Send(context.Background(), closing.SendRequest{
		ClientMessageID: msgID, DocKind: closing.KindTaxInvoice, DocFunction: closing.FuncUPD1,
		SenderEDOID: "2BM-sender", RecipientEDOID: "2BM-buyer", XMLFileName: "ON_NSCHFDOPPR_test.xml",
		XMLBytes: []byte("<Файл/>"), SigningMode: closing.SignStagingTestSign,
	})
	require.NoError(t, err)
	require.Equal(t, closing.EDOSent, sendRes.State)
	require.Equal(t, "msg-diadoc-01", sendRes.OperatorMessageID)
	require.Equal(t, "ent-diadoc-01", sendRes.OperatorEntityID)

	rec, err := client.Reconcile(context.Background(), closing.StatusRequest{ClientMessageID: msgID})
	require.NoError(t, err)
	require.True(t, rec.Found)
	require.Equal(t, closing.EDOAccepted, rec.State)

	st, err := client.CheckStatus(context.Background(), closing.StatusRequest{
		ClientMessageID: msgID, OperatorMessageID: "msg-diadoc-01", OperatorEntityID: "ent-diadoc-01",
	})
	require.NoError(t, err)
	require.True(t, st.Found)
	require.Equal(t, closing.EDOAccepted, st.State)
	require.Contains(t, seenPaths, "POST /V3/Authenticate")
	require.Contains(t, seenPaths, "POST /V3/PostMessage")
	require.Contains(t, seenPaths, "GET /V3/GetDocuments")
	require.Contains(t, seenPaths, "GET /V6/GetMessage")
}
