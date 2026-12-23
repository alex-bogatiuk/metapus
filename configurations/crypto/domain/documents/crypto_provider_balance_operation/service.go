package crypto_provider_balance_operation

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tx"
)

type Service struct {
	*domain.BaseDocumentService[*CryptoProviderBalanceOperation]
}

func NewService(repo Repository, engine *posting.Engine, num numerator.Generator, txm tx.Manager) *Service {
	return &Service{BaseDocumentService: domain.NewBaseDocumentService(domain.BaseDocumentServiceConfig[*CryptoProviderBalanceOperation]{
		Repo: repo, PostingEngine: engine, Numerator: num, TxManager: txm,
		Definition: &Definition,
	})}
}

func (s *Service) Hooks() *domain.HookRegistry[*CryptoProviderBalanceOperation] { return s.GetHooks() }

// This service is the read facade. Financial mutations belong exclusively to
// the application workflow; generic deletion must never unpost the ledger.
func workflowRequired() error {
	return apperror.NewForbidden("use the audited provider balance workflow")
}
func (*Service) Create(context.Context, *CryptoProviderBalanceOperation) error {
	return workflowRequired()
}
func (*Service) Update(context.Context, *CryptoProviderBalanceOperation) error {
	return workflowRequired()
}
func (*Service) Delete(context.Context, id.ID) error                { return workflowRequired() }
func (*Service) SetDeletionMark(context.Context, id.ID, bool) error { return workflowRequired() }
func (*Service) Post(context.Context, id.ID) error                  { return workflowRequired() }
func (*Service) Unpost(context.Context, id.ID) error                { return workflowRequired() }
func (*Service) CreateAndPost(context.Context, *CryptoProviderBalanceOperation) error {
	return workflowRequired()
}
func (*Service) UpdateAndRepost(context.Context, *CryptoProviderBalanceOperation) error {
	return workflowRequired()
}
