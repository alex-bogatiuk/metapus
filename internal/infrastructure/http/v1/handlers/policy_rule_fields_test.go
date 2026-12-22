package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type probeMovement struct {
	entity.MovementBase
	OrganizationID id.ID          `db:"organization_id" json:"organizationId" register:"dimension" meta:"label:Организация,ref:organization"`
	Units          types.Quantity `db:"units" json:"units" register:"resource" meta:"label:Количество"`
}

func probeRegister() metadata.EntityDef {
	register := accumulation.New[probeMovement](accumulation.Definition{Key: "probe_debts", Table: "reg_probe", Kind: accumulation.Balances, Label: "Probe"})
	return registermeta.Describe(register.Schema(), nil)
}

type ruleStore struct {
	security_profile.PolicyRuleRepository
	saved security_profile.PolicyRule
}

func (s *ruleStore) Create(_ context.Context, rule *security_profile.PolicyRule) error {
	s.saved = *rule
	return nil
}

func (s *ruleStore) GetByID(context.Context, id.ID) (*security_profile.PolicyRule, error) {
	rule := s.saved
	return &rule, nil
}

type lockedProfile struct{ security_profile.Repository }

func (lockedProfile) Lock(_ context.Context, profileID id.ID) (*security_profile.SecurityProfile, error) {
	return &security_profile.SecurityProfile{ID: profileID}, nil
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

func ruleRouter(t *testing.T) *gin.Engine {
	t.Helper()
	reg := metadata.NewRegistry()
	def := metadata.Inspect(currency.Currency{}, "Currency", metadata.TypeCatalog)
	def.Key = "currency"
	def.Fields = append(def.Fields, metadata.FieldDef{Name: "computed", Label: "Computed"})
	reg.Register(def)
	// An items_only catalog: items hold items, there are no groups.
	items := metadata.Inspect(currency.Currency{}, "RegionItems", metadata.TypeCatalog)
	items.Key = "region_items"
	items.Hierarchy = &metadata.HierarchyRule{Type: entity.HierarchyItemsOnly}
	reg.Register(items)
	reg.Register(probeRegister())
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	rules := &ruleStore{}
	service := security_profile.NewService(security_profile.ServiceDeps{
		Profiles: lockedProfile{}, Rules: rules, Tx: scopeTx{}, Journal: discardJournal{}, Fields: reg, Programs: engine,
	})
	h := handlers.NewPolicyRuleHandler(rules, service, engine, reg).WithReadOnlyEntities(func(key string) bool { return key == "probe_debts" })
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	group := router.Group("/security")
	group.GET("/rules/fields/:entity", h.Fields)
	group.POST("/rules/validate", h.ValidateExpression)
	group.POST("/profiles/:profileId/rules", h.Create)
	group.PUT("/profiles/:profileId/rules/:ruleId", h.Update)
	return router
}

func ruleRequest(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, "/security"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	return response
}

func TestPolicyRuleNamesDocumentFieldsByJSONName(t *testing.T) {
	router := ruleRouter(t)
	post := func(path, body string) *httptest.ResponseRecorder {
		return ruleRequest(router, http.MethodPost, path, body)
	}
	validate := func(entity, expression string) (bool, string) {
		t.Helper()
		response := post("/rules/validate", `{"entityName":"`+entity+`","expression":`+quote(expression)+`}`)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var result struct {
			Valid bool   `json:"valid"`
			Error string `json:"error"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		return result.Valid, result.Error
	}

	for _, expression := range []string{"doc.isoCode == 'USD'", "doc.decimalPlaces > 2 && doc.code != ''", "has(doc.isoCode)"} {
		valid, message := validate("currency", expression)
		require.True(t, valid, "%s: %s", expression, message)
	}
	for _, name := range []string{"organizationId", "recordType", "recorderType"} {
		valid, message := validate("probe_debts", "doc."+name+" != ''")
		require.True(t, valid, message)
	}
	for _, name := range []string{"organization_id", "record_type", "recorder"} {
		valid, message := validate("probe_debts", "doc."+name+" != ''")
		require.False(t, valid, name)
		require.Contains(t, message, name)
	}
	valid, _ := validate("*", "doc.isoCode == 'USD'")
	require.True(t, valid, "a rule on every entity may name any entity's field")

	for _, expression := range []string{"doc.iso_code == 'USD'", "doc.decimal_places > 2", "doc.missing == 1"} {
		valid, message := validate("currency", expression)
		require.False(t, valid, expression)
		require.Contains(t, message, "unknown document field", expression)
	}
	for _, expression := range []string{"doc['iso' + 'Code'] == 'USD'", "size(doc) > 0"} {
		valid, _ := validate("currency", expression)
		require.False(t, valid, "%s: a computed name or the whole doc cannot be checked", expression)
	}
	valid, _ = validate("*", "doc.iso_code == 'USD'")
	require.False(t, valid, "no entity has a field named iso_code")
	valid, _ = validate("Currency", "doc.isoCode == 'USD'")
	require.False(t, valid, "rules apply to the exact entity key")
	valid, message := validate("", "doc.iso_code == 'USD'")
	require.True(t, valid, "without an entity only the syntax is checked: %s", message)

	rule := func(key, expression string) string {
		return `{"name":"r","entityName":"` + key + `","actions":["read"],"effect":"deny","expression":` + quote(expression) + `}`
	}
	refused := post("/profiles/"+id.New().String()+"/rules", rule("currency", "doc.iso_code == 'USD'"))
	require.Equal(t, http.StatusBadRequest, refused.Code, refused.Body.String())
	require.Contains(t, refused.Body.String(), "iso_code")
	path := "/profiles/" + id.New().String() + "/rules"
	registerRule := func(name string) string {
		return rule("probe_debts", "doc."+name+" != ''")
	}
	bad := post(path, registerRule("organization_id"))
	require.Equal(t, 400, bad.Code)
	require.Contains(t, bad.Body.String(), "organization_id")
	created := post(path, registerRule("organizationId"))
	require.Equal(t, 201, created.Code, created.Body.String())
	updated := ruleRequest(router, http.MethodPut, path+"/"+id.New().String(), `{"expression":"doc.record_type == 'expense'"}`)
	require.Equal(t, 400, updated.Code)
	require.Contains(t, updated.Body.String(), "record_type")
}

func TestPolicyRuleFieldsEndpoint(t *testing.T) {
	router := ruleRouter(t)
	get := func(key string, model any, absent ...string) dto.PolicyRuleFieldsResponse {
		t.Helper()
		rec := ruleRequest(router, http.MethodGet, "/rules/fields/"+key, "")
		require.Equal(t, 200, rec.Code, rec.Body.String())
		var got dto.PolicyRuleFieldsResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		names := security.DocFields(model)
		for _, name := range absent {
			require.True(t, names[name], name)
			delete(names, name)
		}
		require.Len(t, got.Fields, len(names))
		require.Len(t, got.Sample, len(names))
		for _, field := range got.Fields {
			require.True(t, names[field.Name], field.Name)
			delete(names, field.Name)
			require.Contains(t, got.Sample, field.Name)
			res := ruleRequest(router, http.MethodPost, "/rules/validate", `{"entityName":"`+key+`","expression":"has(doc.`+field.Name+`)"}`)
			require.Equal(t, 200, res.Code)
			var validation dto.ValidateExpressionResponse
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &validation))
			require.True(t, validation.Valid, validation.Error)
		}
		return got
	}
	got := get("probe_debts", probeMovement{})
	require.Equal(t, []dto.PolicyRuleField{
		{Name: "lineId", Type: "string"}, {Name: "recorderId", Type: "string"}, {Name: "recorderType", Type: "string"},
		{Name: "recorderVersion", Type: "int"}, {Name: "period", Type: "timestamp", Label: "Период"},
		{Name: "recordType", Type: "string", Label: "Вид движения"}, {Name: "createdAt", Type: "timestamp"},
		{Name: "organizationId", Type: "string", Label: "Организация"}, {Name: "units", Type: "string", Label: "Количество"},
	}, got.Fields)
	require.Equal(t, "", got.Sample["organizationId"])
	require.Equal(t, "0.0000", got.Sample["units"])
	// A flat catalog's doc. has no hierarchy fields: its metadata leaves them out.
	catalog := get("currency", currency.Currency{}, "parentId", "isFolder")
	for _, name := range []string{"parentId", "isFolder"} {
		require.NotContains(t, catalog.Sample, name)
		res := ruleRequest(router, http.MethodPost, "/rules/validate", `{"entityName":"currency","expression":"has(doc.`+name+`)"}`)
		require.Equal(t, 200, res.Code)
		var validation dto.ValidateExpressionResponse
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &validation))
		require.False(t, validation.Valid, name)
	}
	valid := func(entityName, expression string) bool {
		t.Helper()
		res := ruleRequest(router, http.MethodPost, "/rules/validate", `{"entityName":"`+entityName+`","expression":"`+expression+`"}`)
		require.Equal(t, 200, res.Code)
		var validation dto.ValidateExpressionResponse
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &validation))
		return validation.Valid
	}
	// items_only keeps parentId and has no isFolder.
	items := get("region_items", currency.Currency{}, "isFolder")
	require.Contains(t, items.Sample, "parentId")
	require.True(t, valid("region_items", "has(doc.parentId)"))
	require.False(t, valid("region_items", "has(doc.isFolder)"))
	// A rule for every entity knows a field some entity has, and no field none has.
	require.True(t, valid("*", "has(doc.parentId)"))
	require.False(t, valid("*", "has(doc.isFolder)"), "no registered catalog has groups")
	require.Contains(t, catalog.Sample, "isoCode")
	require.NotContains(t, catalog.Sample, "iso_code")
	require.NotContains(t, catalog.Sample, "computed")
	for _, key := range []string{"*", "missing"} {
		require.Equal(t, 400, ruleRequest(router, http.MethodGet, "/rules/fields/"+key, "").Code)
	}
}

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}
