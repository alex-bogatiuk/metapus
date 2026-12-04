package settlement_parties

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestOrganizationDimensions(t *testing.T) {
	organization := id.New()
	tests := []struct {
		name string
		give *id.ID
		want map[string]string
	}{
		{name: "missing organization", want: map[string]string{}},
		{name: "zero organization", give: new(id.Nil()), want: map[string]string{}},
		{name: "known organization", give: &organization, want: map[string]string{"organization": organization.String()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, OrganizationDimensions(tt.give))
		})
	}
}

// unreadable fails the test on any storage read through the embedded nil Reader.
type unreadable struct{ Reader }

func TestCheckContractRejectsZeroContractWithoutReading(t *testing.T) {
	err := CheckContract(t.Context(), unreadable{}, Parties{ContractID: new(id.Nil())})
	require.Equal(t, 400, apperror.GetHTTPStatus(err))
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok)
	require.Equal(t, "contract_id", appErr.Details["field"])
}
