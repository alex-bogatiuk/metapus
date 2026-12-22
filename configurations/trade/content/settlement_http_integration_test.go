//go:build integration

package content_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/handlers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func settlementDocumentDefinitions() []entity.Definition {
	return []entity.Definition{customer_order.Definition, goods_issue.Definition, goods_receipt.Definition}
}

func (f *stockFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.db.Pool.Exec(f.ctx, sql, args...)
	require.NoError(t, err)
}

func (f *stockFixture) addOrganization(t *testing.T, code string) id.ID {
	t.Helper()
	organization := id.New()
	f.exec(t, `INSERT INTO cat_organizations (id, code, name) VALUES ($1, $2, $2)`, organization, code)
	return organization
}

func (f *stockFixture) addCounterparty(t *testing.T, code string) id.ID {
	t.Helper()
	counterparty := id.New()
	f.exec(t, `INSERT INTO cat_counterparties (id, code, name) VALUES ($1, $2, $2)`, counterparty, code)
	return counterparty
}

func (f *stockFixture) addContract(t *testing.T, counterparty id.ID, kind string, currency *id.ID) id.ID {
	t.Helper()
	contract := id.New()
	f.exec(t, `INSERT INTO cat_contracts (id, code, name, counterparty_id, type, currency_id)
		VALUES ($1, $2, 'Договор', $3, $4, $5)`, contract, id.Compact(contract)[16:], counterparty, kind, currency)
	return contract
}

func (f *stockFixture) addCurrency(t *testing.T) id.ID {
	t.Helper()
	currency := id.New()
	f.exec(t, `INSERT INTO cat_currencies (id, code, name, iso_code, symbol, decimal_places, minor_multiplier)
		VALUES ($1, 'USD', 'Доллар', 'USD', '$', 2, 100)`, currency)
	return currency
}

func (f *stockFixture) fundIssues(t *testing.T) {
	t.Helper()
	f.stockUp(t, f.organization)
}

// stockUp puts goods an organization may sell into its stock, at no debt.
func (f *stockFixture) stockUp(t *testing.T, organization id.ID) {
	t.Helper()
	receipt := f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(50)}, goods_receipt.GoodsLine{ItemID: f.pads, Quantity: pieces(50)})
	receipt.OrganizationID = &organization
	require.NoError(t, f.post(receipt))
}

func documentPath(def entity.Definition) string { return "/document/" + def.Route }

func (f *stockFixture) documentBody(def entity.Definition, number string) map[string]any {
	body := map[string]any{
		"number": number, "date": "2026-11-25T10:00:00Z", "warehouseId": f.warehouse, "currencyId": f.currency,
		"goods": []map[string]any{{"itemId": f.oil, "quantity": 1, "price": "120", "amount": "120"}},
	}
	if def.Key == goods_receipt.Definition.Key {
		body["supplierId"] = f.supplier
	} else {
		body["customerId"] = f.supplier
	}
	return body
}

func (f *stockFixture) documentDeps(t *testing.T) (v1.DocumentDeps, *readaccess.Service) {
	t.Helper()
	meta := v1.BuildReadRegistry(f.reg)
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	return v1.DocumentDeps{
		BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.Noop(), PostingEngine: f.engine, PolicyEngine: policies,
		MovementProviders: f.movements, MovementRefResolver: postgres.NewRefResolverRepo(meta),
	}, postgres.NewAuthorizedReadService(meta, policies)
}

func (f *stockFixture) settlementRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	deps, reads := f.documentDeps(t)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		c.Request = c.Request.WithContext(readaccess.WithService(ctx, reads))
		permissions := appctx.GetUser(ctx).Permissions
		set := make(map[string]struct{}, len(permissions))
		for _, permission := range permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Next()
	}, middleware.ErrorHandler())
	for _, document := range f.reg.Documents() {
		v1.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()), document.Build(deps),
			document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}
	return router
}

func callDocument(t *testing.T, router *gin.Engine, ctx context.Context, method, path string, body map[string]any, want int) map[string]any {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, want, rec.Code, rec.Body.String())
	var response map[string]any
	if rec.Body.Len() > 0 {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	}
	return response
}

func (f *stockFixture) storedOrganization(t *testing.T, def entity.Definition, documentID string) id.ID {
	t.Helper()
	var organization id.ID
	require.NoError(t, f.db.Pool.QueryRow(f.ctx, "SELECT organization_id FROM "+def.Table+" WHERE id = $1", documentID).Scan(&organization))
	return organization
}

func expectOrganization(t *testing.T, out map[string]any, want id.ID) {
	t.Helper()
	require.Equal(t, want.String(), out["organizationId"])
}

func TestDocumentsTakeTheDefaultOrganization(t *testing.T) {
	f := newStockFixture(t)
	f.fundIssues(t)
	other := f.addOrganization(t, "ORG-B")
	f.stockUp(t, other)
	marked := f.addOrganization(t, "ORG-M")
	f.exec(t, `UPDATE cat_organizations SET is_default = TRUE, deletion_mark = TRUE WHERE id = $1`, marked)
	router := f.settlementRouter(t)

	for _, def := range settlementDocumentDefinitions() {
		t.Run(def.Key, func(t *testing.T) {
			path := documentPath(def)
			tests := []struct {
				name string
				give map[string]any
				want int
				code string
				org  id.ID
			}{
				{name: "omitted", want: 201, org: f.organization},
				{name: "null", give: map[string]any{"organizationId": nil}, want: 201, org: f.organization},
				{name: "explicit", give: map[string]any{"organizationId": other}, want: 201, org: other},
				{name: "empty UUID string", give: map[string]any{"organizationId": ""}, want: 400},
				{name: "deletion marked", give: map[string]any{"organizationId": marked}, want: 422, code: settlement_parties.CodeInvalidOrganization},
				{name: "unknown", give: map[string]any{"organizationId": id.New()}, want: 422, code: settlement_parties.CodeInvalidOrganization},
				{name: "zero contract", give: map[string]any{"contractId": id.Nil()}, want: 400, code: apperror.CodeValidation},
			}
			for _, post := range []bool{false, true} {
				for _, tt := range tests {
					t.Run(fmt.Sprintf("postImmediately=%t/%s", post, tt.name), func(t *testing.T) {
						body := f.documentBody(def, fmt.Sprintf("C%t-%s", post, strings.ReplaceAll(tt.name, " ", "-")))
						for key, value := range tt.give {
							body[key] = value
						}
						body["postImmediately"] = post
						out := callDocument(t, router, f.ctx, http.MethodPost, path, body, tt.want)
						if tt.want == 201 {
							expectOrganization(t, out, tt.org)
							require.Equal(t, post, out["posted"])
							require.Equal(t, tt.org, f.storedOrganization(t, def, out["id"].(string)))
						}
						if tt.code != "" {
							require.Equal(t, tt.code, out["code"])
						}
						if tt.name == "zero contract" {
							require.Equal(t, "contract_id", out["details"].(map[string]any)["field"])
						}
						if tt.name == "empty UUID string" {
							require.NotContains(t, fmt.Sprint(out), "Укажите организацию")
						}
					})
				}

				f.exec(t, `UPDATE cat_organizations SET is_default = FALSE WHERE id = $1`, f.organization)
				body := f.documentBody(def, "no-default")
				body["postImmediately"] = post
				out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 400)
				require.Contains(t, fmt.Sprint(out), "Укажите организацию")

				f.exec(t, `UPDATE cat_organizations SET is_default = TRUE WHERE id IN ($1, $2)`, f.organization, other)
				body["organizationId"] = nil
				out = callDocument(t, router, f.ctx, http.MethodPost, path, body, 422)
				require.Equal(t, settlement_parties.CodeMultipleDefaultOrganizations, out["code"])
				body["organizationId"], body["number"] = other, fmt.Sprintf("explicit-%t", post)
				out = callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
				expectOrganization(t, out, other)
				f.exec(t, `UPDATE cat_organizations SET is_default = FALSE WHERE id = $1`, other)

				// PUT updates the draft, while /repost replaces the posted document.
				documentID := out["id"].(string)
				updatePath := path + "/" + documentID
				if post {
					updatePath += "/repost"
				}
				body["version"] = out["version"]
				delete(body, "postImmediately")
				for _, mode := range []string{"omitted", "null", "empty"} {
					switch mode {
					case "omitted":
						delete(body, "organizationId")
					case "null":
						body["organizationId"] = nil
					case "empty":
						body["organizationId"] = ""
					}
					out = callDocument(t, router, f.ctx, http.MethodPut, updatePath, body, 400)
					if mode != "empty" {
						require.Contains(t, fmt.Sprint(out), "Укажите организацию")
					}
					require.Equal(t, other, f.storedOrganization(t, def, documentID))
				}
				body["organizationId"] = f.organization
				out = callDocument(t, router, f.ctx, http.MethodPut, updatePath, body, 200)
				expectOrganization(t, out, f.organization)
			}
		})
	}

	t.Run("service", func(t *testing.T) {
		deps, _ := f.documentDeps(t)
		order := f.order(customer_order.GoodsLine{ItemID: f.oil, Quantity: pieces(1)})
		order.Number = "service-order"
		checkOrganizationService(t, f, deps, customer_order.Definition, order, &order.OrganizationID, other)
		issue := f.issue(goods_issue.GoodsLine{ItemID: f.oil, Quantity: pieces(1)})
		issue.Number = "service-issue"
		checkOrganizationService(t, f, deps, goods_issue.Definition, issue, &issue.OrganizationID, other)
		receipt := f.receipt(goods_receipt.GoodsLine{ItemID: f.oil, Quantity: pieces(1)})
		receipt.Number = "service-receipt"
		checkOrganizationService(t, f, deps, goods_receipt.Definition, receipt, &receipt.OrganizationID, other)
	})
}

func checkOrganizationService[T entity.DefinitionProvider, PT registry.DocumentModel[T]](t *testing.T, f *stockFixture,
	deps v1.DocumentDeps, def entity.Definition, doc PT, organization **id.ID, other id.ID,
) {
	t.Helper()
	var service *domain.BaseDocumentService[PT]
	for _, registration := range f.reg.Documents() {
		if registration.EntityDefinition().Key != def.Key {
			continue
		}
		configurable := registration.(interface {
			Configure(func(*domain.BaseDocumentService[PT])) *registry.AutoDocument[T, PT]
		})
		configurable.Configure(func(s *domain.BaseDocumentService[PT]) { service = s })
		registration.Build(deps)
		break
	}
	require.NotNil(t, service)

	*organization = new(id.Nil())
	require.NoError(t, service.Create(f.ctx, doc))
	require.Equal(t, f.organization, **organization)

	// Missing organizations are rejected on the first stored version as well
	// as on later versions, even though PostAndSave calls BeforeCreate.
	require.Equal(t, 1, doc.GetVersion())
	*organization = nil
	err := service.PostAndSave(f.ctx, doc)
	require.Equal(t, 400, apperror.GetHTTPStatus(err))
	require.ErrorContains(t, err, "Укажите организацию")
	require.Nil(t, *organization)

	*organization = &other
	require.NoError(t, service.Update(f.ctx, doc))
	require.Greater(t, doc.GetVersion(), 1)
	for _, save := range []func(context.Context, PT) error{service.Update, service.UpdateAndRepost, service.PostAndSave} {
		*organization = nil
		err := save(f.ctx, doc)
		require.Equal(t, 400, apperror.GetHTTPStatus(err))
		require.ErrorContains(t, err, "Укажите организацию")
		require.Nil(t, *organization)
		require.Equal(t, other, f.storedOrganization(t, def, doc.GetID().String()))
	}
}
