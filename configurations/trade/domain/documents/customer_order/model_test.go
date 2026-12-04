package customer_order

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestValidateSettlementReferences(t *testing.T) {
	tests := []struct {
		name string
		give CustomerOrder
		want string
	}{
		{name: "missing organization", want: "Укажите организацию"},
		{name: "zero organization", give: CustomerOrder{OrganizationID: new(id.Nil())}, want: "Укажите организацию"},
		{name: "zero contract", give: CustomerOrder{OrganizationID: new(id.New()), ContractID: new(id.Nil())}, want: "Укажите договор"},
		{name: "zero payer", give: CustomerOrder{OrganizationID: new(id.New()), PayerID: new(id.Nil())}, want: "Укажите плательщика"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := tt.give
			doc.Document = entity.NewDocument()
			err := doc.Validate(t.Context())
			require.ErrorContains(t, err, tt.want)
			require.Equal(t, 400, apperror.GetHTTPStatus(err))
		})
	}
}

func TestEffectivePayerID(t *testing.T) {
	customer, payer := id.New(), id.New()
	tests := []struct {
		name string
		give *id.ID
		want id.ID
	}{
		{name: "missing payer", want: customer},
		{name: "zero payer", give: new(id.Nil()), want: customer},
		{name: "separate payer", give: &payer, want: payer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := CustomerOrder{CustomerID: customer, PayerID: tt.give}
			require.Equal(t, tt.want, doc.EffectivePayerID())
		})
	}
}
