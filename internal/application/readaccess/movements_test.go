package readaccess

import (
	"context"
	"errors"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/stretchr/testify/require"
)

type movementRegistry struct{}

func (movementRegistry) Definition(key string) (Definition, bool) {
	return Definition{Key: key, Permission: "document:read"}, true
}

func TestMovementMoneyRequiresAuthorizedCurrencyUnits(t *testing.T) {
	visible, hidden, denied := id.New(), id.New(), id.New()
	columns := []entity.MovementColumnDef{{Key: "currency", Type: "ref", RefEntity: "Currency"}, {Key: "amount", Type: "amount", CurrencyRef: "currency"}}
	rows := make([]entity.DocumentMovement, 0, 4)
	for _, uid := range []id.ID{visible, hidden, denied, visible} {
		rows = append(rows, entity.DocumentMovement{Columns: columns, Data: map[string]any{
			"currency": entity.MovementRefValue{ID: uid.String(), CurrencyCode: "UNTRUSTED"}, "amount": types.MinorUnits(9007199254740993),
		}})
	}
	scale := 9
	resolver := movementResolver{resolve: func(refs []domain.RefResolveRequest) ([]domain.RefResolveResult, error) {
		require.Len(t, refs, 3, "unit metadata uses the same deduplicated batch")
		return []domain.RefResolveResult{
			{RefType: "Currency", RefID: visible, Presentation: "TON", CurrencyCode: "TON", DecimalPlaces: &scale},
			{RefType: "Currency", RefID: hidden, Presentation: "Hidden units"},
		}, nil
	}}
	require.NoError(t, EnrichMovementRefs(context.Background(), rows, resolver))
	for _, index := range []int{0, 3} {
		require.Equal(t, types.MinorUnits(9007199254740993), rows[index].Data["amount"])
		ref := rows[index].Data["currency"].(entity.MovementRefValue)
		require.Equal(t, "TON", ref.CurrencyCode)
		require.Equal(t, 9, *ref.DecimalPlaces)
	}
	for _, index := range []int{1, 2} {
		require.NotContains(t, rows[index].Data, "amount")
	}
	require.NotContains(t, rows[2].Data, "currency")
}

type fixturePrice struct {
	Item  string `json:"item"`
	Price int64  `json:"price"`
}

type priceRegistry struct{}

func (priceRegistry) Definition(key string) (Definition, bool) {
	return Definition{Key: key, Permission: "register:prices:read", Register: true, Fields: []Field{{Name: "item", Column: "item"}, {Name: "price", Column: "price"}}}, key == "prices"
}

func TestReadableRecordsFollowPermissionFieldsAndRules(t *testing.T) {
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	service := New(priceRegistry{}, nil, engine)
	records := []fixturePrice{{"oil", 100}, {"secret", 200}}
	scoped := security.WithSystemScope(context.Background())
	reader := appctx.WithUser(scoped, &appctx.UserContext{Permissions: []string{"register:prices:read"}})

	_, err = ReadableRecords(appctx.WithUser(scoped, &appctx.UserContext{}), service, "prices", records, "price")
	require.True(t, apperror.IsForbidden(err))
	rows, err := ReadableRecords(reader, service, "prices", records, "price")
	require.NoError(t, err)
	require.Equal(t, records, rows)
	_, err = ReadableRecords(reader, service, "prices", records, "cost")
	require.Error(t, err, "a column the register does not have is a mistake of the code")
	require.False(t, apperror.IsForbidden(err))

	hidden := security.WithFieldPolicies(reader, map[string]*security.FieldPolicy{"prices:read": {AllowedFields: []string{"*", "-price"}}})
	_, err = ReadableRecords(hidden, service, "prices", records, "price")
	require.True(t, apperror.IsForbidden(err))
	rows, err = ReadableRecords(hidden, service, "prices", records, "item")
	require.NoError(t, err)
	require.Len(t, rows, 2)

	ruled := security.WithPolicyRules(reader, []security.PolicyRule{&security_profile.PolicyRule{
		ID: id.New(), EntityName: "prices", Expression: "doc.item == 'secret'", Effect: "deny", Actions: []string{"read"}, Enabled: true,
	}})
	rows, err = ReadableRecords(ruled, service, "prices", records, "price")
	require.NoError(t, err)
	require.Equal(t, records[:1], rows)

	unscoped := appctx.WithUser(context.Background(), &appctx.UserContext{Permissions: []string{"register:prices:read"}})
	rows, err = ReadableRecords(unscoped, service, "prices", records, "price")
	require.NoError(t, err)
	require.Empty(t, rows, "without a data scope nothing is shown")
}

type movementProvider struct {
	load func(context.Context) ([]entity.DocumentMovement, error)
}

func (movementProvider) RegisterName() string { return "test" }
func (p movementProvider) GetDocumentMovements(ctx context.Context, _ id.ID) ([]entity.DocumentMovement, error) {
	return p.load(ctx)
}

type movementResolver struct {
	resolve func([]domain.RefResolveRequest) ([]domain.RefResolveResult, error)
}

func (r movementResolver) ResolveRefs(_ context.Context, refs []domain.RefResolveRequest) ([]domain.RefResolveResult, error) {
	return r.resolve(refs)
}

func TestMovementSourceAuthorizationPrecedesEveryProvider(t *testing.T) {
	ctx := appctx.WithUser(context.Background(), &appctx.UserContext{Permissions: []string{"document:read"}})
	service := New(movementRegistry{}, nil, nil)
	snapshot := func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	provider := movementProvider{load: func(context.Context) ([]entity.DocumentMovement, error) {
		t.Fatal("provider ran before authorization")
		return nil, nil
	}}
	for _, failure := range []error{apperror.NewForbidden("RLS/CEL denied"), apperror.NewNotFound("doc", "id"), errors.New("DB unavailable")} {
		rows, err := service.ReadMovements(ctx, "fixture_doc", id.New(), snapshot, func(context.Context, id.ID) error { return failure }, []entity.MovementProvider{provider}, nil)
		require.ErrorIs(t, err, failure)
		require.Nil(t, rows)
	}
}

// fixtureSource declares which document fields disclose each movement column.
var fixtureSource = Definition{Key: "fixture_doc", MovementSources: map[string][]string{
	"amount": {"amount"}, "feeType": {"fee_fixed", "fee_percent_bp"},
}}

func TestMovementProjectionChecksSourceAndRegisterWithoutMutatingProviderData(t *testing.T) {
	source := entity.DocumentMovement{PolicyEntity: "fixture_register", Data: map[string]any{"amount": int64(100), "feeType": "fixed", "unlisted": "private"}, Columns: []entity.MovementColumnDef{
		{Key: "amount", PolicyField: "amount"}, {Key: "feeType", PolicyField: "fee_type"},
	}}
	for _, policies := range []map[string]*security.FieldPolicy{
		{"fixture_doc:read": {AllowedFields: []string{"*", "-amount"}}},
		{"fixture_register:read": {AllowedFields: []string{"*", "-amount"}}},
	} {
		ctx := security.WithFieldPolicies(context.Background(), policies)
		projected, ok := projectMovement(ctx, fixtureSource, source)
		require.True(t, ok)
		require.Len(t, projected.Columns, 1)
		require.Equal(t, map[string]any{"feeType": "fixed"}, projected.Data)
		require.Equal(t, int64(100), source.Data["amount"])
	}
	ctx := security.WithFieldPolicies(context.Background(), map[string]*security.FieldPolicy{"fixture_doc:read": {AllowedFields: []string{"*", "-posted"}}})
	_, ok := projectMovement(ctx, fixtureSource, source)
	require.False(t, ok, "movement existence must not disclose a hidden posting state")
}

func TestMovementReferencesAreBatchedAndInaccessibleRepresentationsRemoved(t *testing.T) {
	visible, denied := id.New(), id.New()
	// "unexpected" declares no entity, so it is never resolved or shown.
	columns := []entity.MovementColumnDef{{Key: "wallet", Type: "ref", RefEntity: "Wallet"}, {Key: "unexpected", Type: "ref"}}
	rows := []entity.DocumentMovement{
		{Columns: columns, Data: map[string]any{"wallet": entity.MovementRefValue{ID: visible.String(), Name: "unsafe"}, "unexpected": entity.MovementRefValue{ID: visible.String(), Name: "private"}}},
		{Columns: columns, Data: map[string]any{"wallet": entity.MovementRefValue{ID: denied.String(), Name: "private"}}},
		{Columns: columns, Data: map[string]any{"wallet": entity.MovementRefValue{ID: visible.String()}}},
	}
	calls := 0
	resolver := movementResolver{resolve: func(refs []domain.RefResolveRequest) ([]domain.RefResolveResult, error) {
		calls++
		require.Len(t, refs, 2)
		return []domain.RefResolveResult{{RefType: "Wallet", RefID: visible, Presentation: "Allowed wallet", EntityType: "catalog", Route: "wallets"}}, nil
	}}
	require.NoError(t, EnrichMovementRefs(context.Background(), rows, resolver))
	require.Equal(t, 1, calls)
	require.Equal(t, "Allowed wallet", rows[0].Data["wallet"].(entity.MovementRefValue).Name)
	require.Equal(t, "/catalogs/wallets/"+visible.String(), rows[0].Data["wallet"].(entity.MovementRefValue).URL)
	require.NotContains(t, rows[0].Data, "unexpected")
	require.NotContains(t, rows[1].Data, "wallet")
}

func TestMovementProjectionWithoutPoliciesKeepsEveryColumn(t *testing.T) {
	source := entity.DocumentMovement{
		PolicyEntity: "fixture_register",
		Data: map[string]any{
			"counterparty": entity.MovementRefValue{ID: "c1", Name: "Counterparty 1"},
			"currency":     entity.MovementRefValue{ID: "u1", Name: "USD"},
			"amount":       "1000000",
		},
		Columns: []entity.MovementColumnDef{
			{Key: "counterparty", PolicyField: "counterparty_id"},
			{Key: "currency", PolicyField: "currency_id"},
			{Key: "amount", PolicyField: "amount"},
		},
	}
	projected, ok := projectMovement(context.Background(), Definition{Key: "undeclared_doc"}, source)
	require.True(t, ok)
	require.Len(t, projected.Columns, 3)
	require.Equal(t, "1000000", projected.Data["amount"])
}

func TestMovementProjectionHidesUndeclaredColumnsUnderSourcePolicy(t *testing.T) {
	source := entity.DocumentMovement{PolicyEntity: "fixture_register", Data: map[string]any{"amount": int64(1), "note": "x"}, Columns: []entity.MovementColumnDef{
		{Key: "amount", PolicyField: "amount"}, {Key: "note", PolicyField: "note"},
	}}
	ctx := security.WithFieldPolicies(context.Background(), map[string]*security.FieldPolicy{"fixture_doc:read": {AllowedFields: []string{"*"}}})

	projected, ok := projectMovement(ctx, fixtureSource, source)
	require.True(t, ok)
	require.Equal(t, map[string]any{"amount": int64(1)}, projected.Data, "only declared columns pass a source policy")

	_, ok = projectMovement(ctx, Definition{Key: "fixture_doc"}, source)
	require.False(t, ok, "a document that declares nothing discloses no columns under a source policy")

	constant := Definition{Key: "fixture_doc", MovementSources: map[string][]string{"note": {}}}
	ctx = security.WithFieldPolicies(context.Background(), map[string]*security.FieldPolicy{"fixture_doc:read": {AllowedFields: []string{"id", "posted"}}})
	projected, ok = projectMovement(ctx, constant, source)
	require.True(t, ok)
	require.Equal(t, map[string]any{"note": "x"}, projected.Data, "a column filled with a constant needs no source field")
}

func TestMovementRefURLFollowsEntityKindAndRoute(t *testing.T) {
	require.Equal(t, "/documents/fixture-doc/1", movementRefURL(domain.RefResolveResult{EntityType: "document", Route: "fixture-doc"}, "1"))
	require.Equal(t, "/catalogs/fixtures/2", movementRefURL(domain.RefResolveResult{EntityType: "catalog", Route: "fixtures"}, "2"))
	require.Empty(t, movementRefURL(domain.RefResolveResult{EntityType: "catalog"}, "3"), "no route, no link")
}

func TestTypedRefMovementsView(t *testing.T) {
	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{Permissions: []string{"document:read"}})
	service := New(movementRegistry{}, nil, nil)
	snapshot := func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	uid := id.New()
	row := entity.DocumentMovement{PolicyEntity: "fixture_register", Columns: []entity.MovementColumnDef{{Key: "target", Type: "typed_ref", PolicyField: "target"}}, Data: map[string]any{"target": entity.MovementRefValue{RefType: "Doc", ID: uid.String(), RefID: uid.String()}}}
	provider := movementProvider{load: func(context.Context) ([]entity.DocumentMovement, error) { return []entity.DocumentMovement{row}, nil }}
	for _, resolver := range []domain.RefResolver{nil, movementResolver{resolve: func([]domain.RefResolveRequest) ([]domain.RefResolveResult, error) { return nil, nil }}} {
		rows, err := service.ReadMovements(ctx, "fixture_doc", uid, snapshot, func(context.Context, id.ID) error { return nil }, []entity.MovementProvider{provider}, resolver)
		require.NoError(t, err)
		require.NotContains(t, rows[0].Data, "target")
	}
	source := Definition{Key: "fixture_doc", MovementSources: map[string][]string{"target": {"origin"}}}
	for _, policy := range []map[string]*security.FieldPolicy{
		{"fixture_doc:read": {AllowedFields: []string{"*", "-origin"}}}, {"fixture_register:read": {AllowedFields: []string{"*", "-target"}}},
	} {
		_, ok := projectMovement(security.WithFieldPolicies(ctx, policy), source, row)
		require.False(t, ok)
	}
}
