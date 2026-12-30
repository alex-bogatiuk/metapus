package closing_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestD01UPD(t *testing.T) {
	loc := mskLoc(t)
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, loc)
	const cis = "0104601234567893215AbC123456789"
	in := closing.SourcePrimaryInput{BasisType: "GoodsIssue", BasisID: id.New(), BasisNumber: "RN-1", BasisDate: now, BasisLabel: "Накладная", Posted: true, VATMode: vat.None, Currency: rubCurrency(), Seller: companySeller(), Buyer: companyBuyer(), Lines: []closing.SourcePrimaryLine{{
		SourceLineNo: 1, Kind: closing.SourceGoods, ItemID: id.New(), ItemName: "Масло", Unit: "л", OKEICode: "112", Quantity: qty(20, 0), Price: 100, Amount: 2000, Total: 2000, VATExempt: true, MarkingKind: "oil", MarkingCodes: []string{cis},
	}}}
	snap, err := closing.BuildPrimary(id.New(), "UPD-1", now, closing.FuncUPD2, 0, nil, "", in, loc)
	require.NoError(t, err)
	before, err := closing.SourceFingerprint(in)
	require.NoError(t, err)
	in.Lines[0].MarkingCodes[0] = "changed"
	after, err := closing.SourceFingerprint(in)
	require.NoError(t, err)
	require.NotEqual(t, before, after)
	file, err := closing.BuildUPDXML(snap, now, loc)
	require.NoError(t, err)
	require.Contains(t, file.FileID, "_0_1_0_0_0")
	require.NoError(t, closing.ValidateUPDXML(file.Bytes))
	lines := []closing.DeliveryLine{{Number: 1, OKEI: "112", Quantity: qty(20, 0), Codes: []string{cis}}}
	m, err := closing.MatchDelivery(file.Bytes, in.Seller.INN, in.Buyer.INN, lines)
	require.NoError(t, err)
	require.Equal(t, 1, m.Count)
	_, err = closing.MatchDelivery(append(file.Bytes, file.Bytes...), in.Seller.INN, in.Buyer.INN, lines)
	require.Error(t, err)
	lines[0].Quantity--
	_, err = closing.MatchDelivery(file.Bytes, in.Seller.INN, in.Buyer.INN, lines)
	require.Error(t, err)
	snap.Lines[0].MarkingCodes = []string{cis, cis}
	file, err = closing.BuildUPDXML(snap, now, loc)
	require.NoError(t, err)
	require.Error(t, closing.ValidateUPDXML(file.Bytes))
}
