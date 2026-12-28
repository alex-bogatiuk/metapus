package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestTradeKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Trade()
	require.Equal(t, "20.18.0", cfg.APIVersion())
	require.Equal(t, "12.5.0", cfg.(configuration.Versioned).Version())
	sdktest.Check(t, cfg)
}

// A line's VAT rate is its item's: a form that keeps it for another item
// taxes the line by the rate of the old one. Not parallel: composing writes to
// the registers' package variables.
func TestVATRateOfALineFollowsItsItem(t *testing.T) {
	var checked []string
	for _, def := range sdktest.BuildReadRegistry(sdktest.Compose(content.Trade())).List() {
		for _, part := range def.TableParts {
			refs := map[string]metadata.FieldDef{}
			for _, column := range part.Columns {
				refs[column.ReferenceType] = column
			}
			item, rate := refs["item"], refs["vat_rate"]
			if item.Name == "" || rate.Name == "" {
				continue
			}
			checked = append(checked, def.Key)
			require.Contains(t, rate.ClearOn, item.Name, "%s.%s: добавьте ставке clearOn:%s", def.Key, part.Name, item.Name)
		}
	}
	require.Subset(t, checked, []string{"customer_order", "goods_issue", "goods_receipt"})
}
