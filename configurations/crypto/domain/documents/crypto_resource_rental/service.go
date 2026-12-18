package crypto_resource_rental

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/tx"
)

type Service struct {
	*domain.BaseDocumentService[*CryptoResourceRental]
}

func NewService(repo Repository, engine *posting.Engine, num numerator.Generator, txm tx.Manager) *Service {
	return &Service{BaseDocumentService: domain.NewBaseDocumentService(domain.BaseDocumentServiceConfig[*CryptoResourceRental]{
		Repo: repo, PostingEngine: engine, Numerator: num, TxManager: txm,
		Definition: &Definition,
	})}
}

func (s *Service) Hooks() *domain.HookRegistry[*CryptoResourceRental] { return s.GetHooks() }
