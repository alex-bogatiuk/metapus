package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// A rule names document fields by their API (JSON) names only. Any other
// name would be missing when the rule runs, and a rule that fails to
// evaluate denies, so saving it is refused.
func TestPolicyRuleNamesDocumentFieldsByJSONName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := metadata.NewRegistry()
	def := metadata.Inspect(currency.Currency{}, "Currency", metadata.TypeCatalog)
	def.Key = "currency"
	reg.Register(def)
	// A register's fields are named by column in /meta and reports.
	reg.Register(metadata.EntityDef{Name: "probe_debts", Key: "probe_debts", Type: metadata.TypeRegister,
		Register: &metadata.RegisterMeta{}, ReadModel: probeMovement{}})
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	// No repository: a refused rule never reaches it.
	h := handlers.NewPolicyRuleHandler(nil, engine, nil, reg)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.POST("/rules/validate", h.ValidateExpression)
	router.POST("/profiles/:profileId/rules", h.Create)
	post := func(path, body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		return response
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
	valid, message := validate("probe_debts", "doc.counterparty_id != '' && doc.record_type == 'expense'")
	require.True(t, valid, message)
	valid, _ = validate("probe_debts", "doc.counterpartyId != ''")
	require.False(t, valid, "a register's field is named by its column")

	valid, _ = validate("*", "doc.isoCode == 'USD'")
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
	valid, message = validate("", "doc.iso_code == 'USD'")
	require.True(t, valid, "without an entity only the syntax is checked: %s", message)

	rule := func(expression string) string {
		return `{"name":"r","entityName":"currency","actions":["read"],"effect":"deny","expression":` + quote(expression) + `}`
	}
	refused := post("/profiles/"+id.New().String()+"/rules", rule("doc.iso_code == 'USD'"))
	require.Equal(t, http.StatusBadRequest, refused.Code, refused.Body.String())
	require.Contains(t, refused.Body.String(), "iso_code")
}

type probeMovement struct {
	RecordType     string `db:"record_type" json:"recordType"`
	CounterpartyID string `db:"counterparty_id" json:"counterpartyId"`
}

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}
