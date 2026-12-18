package content

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/document_repo"
)

// Unwired reads are forbidden by these fixtures and fail on invocation.
type settlementReaderStub struct {
	settlement_parties.Reader
	defaults func() []id.ID
	contract func(id.ID) *settlement_parties.Contract
}

func (r settlementReaderStub) DefaultOrganizations(context.Context) ([]id.ID, error) {
	return r.defaults(), nil
}

func (r settlementReaderStub) ActiveContract(_ context.Context, contract id.ID) (*settlement_parties.Contract, error) {
	return r.contract(contract), nil
}

type missingGoodsIssueRepo struct {
	*document_repo.BaseDocumentRepo[*goods_issue.GoodsIssue]
}

func (missingGoodsIssueRepo) GetByID(_ context.Context, document id.ID) (*goods_issue.GoodsIssue, error) {
	return nil, apperror.NewNotFound(goods_issue.Definition.Key, document)
}

func TestSettlementBeforeCreateRejectsZeroReferencesBeforeReading(t *testing.T) {
	configuration.Compose(Trade())
	tests := []struct {
		name string
		give goods_issue.GoodsIssue
		want string
	}{
		{name: "zero contract without an organization", give: goods_issue.GoodsIssue{ContractID: new(id.Nil())}, want: "contract_id"},
		{name: "zero payer without an organization", give: goods_issue.GoodsIssue{PayerID: new(id.Nil())}, want: "payer_id"},
	}
	svc := domain.NewBaseDocumentService(domain.BaseDocumentServiceConfig[*goods_issue.GoodsIssue]{})
	configureSettlementHooks(svc, settlementReaderStub{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := tt.give
			doc.Document = entity.NewDocument()
			err := svc.GetHooks().RunBeforeCreate(t.Context(), &doc)
			require.Equal(t, 400, apperror.GetHTTPStatus(err))
			appErr, ok := apperror.AsAppError(err)
			require.True(t, ok)
			require.Equal(t, tt.want, appErr.Details["field"])
			require.Nil(t, doc.OrganizationID)
		})
	}
}

func TestSettlementBeforeCreateReadsTheDefaultOrganizationOnce(t *testing.T) {
	configuration.Compose(Trade())
	organization, customer, contractID := id.New(), id.New(), id.New()
	var reads []string
	reader := settlementReaderStub{
		defaults: func() []id.ID {
			reads = append(reads, "default organization")
			return []id.ID{organization}
		},
		contract: func(contract id.ID) *settlement_parties.Contract {
			reads = append(reads, "contract")
			require.Equal(t, contractID, contract)
			return &settlement_parties.Contract{CounterpartyID: customer, Kind: settlement_parties.Sale}
		},
	}
	svc := domain.NewBaseDocumentService(domain.BaseDocumentServiceConfig[*goods_issue.GoodsIssue]{
		Repo: missingGoodsIssueRepo{},
	})
	configureSettlementHooks(svc, reader)
	doc := &goods_issue.GoodsIssue{Document: entity.NewDocument(), CustomerID: customer, ContractID: &contractID}

	require.NoError(t, svc.GetHooks().RunBeforeCreate(t.Context(), doc))
	require.Equal(t, []string{"default organization", "contract"}, reads)
	require.Equal(t, &organization, doc.OrganizationID)
}
