package handlers

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
)

// A rule over a register applies to reading only: one that names another
// action would never apply, so it is refused when saved.
func TestRegisterRuleIsReadOnly(t *testing.T) {
	h := (&PolicyRuleHandler{}).WithReadOnlyEntities(func(entity string) bool { return entity == "stock" })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	rule := func(entity string, actions ...string) *security_profile.PolicyRule {
		return &security_profile.PolicyRule{Name: "r", EntityName: entity, Expression: "true", Effect: "deny", Actions: actions}
	}
	require.NoError(t, h.validate(c, rule("stock", "read")))
	require.Error(t, h.validate(c, rule("stock", "update")))
	require.Error(t, h.validate(c, rule("stock", "read", "update")))
	require.Error(t, h.validate(c, rule("stock", "*")))
	require.NoError(t, h.validate(c, rule("customer_order", "update")), "a document keeps every action")
}
