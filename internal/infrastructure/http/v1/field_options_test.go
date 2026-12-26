package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type optionItem struct {
	entity.Catalog
	Article string `db:"article" json:"article" meta:"option:details,preview:true"`
}

func (optionItem) EntityDefinition() entity.Definition { return autoProbeDefinition }

type optionReceipt struct {
	entity.Document
	Store    string               `db:"store" json:"store" meta:"option:details"`
	Items    []optionLine         `db:"-" json:"items"`
	Services []autoReceiptService `db:"-" json:"services"`
}
type optionLine struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	Lot    string `db:"lot_code" json:"lotCode" meta:"option:details"`
}

func (optionReceipt) EntityDefinition() entity.Definition { return autoReceiptDefinition }
func (*optionReceipt) GetDocumentType() string            { return autoReceiptDefinition.Name }

func TestFieldOptionRegistration(t *testing.T) {
	r := NewFactoryRegistry()
	RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
		r.RegisterCatalog(Catalog[optionItem](metadata.Presentation{}))
		r.RegisterDocument(Document[optionReceipt](metadata.Presentation{}))
	})
	require.PanicsWithValue(t, `auto_probe.article: option "details" is not declared in an eligible layer`, r.ResolveMetadata)
	RegisterInLayer(r, RegistrationLayer{Kind: LayerAddOn}, func(r *FactoryRegistry) { DeclareOption(r, options.NewOption("details", "Детали")) })
	require.PanicsWithValue(t, `auto_probe.article: option "details" is not declared in an eligible layer`, r.ResolveMetadata)
	type invalid struct {
		information.RecordBase
		Code  string `db:"code" json:"code" register:"dimension"`
		Label string `db:"label" json:"label" register:"resource" meta:"option:details"`
	}
	require.Panics(t, func() {
		information.New[invalid](information.Definition{Key: "invalid", Label: "Invalid", Table: "reg_invalid", Mode: information.Independent, Periodicity: information.NonPeriodic})
	})
}

type optionBasisDoc struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"refs:auto_probe,option:details"`
}

func (optionBasisDoc) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "opt_basis", Name: "OptBasis", Kind: entity.DocumentKind, Table: "doc_opt_basis", Route: "opt-basis"}
}
func (*optionBasisDoc) GetDocumentType() string { return "OptBasis" }

type optionRLSCatalog struct {
	entity.Catalog
	OrganizationID *id.ID `db:"organization_id" json:"organizationId" meta:"ref:auto_probe,option:details"`
}

func (optionRLSCatalog) EntityDefinition() entity.Definition {
	return entity.Definition{
		Key:           "opt_rls",
		Name:          "OptRLS",
		Kind:          entity.CatalogKind,
		Table:         "cat_opt_rls",
		Route:         "opt-rls",
		RLSDimensions: map[string]string{"organization": "organization_id"},
	}
}

type optionNonNullRefCatalog struct {
	entity.Catalog
	OwnerRefID id.ID `db:"owner_ref_id" json:"ownerRefId" meta:"ref:auto_probe,option:details"`
}

func (optionNonNullRefCatalog) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "opt_nonnull_ref", Name: "OptNonNullRef", Kind: entity.CatalogKind, Table: "cat_opt_nonnull_ref", Route: "opt-nonnull-ref"}
}

type optionNonNullPartDoc struct {
	entity.Document
	Items []optionNonNullPartLine `db:"-" json:"items"`
}
type optionNonNullPartLine struct {
	LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int   `db:"line_no" json:"lineNo"`
	ItemID id.ID `db:"item_id" json:"itemId" meta:"ref:auto_probe,option:details"`
}

func (optionNonNullPartDoc) EntityDefinition() entity.Definition {
	return entity.Definition{
		Key:   "opt_part_ref",
		Name:  "OptPartRef",
		Kind:  entity.DocumentKind,
		Table: "doc_opt_part_ref",
		Route: "opt-part-ref",
		Parts: []entity.Part{{Key: "items", Field: "items"}},
	}
}
func (*optionNonNullPartDoc) GetDocumentType() string { return "OptPartRef" }

type optionValidRefsCatalog struct {
	entity.Catalog
	RefID *id.ID          `db:"ref_id" json:"refId" meta:"ref:auto_probe,option:details"`
	Link  entity.TypedRef `db:"link" json:"link" meta:"refs:auto_probe,option:details"`
}

func (optionValidRefsCatalog) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "opt_valid_refs", Name: "OptValidRefs", Kind: entity.CatalogKind, Table: "cat_opt_valid_refs", Route: "opt-valid-refs"}
}

type ownedBin struct {
	entity.Catalog
	entity.Owned
}

func (ownedBin) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "owned_bin", Name: "OwnedBin", Kind: entity.CatalogKind, Table: "cat_owned_bins", Route: "owned-bins", Owner: "auto_probe"}
}

type ownedPickDoc struct {
	entity.Document
	StoreID id.ID             `db:"store_id" json:"storeId" meta:"ref:auto_probe"`
	OtherID id.ID             `db:"other_id" json:"otherId" meta:"ref:owned_bin"`
	Items   []ownedPickedLine `db:"-" json:"items"`
}
type ownedPickedLine struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo"`
	BinID  *id.ID `db:"bin_id" json:"binId" meta:"ref:owned_bin,ownedBy:storeId"`
}

func (ownedPickDoc) EntityDefinition() entity.Definition {
	return entity.Definition{Key: "owned_pick", Name: "OwnedPick", Kind: entity.DocumentKind, Table: "doc_owned_picks", Route: "owned-picks",
		Parts: []entity.Part{{Key: "items", Field: "items"}}}
}
func (*ownedPickDoc) GetDocumentType() string { return "OwnedPick" }

// A reference that follows an owner names a header field that refers to it.
func TestOwnerFieldGuards(t *testing.T) {
	t.Parallel()

	r := NewFactoryRegistry()
	RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
		DeclareOption(r, options.NewOption("details", "Детали"))
		r.RegisterCatalog(Catalog[optionItem](metadata.Presentation{Singular: "Проба"}))
		r.RegisterCatalog(Catalog[ownedBin](metadata.Presentation{Singular: "Ячейка"}))
		r.RegisterDocument(Document[ownedPickDoc](metadata.Presentation{Singular: "Отбор"}))
	})
	require.NotPanics(t, r.ResolveMetadata)
	def := describeEntity(r.documents[0].(ReadMetadataRegistration), metadata.TypeDocument, r)
	require.Equal(t, "storeId", def.TableParts[0].Columns[2].OwnerField)

	tests := []struct {
		name, ref, ownedBy, wantPanic string
	}{
		{"free catalog", "auto_probe", "storeId", `OwnedPick.items.binId: ownedBy "storeId" needs a reference to a subordinate catalog`},
		{"unknown header field", "owned_bin", "missing", `OwnedPick.items.binId: ownedBy "missing" is not a header field that refers to "auto_probe"`},
		{"header field of another catalog", "owned_bin", "otherId", `OwnedPick.items.binId: ownedBy "otherId" is not a header field that refers to "auto_probe"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wrong := def
			column := def.TableParts[0].Columns[2]
			column.ReferenceType, column.OwnerField = tt.ref, tt.ownedBy
			wrong.TableParts = []metadata.TablePartDef{{Name: "items", Columns: []metadata.FieldDef{column}}}
			require.PanicsWithValue(t, tt.wantPanic, func() { r.checkOwnerFields(wrong) })
		})
	}
}

func TestFieldOptionDeclarationGuards(t *testing.T) {
	t.Parallel()

	newBase := func() *FactoryRegistry {
		r := NewFactoryRegistry()
		RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
			DeclareOption(r, options.NewOption("details", "Детали"))
			r.RegisterCatalog(Catalog[optionItem](metadata.Presentation{Singular: "Проба"}))
		})
		return r
	}

	tests := []struct {
		name      string
		setup     func(r *FactoryRegistry)
		wantPanic string
	}{
		{
			name: "system header basis column",
			setup: func(r *FactoryRegistry) {
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterDocument(Document[optionBasisDoc](metadata.Presentation{Singular: "Основание"}))
				})
			},
			wantPanic: "opt_basis.basis: a field option cannot hide a system field",
		},
		{
			name: "entity RLS dimension column",
			setup: func(r *FactoryRegistry) {
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterCatalog(Catalog[optionRLSCatalog](metadata.Presentation{Singular: "RLS"}))
				})
			},
			wantPanic: "opt_rls.organizationId: a field option cannot hide an RLS dimension column",
		},
		{
			name: "non-nullable header reference",
			setup: func(r *FactoryRegistry) {
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterCatalog(Catalog[optionNonNullRefCatalog](metadata.Presentation{Singular: "Ссылка"}))
				})
			},
			wantPanic: "opt_nonnull_ref.ownerRefId: a field option on a reference requires a nullable field",
		},
		{
			name: "non-nullable table-part reference",
			setup: func(r *FactoryRegistry) {
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterDocument(Document[optionNonNullPartDoc](metadata.Presentation{Singular: "Строка"}))
				})
			},
			wantPanic: "opt_part_ref.itemId: a field option on a reference requires a nullable field",
		},
		{
			name: "accumulation currency dimension",
			setup: func(r *FactoryRegistry) {
				type curMove struct {
					entity.MovementBase
					CurrencyID id.ID            `db:"currency_id" json:"currencyId" register:"dimension" meta:"label:Валюта,ref:currency,option:details"`
					Amount     types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=currency_id" meta:"label:Сумма"`
				}
				reg := accumulation.New[curMove](accumulation.Definition{
					Key: "opt_cur_acc", Label: "Валюты", Kind: accumulation.Balances, Table: "reg_opt_cur_acc",
				})
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterAccumulation(reg)
				})
			},
			wantPanic: "opt_cur_acc.currencyId: a field option cannot hide an amount currency dimension",
		},
		{
			name: "accumulation RLS dimension",
			setup: func(r *FactoryRegistry) {
				type rlsMove struct {
					entity.MovementBase
					OrganizationID id.ID          `db:"organization_id" json:"organizationId" register:"dimension" meta:"label:Орг,ref:organization,option:details"`
					Qty            types.Quantity `db:"qty" json:"qty" register:"resource" meta:"label:Кол-во"`
				}
				reg := accumulation.New[rlsMove](accumulation.Definition{
					Key: "opt_rls_acc", Label: "RLS", Kind: accumulation.Balances, Table: "reg_opt_rls_acc",
					RLSDimensions: map[string]string{"organization": "organization_id"},
				})
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterAccumulation(reg)
				})
			},
			wantPanic: "opt_rls_acc.organizationId: a field option cannot hide an RLS dimension",
		},
		{
			name: "accumulation register of an undeclared option",
			setup: func(r *FactoryRegistry) {
				type move struct {
					entity.MovementBase
					ProbeID id.ID          `db:"probe_id" json:"probeId" register:"dimension" meta:"label:Проба,ref:auto_probe"`
					Qty     types.Quantity `db:"qty" json:"qty" register:"resource" meta:"label:Кол-во"`
				}
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterAccumulation(accumulation.New[move](accumulation.Definition{
						Key: "opt_whole_acc", Label: "Целиком", Kind: accumulation.Balances, Table: "reg_opt_whole_acc", Option: "missing",
					}))
				})
			},
			wantPanic: `opt_whole_acc.option: option "missing" is not declared in an eligible layer`,
		},
		{
			name: "information currency dimension",
			setup: func(r *FactoryRegistry) {
				type curInfo struct {
					information.RecordBase
					CurrencyID id.ID            `db:"currency_id" json:"currencyId" register:"dimension" meta:"label:Валюта,ref:currency,option:details"`
					Amount     types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=currency_id" meta:"label:Сумма"`
				}
				reg := information.New[curInfo](information.Definition{
					Key: "opt_cur_info", Label: "Валюты РС", Table: "reg_opt_cur_info",
					Mode: information.Independent, Periodicity: information.NonPeriodic,
				})
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterInformation(reg)
				})
			},
			wantPanic: "opt_cur_info.currencyId: a field option cannot hide an amount currency dimension",
		},
		{
			name: "nullable reference and typed ref allowed",
			setup: func(r *FactoryRegistry) {
				RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
					r.RegisterCatalog(Catalog[optionValidRefsCatalog](metadata.Presentation{Singular: "Допустимые"}))
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newBase()
			tt.setup(r)
			if tt.wantPanic != "" {
				require.PanicsWithValue(t, tt.wantPanic, r.ResolveMetadata)
				return
			}
			require.NotPanics(t, r.ResolveMetadata)
		})
	}
}
