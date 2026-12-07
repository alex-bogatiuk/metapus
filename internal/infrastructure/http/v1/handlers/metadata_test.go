package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestListEntitiesSummaryIncludesDocumentCapabilitiesAndActions(t *testing.T) {
	gin.SetMode(gin.TestMode)

	caps := metadata.DocumentCapabilities{List: true, Read: true}
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{
		Key:         "withdrawal_request",
		Name:        "WithdrawalRequest",
		Type:        metadata.TypeDocument,
		RoutePrefix: "withdrawal-request",
		Presentation: metadata.Presentation{
			Singular: "Заявка на вывод",
			Plural:   "Заявки на вывод",
		},
		Capabilities:   &caps,
		ReadPermission: "document:withdrawal_request:read",
		Actions: []metadata.EntityActionDef{
			{
				Key:        "approve",
				Label:      "Утвердить",
				Method:     "POST",
				Path:       "/:id/approve",
				Scope:      metadata.EntityActionScopeItem,
				Permission: "document:withdrawal_request:post",
			},
		},
	})

	router := gin.New()
	handler := NewMetadataHandler(reg)
	router.GET("/meta/entities", handler.ListEntitiesSummary)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/meta/entities", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", rec.Code)
	}

	var summaries []dto.EntitySummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &summaries); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("expected one summary, got %d", len(summaries))
	}
	if summaries[0].Capabilities == nil || !summaries[0].Capabilities.List || !summaries[0].Capabilities.Read || summaries[0].Capabilities.Create {
		t.Fatalf("unexpected capabilities: %#v", summaries[0].Capabilities)
	}
	if len(summaries[0].Actions) != 1 || summaries[0].Actions[0].Key != "approve" {
		t.Fatalf("unexpected actions: %#v", summaries[0].Actions)
	}
	if summaries[0].ReadPermission != "document:withdrawal_request:read" {
		t.Fatalf("navigation needs the read permission, got %q", summaries[0].ReadPermission)
	}
}

func TestEntitiesSummaryCarriesOption(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Key: "with_option", Name: "WithOption", Type: metadata.TypeCatalog, Option: "optional"})
	reg.Register(metadata.EntityDef{Key: "plain", Name: "Plain", Type: metadata.TypeDocument})
	h := NewMetadataHandler(reg)
	router := gin.New()
	router.GET("/meta/entities", h.ListEntitiesSummary)
	router.GET("/meta/:name", h.GetEntity)

	read := func(path string) []byte {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		return rec.Body.Bytes()
	}
	check := func(item map[string]any) {
		t.Helper()
		if item["key"] == "with_option" {
			require.Equal(t, "optional", item["option"])
		} else {
			require.Equal(t, "plain", item["key"])
			require.NotContains(t, item, "option")
		}
	}
	var summaries []map[string]any
	require.NoError(t, json.Unmarshal(read("/meta/entities"), &summaries))
	require.Len(t, summaries, 2)
	require.NotEqual(t, summaries[0]["key"], summaries[1]["key"])
	for _, summary := range summaries {
		check(summary)
	}
	for name, key := range map[string]string{"WithOption": "with_option", "Plain": "plain"} {
		var item map[string]any
		require.NoError(t, json.Unmarshal(read("/meta/"+name), &item))
		require.Equal(t, key, item["key"])
		check(item)
	}
}
