package v1

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type fixtureRate struct {
	ID       id.ID `db:"id" json:"id" meta:"type:id"`
	SourceID id.ID `db:"source_id" json:"sourceId" meta:"label:Источник,ref:currency"`
	Rate     int   `db:"rate" json:"rate" meta:"label:Курс"`
}

type fixtureRates struct{}

func (fixtureRates) EntityName() string  { return "FixtureRate" }
func (fixtureRates) Permission() string  { return "register:fixture_rate" }
func (fixtureRates) RoutePrefix() string { return "fixture-rates" }
func (fixtureRates) TableName() string   { return "reg_fixture_rates" }
func (fixtureRates) EntityStruct() any   { return fixtureRate{} }
func (fixtureRates) RegisterKind() metadata.RegisterKind {
	return metadata.KindInformation
}
func (fixtureRates) EntityPresentation() metadata.Presentation {
	return metadata.Presentation{Singular: "Пробные курсы", Plural: "Пробные курсы"}
}
func (fixtureRates) RegisterRoutes(*gin.RouterGroup, RouterConfig) {}

// A register with routes of its own is described like any other object:
// metadata and the permission come from its registration.
func TestRegisterWithOwnRoutesIsDescribed(t *testing.T) {
	reg := NewFactoryRegistry()
	reg.RegisterRegister(fixtureRates{})
	def, ok := BuildReadRegistry(reg).Get("fixture_rate")
	require.True(t, ok)
	require.Equal(t, metadata.TypeRegister, def.Type)
	require.Equal(t, metadata.KindInformation, def.RegisterKind)
	require.Equal(t, "FixtureRate", def.Name)
	require.Equal(t, "Пробные курсы", def.Presentation.Singular)
	require.Equal(t, "register:fixture_rate:read", def.ReadPermission)
	require.Equal(t, "reg_fixture_rates", def.TableName)
	require.Nil(t, def.Register, "it has no report views")
	columns := map[string]string{}
	for _, field := range def.Fields {
		columns[field.DBColumn] = field.Label
	}
	require.Equal(t, "Источник", columns["source_id"])
	require.Equal(t, "Курс", columns["rate"])
	permissions := reg.Permissions()
	require.Len(t, permissions, 1)
	require.Equal(t, "register:fixture_rate:read", permissions[0].Code)
	require.Equal(t, "fixture_rate", permissions[0].Resource)
	require.Equal(t, "Пробные курсы: чтение", permissions[0].Name)
}

type kindlessRates struct{ fixtureRates }

func (kindlessRates) RegisterKind() metadata.RegisterKind { return "" }

func TestRegisterWithOwnRoutesNeedsAKind(t *testing.T) {
	require.PanicsWithValue(t, `register "FixtureRate" has unknown kind ""`, func() {
		NewFactoryRegistry().RegisterRegister(kindlessRates{})
	})
}

func TestPermissionsIncludeRegisterRead(t *testing.T) {
	reg := NewFactoryRegistry()
	reg.RegisterAccumulation(newRegistrationAccumulation("fixture_stock"))
	for _, p := range reg.Permissions() {
		if p.Code == "register:fixture_stock:read" {
			require.Equal(t, "fixture_stock", p.Resource)
			require.Equal(t, "read", p.Action)
			require.Contains(t, p.Name, "Fixture")
			return
		}
	}
	t.Fatal("the register's read permission is not derived")
}

func TestRegisterKeyCollision(t *testing.T) {
	t.Run("catalog", func(t *testing.T) {
		reg := NewFactoryRegistry()
		reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{}))
		reg.RegisterAccumulation(newRegistrationAccumulation("auto_probe"))
		require.PanicsWithValue(t, `accumulation register "auto_probe" conflicts with catalog "AutoProbe"`, func() { BuildReadRegistry(reg) })
	})
	t.Run("information register", func(t *testing.T) {
		reg := NewFactoryRegistry()
		reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{}))
		reg.RegisterInformation(newRegistrationInformation("auto_probe"))
		require.PanicsWithValue(t, `information register "auto_probe" conflicts with catalog "AutoProbe"`, func() { BuildReadRegistry(reg) })
	})
	t.Run("register with routes of its own", func(t *testing.T) {
		reg := NewFactoryRegistry()
		reg.RegisterRegister(fixtureRates{})
		reg.RegisterAccumulation(newRegistrationAccumulation("fixture_rate"))
		require.PanicsWithValue(t, `accumulation register "fixture_rate" conflicts with register "FixtureRate"`, func() { BuildReadRegistry(reg) })
	})
}

func TestServerRegistryHasAccumulationRegisters(t *testing.T) {
	reg := NewFactoryRegistry()
	reg.RegisterAccumulation(newRegistrationAccumulation("fixture_stock"))
	check := func(registry *metadata.Registry) {
		def, ok := registry.Get("fixture_stock")
		require.True(t, ok)
		require.Equal(t, metadata.TypeRegister, def.Type)
		require.Equal(t, metadata.KindAccumulation, def.RegisterKind)
		require.Equal(t, "register:fixture_stock:read", def.ReadPermission)
		require.Equal(t, "reg_fixture_stock_movements", def.TableName)
		require.NotNil(t, def.Register)
		require.Equal(t, "reg_fixture_stock_balances", def.Register.BalancesTable)
		require.Empty(t, def.RoutePrefix, "a register has no list of its own")
	}
	check(BuildReadRegistry(reg))
}

// ownedRegistrationRecord is a record about an item of autoProbe.
type ownedRegistrationRecord struct {
	information.RecordBase
	ProbeID id.ID  `db:"probe_id" json:"probeId" meta:"label:Объект,ref:auto_probe" register:"dimension"`
	Note    string `db:"note" json:"note" meta:"label:Заметка" register:"resource"`
}

// An information register is described like any other object. One that is
// read with another object takes the permission of that object.
func TestInformationRegistersAreDescribed(t *testing.T) {
	build := func(readWith string, owned bool) *metadata.Registry {
		reg := NewFactoryRegistry()
		reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{}))
		info := information.Definition{
			Key: "fixture_info", Table: "reg_fixture_info", Label: "Сведения", ReadWith: readWith,
			Mode: information.Recorder, Periodicity: information.Day,
		}
		if owned {
			reg.RegisterInformation(information.New[ownedRegistrationRecord](info))
		} else {
			reg.RegisterInformation(information.New[movementRegistrationRecord](info))
		}
		return BuildReadRegistry(reg)
	}
	def, ok := build("", false).Get("fixture_info")
	require.True(t, ok)
	require.Equal(t, metadata.TypeRegister, def.Type)
	require.Equal(t, metadata.KindInformation, def.RegisterKind)
	require.Equal(t, "Сведения", def.Presentation.Singular)
	require.Equal(t, "register:fixture_info:read", def.ReadPermission)
	require.Equal(t, "reg_fixture_info", def.TableName)
	require.True(t, def.Keyless)
	require.Nil(t, def.Register, "it has no report views")
	columns := make([]string, 0, len(def.Fields))
	for _, field := range def.Fields {
		columns = append(columns, field.DBColumn)
	}
	require.Equal(t, []string{"period", "recorder", "code", "note"}, columns)

	registry := build("auto_probe", true)
	def, _ = registry.Get("fixture_info")
	owner, _ := registry.ByKey("auto_probe")
	require.NotEmpty(t, owner.ReadPermission)
	require.Equal(t, owner.ReadPermission, def.ReadPermission)
	require.Equal(t, "probe_id", def.ReadWithColumn)

	require.PanicsWithValue(t, `information register "fixture_info" is read with "nobody", which is no catalog or document`, func() { build("nobody", false) })
	require.PanicsWithValue(t, `information register "fixture_info" is read with "auto_probe", but neither a dimension nor the recorder of a record is one`, func() { build("auto_probe", false) })
}

type registerProfiles struct {
	security_profile.Repository
	saved *security_profile.SecurityProfile
}

func (r *registerProfiles) Create(_ context.Context, p *security_profile.SecurityProfile) error {
	r.saved = p
	return nil
}

func (r *registerProfiles) GetByID(context.Context, id.ID) (*security_profile.SecurityProfile, error) {
	return r.saved, nil
}

// scopeTx runs a command without a database.
type scopeTx struct{}

func (scopeTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	ctx, scope := tx.WithCommitScope(ctx)
	if err := fn(ctx); err != nil {
		return err
	}
	scope.Commit(ctx)
	return nil
}

type discardJournal struct{ security_profile.Journal }

func (discardJournal) Write(context.Context, eventlog.Event) error { return nil }

func TestRegisterMetadataContract(t *testing.T) {
	type movement struct {
		entity.MovementBase
		OrganizationID id.ID          `db:"organization_id" json:"organizationId" register:"dimension" meta:"ref:organization"`
		Units          types.Quantity `db:"units" json:"units" register:"resource"`
	}
	register := accumulation.New[movement](accumulation.Definition{Key: "probe", Table: "reg_probe", Kind: accumulation.Balances, Label: "Probe"})
	reg := metadata.NewRegistry()
	reg.Register(registermeta.Describe(register.Schema(), nil))
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	registerMetaRoutes(router.Group(""), reg)
	profiles := &registerProfiles{}
	router.POST("/security/profiles", handlers.NewSecurityProfileHandler(profiles, security_profile.NewService(security_profile.ServiceDeps{
		Profiles: profiles, Tx: scopeTx{}, Journal: discardJournal{}, Fields: reg,
	})).Create)
	request := func(method, path, body string, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		return rec.Body.Bytes()
	}
	var wire struct {
		Fields []map[string]any `json:"fields"`
	}
	require.NoError(t, json.Unmarshal(request("GET", "/meta/probe", "", 200), &wire))
	keys := map[string]any{}
	for _, field := range wire.Fields {
		require.NotContains(t, field, "column")
		require.NotContains(t, field, "DBColumn")
		require.NotContains(t, field, "dbColumn")
		keys[field["name"].(string)] = field["policyKey"]
	}
	require.Equal(t, "organization_id", keys["organizationId"])
	require.NotContains(t, keys, "organization_id")
	var filters []metadata.FilterFieldMeta
	require.NoError(t, json.Unmarshal(request("GET", "/meta/probe/filters", "", 200), &filters))
	names := make([]string, 0, len(filters))
	for _, f := range filters {
		names = append(names, f.Key)
	}
	require.Contains(t, names, "organizationId")
	require.NotContains(t, names, "organization_id")
	save := func(key string, want int) {
		request("POST", "/security/profiles", `{"code":"PROBE","name":"Probe","fieldPolicies":[{"entityName":"probe","action":"read","allowedFields":["*","-`+key+`"]}]}`, want)
	}
	save("organization_id", 201)
	require.NotNil(t, profiles.saved)
	profiles.saved = nil
	save("organizationId", 400)
	require.Nil(t, profiles.saved)
}
