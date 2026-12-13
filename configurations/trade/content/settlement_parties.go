package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/payments_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func configureSettlementHooks[T any, PT interface {
	registry.DocumentModel[T]
	settlement_parties.DefaultOrganizationDocument
}](service *domain.BaseHeaderDocumentService[PT], reader settlement_parties.Reader) {
	service.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error {
		parties := doc.SettlementParties()
		if err := settlement_parties.ValidateOptionalReferences(parties.PayerID, parties.ContractID); err != nil {
			return err
		}
		if doc.GetVersion() <= 1 && (parties.OrganizationID == nil || id.IsNil(*parties.OrganizationID)) {
			// PostAndSave also calls BeforeCreate for a stored document. A
			// draft that has never been updated still has version 1.
			_, err := service.Repo.GetByID(ctx, doc.GetID())
			if apperror.IsNotFound(err) {
				organization, err := settlement_parties.DefaultOrganization(ctx, reader)
				if err != nil {
					return err
				}
				doc.SetOrganizationID(*organization)
				return settlement_parties.CheckContract(ctx, reader, doc.SettlementParties())
			}
			if err != nil {
				return err
			}
		}
		return settlement_parties.Check(ctx, reader, parties)
	})
	service.GetHooks().OnBeforeUpdate(func(ctx context.Context, doc PT) error {
		return settlement_parties.Check(ctx, reader, doc.SettlementParties())
	})
}

type settlementPosting struct{}

func (settlementPosting) InstallPosting(engine *posting.Engine) []entity.MovementProvider {
	engine.ValidateInTransaction(func(ctx context.Context, doc posting.Postable) error {
		if d, ok := doc.(payments.Document); ok {
			return payments.Check(ctx, payments_repo.Reader{}, d)
		}
		if d, ok := doc.(settlement_parties.Document); ok {
			return settlement_parties.Check(ctx, settlement_parties_repo.Reader{}, d.SettlementParties())
		}
		return nil
	})
	return nil
}
