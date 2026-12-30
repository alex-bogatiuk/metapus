package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/container_opening"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/marking_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

func registerOpening(reg *registry.Registry) {
	reg.RegisterDocument(registry.Document[container_opening.ContainerOpening](registry.Presentation{
		Singular: "Вскрытие тары", Plural: "Вскрытия тары", NewLabel: "Вскрыть тару", Genitive: "вскрытие тары", GenitivePlural: "вскрытий тары",
		Description: "Отсканируйте код полной тары на складе. Проведение разрешает частичный расход масла и не меняет остаток.",
	}).Configure(func(s *domain.BaseDocumentService[*container_opening.ContainerOpening]) {
		s.GetHooks().On(domain.TransactionPost, func(ctx context.Context, d *container_opening.ContainerOpening) error {
			return marking_repo.Post(ctx, marking_repo.Document{ID: d.ID, Kind: d.GetDocumentType(), Key: container_opening.Definition.Key, Date: d.Date}, []marking.Line{d.Opening()})
		})
		s.GetHooks().On(domain.TransactionUnpost, func(ctx context.Context, d *container_opening.ContainerOpening) error {
			return marking_repo.Undo(ctx, marking_repo.Document{ID: d.ID, Kind: d.GetDocumentType()})
		})
	}))
}
