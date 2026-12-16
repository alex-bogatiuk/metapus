package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type otherPartOrder partOrder

func (otherPartOrder) EntityDefinition() entity.Definition { return partOrder{}.EntityDefinition() }
func (*otherPartOrder) GetDocumentType() string            { return "PartOrder" }

type movementRegistrationRow struct {
	entity.MovementBase
	Code string         `db:"code" json:"code" register:"dimension"`
	Qty  types.Quantity `db:"qty" json:"qty" register:"resource"`
}

type movementRegistrationRecord struct {
	information.RecordBase
	Code string `db:"code" register:"dimension"`
	Note string `db:"note" register:"resource"`
}

func TestAddMovementsRegistration(t *testing.T) {
	shop := RegistrationLayer{Kind: LayerAddOn, Name: "shop"}
	registerDoc := func(reg *FactoryRegistry) {
		reg.RegisterDocument(Document[partOrder](metadata.Presentation{}))
	}
	generate := func(context.Context, *partOrder, *accumulation.Movements) error { return nil }

	t.Run("rejects layers", func(t *testing.T) {
		for _, layer := range []RegistrationLayer{{Kind: LayerPlatform}, {Kind: LayerBase}, {Kind: LayerExtensions}, {Kind: LayerAddOn, Name: "other"}, {}} {
			reg := NewFactoryRegistry()
			registerDoc(reg)
			require.Panics(t, func() {
				RegisterInLayer(reg, layer, func(reg *FactoryRegistry) {
					reg.RegisterExtension(AddMovements[partOrder]("shop", generate))
				})
			}, "%+v", layer)
			require.Equal(t, RegistrationLayer{}, reg.layer)
		}
	})

	tests := []struct {
		name      string
		give      func(*FactoryRegistry)
		extension ExtensionRegistration
	}{
		{"custom document", func(r *FactoryRegistry) { r.RegisterCustomDocument(customPartDocument{}) },
			AddMovements[autoReceipt]("shop", func(context.Context, *autoReceipt, *accumulation.Movements) error { return nil })},
		{"explicit standard document", func(r *FactoryRegistry) { r.RegisterDocument(explicitReceipt{}) },
			AddMovements[autoReceipt]("shop", func(context.Context, *autoReceipt, *accumulation.Movements) error { return nil })},
		{"unknown document", func(*FactoryRegistry) {}, AddMovements[partOrder]("shop", generate)},
		{"different model", registerDoc, AddMovements[otherPartOrder]("shop", func(context.Context, *otherPartOrder, *accumulation.Movements) error { return nil })},
		{"nil generator", registerDoc, AddMovements[partOrder, *partOrder]("shop", nil)},
		{"foreign register", func(r *FactoryRegistry) {
			registerDoc(r)
			RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
				r.RegisterAccumulation(newRegistrationAccumulation("base_stock"))
			})
		}, AddMovements[partOrder]("shop", generate).Sources("base_stock", nil)},
		{"unknown register", registerDoc, AddMovements[partOrder]("shop", generate).Sources("missing", nil)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			tt.give(reg)
			require.Panics(t, func() {
				RegisterInLayer(reg, shop, func(r *FactoryRegistry) { r.RegisterExtension(tt.extension) })
			})
		})
	}

	t.Run("register keys and tables in either order", func(t *testing.T) {
		for _, table := range []string{"reg_other", "reg_shared", "reg_shared_movements", "reg_shared_balances"} {
			for _, infoFirst := range []bool{false, true} {
				reg := NewFactoryRegistry()
				acc := newRegistrationAccumulation("shared")
				key := "other"
				if table == "reg_other" {
					key = "shared"
				}
				info := information.New[movementRegistrationRecord](information.Definition{
					Key: key, Table: table, Label: "Fixture", Mode: information.Recorder, Periodicity: information.NonPeriodic,
				})
				first := func() { reg.RegisterAccumulation(acc) }
				second := func() { reg.RegisterInformation(info) }
				if infoFirst {
					first, second = second, first
				}
				first()
				require.Panics(t, second, "table %s, information first %t", table, infoFirst)
			}
		}
	})

	t.Run("fields and two movement sources", func(t *testing.T) {
		reg := NewFactoryRegistry()
		registerDoc(reg)
		reg.RegisterExtension(Extend[partOrder, receiptShop]("shop", "Shop"))
		reg.RegisterExtension(ExtendPart[partOrder, plainPartLine, lineShop]("shop", "goods"))
		reg.RegisterExtension(AddPart[partOrder, otherPartLine]("shop", "recommendations", ""))
		before := reg.HTTPContracts()
		source := AddMovements[partOrder]("shop", generate).Sources("shop_stock", map[string][]string{"qty": {"items.qty"}})
		RegisterInLayer(reg, shop, func(r *FactoryRegistry) {
			r.RegisterAccumulation(newRegistrationAccumulation("shop_stock"))
			r.RegisterExtension(source)
			r.RegisterExtension(AddMovements[partOrder]("shop", generate))
		})
		reg.checkExtensionTargets()
		require.Len(t, reg.Extensions(), 3)
		require.Len(t, reg.movementSources, 2)
		require.Equal(t, before, reg.HTTPContracts())
		require.NotPanics(t, func() { InstallRegisters(posting.NewEngine(nil), reg) })
		source.Sources("missing", nil)
		require.Panics(t, func() { InstallRegisters(posting.NewEngine(nil), reg) })
		require.PanicsWithValue(t, `movement source "shop" for "part_order": register "missing" must be owned by this add-on`,
			func() { BuildReadRegistry(reg) })
	})
}

func newRegistrationAccumulation(key string) *accumulation.Register[movementRegistrationRow] {
	return accumulation.New[movementRegistrationRow](accumulation.Definition{Key: key, Table: "reg_" + key, Label: "Fixture", Kind: accumulation.Balances})
}

type movementsTestTx struct{}

func (movementsTestTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func TestRegisteredMovementSourceRunsOncePerPost(t *testing.T) {
	tests := []struct {
		name              string
		giveAcc, giveInfo bool
		wantProviders     int
	}{
		{name: "only source"},
		{name: "accumulation", giveAcc: true, wantProviders: 1},
		{name: "information recorder", giveInfo: true, wantProviders: 1},
		{name: "both register kinds", giveAcc: true, giveInfo: true, wantProviders: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			reg.RegisterDocument(Document[partOrder](metadata.Presentation{}))
			doc := &partOrder{Document: entity.NewDocument()}
			calls := 0
			RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn, Name: "shop"}, func(r *FactoryRegistry) {
				if tt.giveAcc {
					r.RegisterAccumulation(accumulation.New[movementRegistrationRow](accumulation.Definition{
						Key: "sample_acc", Table: "reg_sample_acc", Label: "Sample", Kind: accumulation.Turnovers,
					}))
				}
				if tt.giveInfo {
					r.RegisterInformation(information.New[movementRegistrationRecord](information.Definition{
						Key: "sample_info", Table: "reg_sample_info", Label: "Sample", Mode: information.Recorder, Periodicity: information.NonPeriodic,
					}))
				}
				r.RegisterExtension(AddMovements[partOrder]("shop", func(_ context.Context, got *partOrder, _ *accumulation.Movements) error {
					require.Same(t, doc, got)
					calls++
					return nil
				}))
			})
			engine := posting.NewEngine(nil)
			require.Len(t, InstallRegisters(engine, reg), tt.wantProviders)
			ctx := tenant.WithTxManager(t.Context(), movementsTestTx{})
			require.NoError(t, engine.Post(ctx, doc, func(ctx context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil }))
			require.Equal(t, 1, calls)
			require.Equal(t, 1, doc.GetPostedVersion())
		})
	}
}

func TestMovementGettersLeaveDocumentSlotsUntouched(t *testing.T) {
	type header struct {
		ItemID *id.ID `db:"item_id" json:"itemId" meta:"ref:item"`
	}
	head := Extend[partOrder, header]("shop", "Shop")
	line := ExtendPart[partOrder, plainPartLine, lineShop]("shop", "goods")
	part := AddPart[partOrder, otherPartLine]("shop", "recommendations", "")
	doc := &partOrder{}
	lineID := id.New()
	require.Equal(t, header{}, head.Read(doc))
	require.Equal(t, lineShop{}, line.ReadLine(doc, id.Nil()))
	require.Equal(t, lineShop{}, line.ReadLine(doc, lineID))
	require.Nil(t, part.Read(doc))
	require.Empty(t, doc.Extensions)

	itemID := id.New()
	head.Of(doc).ItemID = new(itemID)
	lineValue := line.OfLine(doc, lineID)
	*part.Of(doc) = []otherPartLine{{LineID: lineID, Note: "stored"}}
	*head.Read(doc).ItemID = id.Nil()
	part.Read(doc)[0].Note = "changed"
	require.Equal(t, itemID, *head.Of(doc).ItemID)
	require.Equal(t, *lineValue, line.ReadLine(doc, lineID))
	require.Equal(t, "stored", (*part.Of(doc))[0].Note)
	require.Len(t, doc.Extensions, 3)
}

func newRegistrationInformation(key string) *information.Register[movementRegistrationRecord] {
	return information.New[movementRegistrationRecord](information.Definition{
		Key: key, Table: "reg_" + key, Label: key, Mode: information.Recorder, Periodicity: information.NonPeriodic,
	})
}

func newRegistrationTurnovers(key string) *accumulation.Register[movementRegistrationRow] {
	return accumulation.New[movementRegistrationRow](accumulation.Definition{
		Key: key, Table: "reg_" + key, Label: key, Kind: accumulation.Turnovers,
	})
}

func TestRegistryPlanningVisitorTakesPrecedence(t *testing.T) {
	tests := []struct {
		name    string
		install func(*posting.Engine) []entity.MovementProvider
	}{
		{"accumulation", func(engine *posting.Engine) []entity.MovementProvider {
			return accumulation.Install(engine, newRegistrationTurnovers("manual_acc"))
		}},
		{"information", func(engine *posting.Engine) []entity.MovementProvider {
			return information.Install(engine, newRegistrationInformation("manual_info"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, order := range []struct {
				name   string
				before bool
			}{
				{"before registry", true}, {"after registry", false},
			} {
				t.Run(order.name, func(t *testing.T) {
					engine := posting.NewEngine(nil)
					if order.before {
						require.Len(t, tt.install(engine), 1)
					}
					calls := 0
					reg := NewFactoryRegistry()
					reg.RegisterDocument(Document[partOrder](metadata.Presentation{}))
					RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn, Name: "shop"}, func(r *FactoryRegistry) {
						r.RegisterExtension(AddMovements[partOrder]("shop", func(context.Context, *partOrder, *accumulation.Movements) error {
							calls++
							return nil
						}))
					})
					require.Empty(t, InstallRegisters(engine, reg))
					if !order.before {
						require.Len(t, tt.install(engine), 1)
					}
					require.PanicsWithValue(t, "posting registers are already installed from a registry", func() {
						InstallRegisters(engine, reg)
					})
					ctx := tenant.WithTxManager(t.Context(), movementsTestTx{})
					doc := &partOrder{Document: entity.NewDocument()}
					require.NoError(t, engine.Post(ctx, doc, func(ctx context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil }))
					require.Equal(t, 1, calls)
				})
			}
		})
	}
	t.Run("empty registry also installs once", func(t *testing.T) {
		engine := posting.NewEngine(nil)
		reg := NewFactoryRegistry()
		require.Empty(t, InstallRegisters(engine, reg))
		require.PanicsWithValue(t, "posting registers are already installed from a registry", func() {
			InstallRegisters(engine, reg)
		})
	})
}

type movementsSourceProbe struct {
	partOrder
	generate func(*accumulation.Movements)
}

func (p *movementsSourceProbe) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	p.generate(out)
	return nil
}

type accumulationWriteProbe struct {
	accumulation.Store
	rows []accumulation.Movement
}

func (p *accumulationWriteProbe) CreateMovements(_ context.Context, _ *accumulation.Schema, rows []accumulation.Movement) error {
	p.rows = append(p.rows, rows...)
	return nil
}

type informationWriteProbe struct {
	information.Store
	rows []information.Record
}

func (p *informationWriteProbe) InsertRecords(_ context.Context, _ *information.Schema, rows []information.Record) error {
	p.rows = append(p.rows, rows...)
	return nil
}

func TestLowLevelRegisterInstallersSharePlanningVisitor(t *testing.T) {
	for _, order := range []struct {
		name      string
		infoFirst bool
	}{
		{"accumulation first", false}, {"information first", true},
	} {
		t.Run(order.name, func(t *testing.T) {
			acc := newRegistrationTurnovers("manual_acc")
			info := newRegistrationInformation("manual_info")
			accStore, infoStore := &accumulationWriteProbe{}, &informationWriteProbe{}
			acc.Bind(accStore)
			info.Bind(infoStore)
			engine := posting.NewEngine(nil)
			installAcc := func() { require.Equal(t, []entity.MovementProvider{acc}, accumulation.Install(engine, acc)) }
			installInfo := func() { require.Equal(t, []entity.MovementProvider{info}, information.Install(engine, info)) }
			if order.infoFirst {
				installInfo()
				installAcc()
			} else {
				installAcc()
				installInfo()
			}
			calls := 0
			doc := &movementsSourceProbe{partOrder: partOrder{Document: entity.NewDocument()}}
			doc.generate = func(out *accumulation.Movements) {
				calls++
				acc.Turnover(out, movementRegistrationRow{Code: "turnover", Qty: 1})
				info.Record(out, movementRegistrationRecord{Code: "record", Note: "posted"})
			}
			ctx := tenant.WithTxManager(t.Context(), movementsTestTx{})
			require.NoError(t, engine.Post(ctx, doc, func(ctx context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil }))
			require.Equal(t, 1, calls)
			require.Len(t, accStore.rows, 1)
			require.Equal(t, doc.GetID(), accStore.rows[0].Header().RecorderID)
			require.Len(t, infoStore.rows, 1)
			require.Equal(t, doc.GetID(), infoStore.rows[0].Header().RecorderID)
		})
	}
}

type movementPolicyDocument struct {
	*AutoDocument[partOrder, *partOrder]
}

func (movementPolicyDocument) MovementSources() map[string][]string {
	return map[string][]string{"code": {"number"}, "merged": {"date"}}
}

type movementRows []entity.DocumentMovement

func (movementRows) RegisterName() string { return "shop_info" }
func (rows movementRows) GetDocumentMovements(context.Context, id.ID) ([]entity.DocumentMovement, error) {
	return rows, nil
}

func TestAddOnRegisterMovementPoliciesFollowDocumentOwnership(t *testing.T) {
	shop := RegistrationLayer{Kind: LayerAddOn, Name: "shop"}
	tests := []struct {
		name       string
		giveLayer  RegistrationLayer
		giveSource bool
		hide       string
		want       map[string]any
	}{
		{"own register", shop, false, "-description", map[string]any{"code": "C", "merged": "M"}},
		{"own register with explicit sources", shop, true, "", map[string]any{"code": "C", "merged": "M", "note": "N"}},
		{"own register with additional dependencies denied", shop, true, "-description", map[string]any{"code": "C"}},
		{"own register with original dependency denied", shop, true, "-date", map[string]any{"code": "C", "note": "N"}},
		{"base document without explicit sources", RegistrationLayer{Kind: LayerBase}, false, "", nil},
		{"platform document without explicit sources", RegistrationLayer{Kind: LayerPlatform}, false, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := NewFactoryRegistry()
			doc := movementPolicyDocument{Document[partOrder](metadata.Presentation{})}
			RegisterInLayer(reg, tt.giveLayer, func(r *FactoryRegistry) { r.RegisterDocument(doc) })
			const key = "shop_info"
			RegisterInLayer(reg, shop, func(r *FactoryRegistry) {
				r.RegisterInformation(newRegistrationInformation(key))
				if tt.giveSource {
					r.RegisterExtension(AddMovements[partOrder]("shop", func(context.Context, *partOrder, *accumulation.Movements) error { return nil }).
						Sources(key, map[string][]string{"merged": {"description"}, "note": {"description"}}))
				}
			})
			// A stub provider returns the same row for every scenario, including
			// documents whose layer has no declaration for this register.
			providers := []entity.MovementProvider{movementRows{{
				PolicyEntity: key,
				Columns:      []entity.MovementColumnDef{{Key: "code"}, {Key: "merged"}, {Key: "note"}},
				Data:         map[string]any{"code": "C", "merged": "M", "note": "N"},
			}}}
			server := metadata.NewRegistry()
			registerDocumentMetadata(doc, reg, server, nil, doc.DocumentCapabilities())
			for _, meta := range []*metadata.Registry{BuildReadRegistry(reg), server} {
				service := postgres.NewAuthorizedReadService(meta, nil)
				docKey := doc.EntityDefinition().Key
				ctx := appctx.WithUser(t.Context(), &appctx.UserContext{IsAdmin: true})
				fields := []string{"*"}
				if tt.hide != "" {
					fields = append(fields, tt.hide)
				}
				ctx = security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{docKey + ":read": {AllowedFields: fields}})
				snapshot := func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
				rows, err := service.ReadMovements(ctx, docKey, id.New(), snapshot, func(context.Context, id.ID) error { return nil }, providers, nil)
				require.NoError(t, err)
				if tt.want == nil {
					require.Empty(t, rows)
					continue
				}
				require.Len(t, rows, 1)
				require.Equal(t, tt.want, rows[0].Data)
				require.Len(t, rows[0].Columns, len(tt.want))
				for _, column := range rows[0].Columns {
					require.Contains(t, tt.want, column.Key)
				}
			}
		})
	}
}

func TestRepeatedSourcesMergeColumnDependencies(t *testing.T) {
	const key = "shop_stock"
	reg := NewFactoryRegistry()
	doc := partOrder{}.EntityDefinition().Key
	reg.RegisterDocument(Document[partOrder](metadata.Presentation{}))
	paths := []string{"items.code"}
	RegisterInLayer(reg, RegistrationLayer{Kind: LayerAddOn, Name: "shop"}, func(r *FactoryRegistry) {
		r.RegisterAccumulation(newRegistrationAccumulation(key))
		r.RegisterExtension(AddMovements[partOrder]("shop", func(context.Context, *partOrder, *accumulation.Movements) error { return nil }).
			Sources(key, map[string][]string{"code": paths}).
			Sources(key, map[string][]string{"code": {"description"}, "qty": {"items.qty"}}))
	})
	paths[0] = "changed"
	require.Equal(t, map[string]map[string][]string{key: {"code": {"items.code", "description"}, "qty": {"items.qty"}}}, reg.addOnMovementColumns(doc, nil))
}
