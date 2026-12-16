package configuration_test

import (
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type sourcePair struct {
	entity.Catalog
	Target entity.TypedRef `json:"target" db:"target" meta:"refs:pair_target"`
}
type targetPair struct{ entity.Catalog }

func (sourcePair) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "pair_source", Name: "PairSource", Route: "pair-sources", Table: "cat_pair_sources"}
}
func (targetPair) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "pair_target", Name: "PairTarget", Route: "pair-targets", Table: "cat_pair_targets"}
}
func TestTypedRefDeclaration(t *testing.T) {
	type badMovement struct {
		entity.MovementBase
		Category string          `db:"category" json:"category" register:"dimension"`
		Target   entity.TypedRef `db:"target" json:"target" register:"resource" meta:"refs:pair_target"`
	}
	type badRecord struct {
		information.RecordBase
		Target entity.TypedRef `db:"target" register:"dimension" meta:"refs:pair_target"`
		Label  string          `db:"label" register:"resource"`
	}
	_, err := accumulation.NewSchema(accumulation.Definition{Key: "pairs", Table: "reg_pairs", Label: "Pairs", Kind: accumulation.Balances}, reflect.TypeFor[badMovement]())
	require.ErrorContains(t, err, "resource Target has type")
	_, err = information.NewSchema(information.Definition{Key: "pairs", Table: "reg_pairs", Label: "Pairs", Periodicity: information.Day, Mode: information.Recorder}, reflect.TypeFor[badRecord]())
	require.ErrorContains(t, err, "field Target has type")
	for _, first := range []bool{false, true} {
		factories := configuration.Compose(none.New(), func(r *v1.FactoryRegistry) {
			target := v1.Catalog[targetPair](metadata.Presentation{})
			if first {
				r.RegisterCatalog(target)
			}
			r.RegisterCatalog(v1.Catalog[sourcePair](metadata.Presentation{}))
			if !first {
				r.RegisterCatalog(target)
			}
		})
		d, ok := v1.BuildReadRegistry(factories).Get("PairSource")
		require.True(t, ok)
		require.Equal(t, []string{"PairTarget"}, d.Fields[len(d.Fields)-1].AllowedRefTypes)
	}
	require.Panics(t, func() {
		configuration.Compose(none.New(), func(r *v1.FactoryRegistry) { r.RegisterCatalog(v1.Catalog[sourcePair](metadata.Presentation{})) })
	})
}
