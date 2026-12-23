package v1

import (
	"context"
	"fmt"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestOptionDeclarationRejectsMisuse(t *testing.T) {
	a := options.NewOption("a", "A")
	b := options.NewOption("b", "B", options.DependsOn(a))
	register := func(r *FactoryRegistry, opt *options.Option) {
		RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) { DeclareOption(r, opt) })
	}
	for _, layer := range []LayerKind{0, LayerPlatform, LayerExtensions} {
		t.Run(fmt.Sprint(layer), func(t *testing.T) {
			require.PanicsWithValue(t, fmt.Sprintf(`option "a": invalid registration layer %d`, layer), func() {
				RegisterInLayer(NewFactoryRegistry(), RegistrationLayer{Kind: layer}, func(r *FactoryRegistry) {
					DeclareOption(r, a)
				})
			})
		})
	}
	require.PanicsWithValue(t, `option "a": nil registry`, func() { DeclareOption(nil, a) })
	require.PanicsWithValue(t, "option <nil>: nil descriptor", func() { register(NewFactoryRegistry(), nil) })
	require.PanicsWithValue(t, `option "": use NewOption to create a descriptor`, func() { register(NewFactoryRegistry(), &options.Option{}) })

	reg := NewFactoryRegistry()
	const dependencyError = `option "b": dependency "a" must be declared in an eligible layer with the same descriptor`
	require.PanicsWithValue(t, dependencyError, func() { register(reg, b) })
	register(reg, a)
	otherA := options.NewOption("a", "Другая A")
	for _, opt := range []*options.Option{a, otherA} {
		require.PanicsWithValue(t, `option "a": duplicate declaration`, func() { register(reg, opt) })
	}
	require.PanicsWithValue(t, dependencyError, func() { register(reg, options.NewOption("b", "B", options.DependsOn(otherA))) })
	require.PanicsWithValue(t, `option "b": dependency "a" is disabled by default`, func() {
		register(reg, options.NewOption("b", "B", options.DependsOn(a), options.EnabledByDefault()))
	})

	RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn}, func(r *FactoryRegistry) { DeclareOption(r, b) })
	require.PanicsWithValue(t, `option "c": dependency "b" must be declared in an eligible layer with the same descriptor`, func() {
		register(reg, options.NewOption("c", "C", options.DependsOn(b)))
	})
	declared := reg.DeclaredOptions()
	require.Equal(t, []options.Declared{{Option: a, Layer: options.LayerBase}, {Option: b, Layer: options.LayerAddOn}}, declared)
	declared[0] = options.Declared{}
	require.Same(t, a, reg.DeclaredOptions()[0].Option)
	ResolvePoints(reg)
	require.PanicsWithValue(t, `option "c": registry is closed for option declarations`, func() {
		register(reg, options.NewOption("c", "C"))
	})
}

type optionDocumentWrapper struct {
	*AutoDocument[autoWaybill, *autoWaybill]
}

func TestEntityOptionMustBeDeclared(t *testing.T) {
	reg := NewFactoryRegistry()
	opt := options.NewOption("optional", "Опция")
	other := options.NewOption(opt.Key(), "Другая опция")
	presentation := metadata.Presentation{Singular: "Объект"}
	catalog := Catalog[autoProbe](presentation)
	document := optionDocumentWrapper{Document[autoWaybill](presentation)}
	require.PanicsWithValue(t, `entity "auto_probe": option <nil>`, func() { catalog.Option(nil) })
	require.PanicsWithValue(t, `entity "auto_waybill": option <nil>`, func() { document.Option(nil) })
	catalog.Option(opt)
	document.Option(opt)
	require.PanicsWithValue(t, `entity "auto_probe": option "optional" is already set; cannot set "optional"`, func() { catalog.Option(other) })
	require.PanicsWithValue(t, `entity "auto_waybill": option "optional" is already set; cannot set "optional"`, func() { document.Option(other) })

	for _, fixture := range []struct {
		key      string
		register func()
	}{
		{"auto_probe", func() { reg.RegisterCatalog(catalog) }},
		{"auto_waybill", func() { reg.RegisterDocument(document) }},
	} {
		require.PanicsWithValue(t, fmt.Sprintf(`entity %q: option "optional" must be declared with the same descriptor`, fixture.key), fixture.register)
	}
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) { DeclareOption(r, opt) })
	require.PanicsWithValue(t, `entity "auto_probe": option "optional" must be declared with the same descriptor`, func() {
		reg.RegisterCatalog(Catalog[autoProbe](presentation).Option(other))
	})
	require.PanicsWithValue(t, `entity "auto_waybill": option "optional" must be declared with the same descriptor`, func() {
		reg.RegisterDocument(optionDocumentWrapper{Document[autoWaybill](presentation).Option(other)})
	})

	reg.RegisterCatalog(catalog)
	reg.RegisterDocument(document)
	reg.RegisterDocument(Document[autoReceipt](presentation))
	reg.RegisterBasis(Basis("Путевой лист", func(context.Context, *autoReceipt, *autoWaybill) error { return nil }))
	reg.ResolveMetadata()
	require.PanicsWithValue(t, `entity "auto_probe": cannot set option "optional" after registration`, func() { catalog.Option(opt) })
	require.PanicsWithValue(t, `entity "auto_waybill": cannot set option "optional" after registration`, func() { document.Option(opt) })
	plain := NewFactoryRegistry()
	unboundOption := Document[autoWaybill](presentation)
	plain.RegisterDocument(unboundOption)
	require.PanicsWithValue(t, `entity "auto_waybill": cannot set option "optional" after registration`, func() { unboundOption.Option(opt) })

	group := gin.New().Group("/api/v1")
	meta := BuildReadRegistry(reg)
	registerCatalogRoutes(group, RouterConfig{}, reg, meta, nil)
	registerDocumentRoutes(group, RouterConfig{}, reg, meta, nil)
	catalogMeta, ok := meta.Get(catalog.EntityName())
	require.True(t, ok)
	docMeta, ok := meta.Get(document.EntityName())
	require.True(t, ok)
	require.Equal(t, opt.Key(), catalogMeta.Option)
	require.Equal(t, opt.Key(), docMeta.Option)
	sourceMeta, ok := meta.Get(autoReceipt{}.EntityDefinition().Name)
	require.True(t, ok)
	basis := sourceMeta.CreateBasedOn
	require.Len(t, basis, 1)
	require.Equal(t, opt.Key(), basis[0].Option)
	require.Equal(t, document.EntityDefinition().Key, basis[0].Target)
}
