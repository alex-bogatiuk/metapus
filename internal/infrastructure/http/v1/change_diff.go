package v1

import (
	"github.com/alex-bogatiuk/metapus/internal/application/objecthistory"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// changeDiff compares versions of T by the fields its metadata shows, those of
// the registration's add-ons included.
func changeDiff[T any](identity entity.Definition, kind metadata.EntityType, registration any) domain.ChangeDiff {
	def := metadata.Inspect(new(T), identity.Name, kind)
	metadata.MustBindParts(&def, identity)
	appendExtensionMetadata(&def, registration)
	return objecthistory.NewDiffer(def).Diff
}
