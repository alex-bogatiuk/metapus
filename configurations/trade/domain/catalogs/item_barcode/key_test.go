package item_barcode_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_barcode"
)

func TestCodesOfOneNumberHaveOneKey(t *testing.T) {
	t.Parallel()
	for name, codes := range map[string][]string{
		"spaces and separators": {"4006381333931", " 4006381333931 ", "4 006381 333931", "4006381333931\r\n", "\u00a04006381333931", "\x1d4006381333931"},
		"a UPC-A read as EAN":   {"036000291452", "0036000291452", "00036000291452"},
		"letters in any case":   {"ab-12x", "AB-12X"},
	} {
		for _, code := range codes {
			require.Equal(t, item_barcode.Key(codes[0]), item_barcode.Key(code), "%s: %q", name, code)
		}
	}
	// Zeros in front of a number of one's own are part of it.
	require.NotEqual(t, item_barcode.Key("00123"), item_barcode.Key("123"))
	require.NotEqual(t, item_barcode.Key("4006381333931"), item_barcode.Key("4006381333932"))
}

func TestFormatFollowsLengthAndCheckDigit(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]item_barcode.Format{
		"4006381333931":  item_barcode.EAN13,
		"4006381333932":  item_barcode.WrongCheck,
		"036000291452":   item_barcode.UPCA,
		"036000291453":   item_barcode.WrongCheck,
		"73513537":       item_barcode.EAN8,
		"73513538":       item_barcode.Other, // a number of the shop's own
		"10614141000415": item_barcode.GTIN14,
		"10614141000416": item_barcode.WrongCheck,
		"IT-000001":      item_barcode.Other,
		"12345":          item_barcode.Other,
		"٤٠٠٦٣٨١٣٣٣٩٣١":  item_barcode.Other, // digits, but not those of a GTIN
		"":               item_barcode.Other,
	} {
		require.Equal(t, want, item_barcode.FormatOf(code), code)
	}
}
