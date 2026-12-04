//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestContractMustSuitTheDocument(t *testing.T) {
	f := newStockFixture(t)
	f.fundIssues(t)
	payer := f.addCounterparty(t, "PAYER")
	usd := f.addCurrency(t)
	router := f.settlementRouter(t)

	for _, def := range settlementDocumentDefinitions() {
		t.Run(def.Key, func(t *testing.T) {
			kind, opposite := settlement_parties.Sale, settlement_parties.Supply
			if def.Key == goods_receipt.Definition.Key {
				kind, opposite = opposite, kind
			}
			valid := f.addContract(t, f.supplier, kind, &f.currency)
			marked := f.addContract(t, f.supplier, kind, &f.currency)
			f.exec(t, `UPDATE cat_contracts SET deletion_mark = TRUE WHERE id = $1`, marked)
			type contractCase struct {
				name  string
				give  id.ID
				payer *id.ID
				want  string
			}
			tests := []contractCase{
				{name: "belongs to someone else", give: f.addContract(t, payer, kind, &f.currency), want: settlement_parties.CodeInvalidContract},
				{name: "opposite kind", give: f.addContract(t, f.supplier, opposite, &f.currency), want: settlement_parties.CodeInvalidContract},
				{name: "different currency", give: f.addContract(t, f.supplier, kind, &usd), want: settlement_parties.CodeInvalidContract},
				{name: "marked for deletion", give: marked, want: settlement_parties.CodeInvalidContract},
				{name: "unknown", give: id.New(), want: settlement_parties.CodeInvalidContract},
				{name: "other kind", give: f.addContract(t, f.supplier, "other", &f.currency)},
				{name: "no currency", give: f.addContract(t, f.supplier, kind, nil)},
			}
			if kind == settlement_parties.Sale {
				tests = append(tests,
					contractCase{name: "customer contract with separate payer", give: valid, payer: &payer, want: settlement_parties.CodeInvalidContract},
					contractCase{name: "separate payer contract", give: f.addContract(t, payer, kind, &f.currency), payer: &payer},
				)
			}
			path := documentPath(def)
			for i, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					body := f.documentBody(def, fmt.Sprintf("contract-%d", i))
					body["organizationId"] = f.organization
					if tt.want != "" {
						// Save a valid draft first to exercise both write hooks.
						body["contractId"] = valid
						draft := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
						body["contractId"], body["version"] = tt.give, draft["version"]
						if tt.payer != nil {
							body["payerId"] = tt.payer
						}
						out := callDocument(t, router, f.ctx, http.MethodPut, path+"/"+draft["id"].(string), body, 422)
						require.Equal(t, tt.want, out["code"])
						delete(body, "version")
						body["number"] = fmt.Sprintf("invalid-contract-%d", i)
						out = callDocument(t, router, f.ctx, http.MethodPost, path, body, 422)
						require.Equal(t, tt.want, out["code"])
						return
					}
					body["contractId"], body["postImmediately"] = tt.give, true
					if tt.payer != nil {
						body["payerId"] = tt.payer
					}
					out := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
					require.Equal(t, true, out["posted"])
				})
			}

			t.Run("Post rechecks the saved draft", func(t *testing.T) {
				org := f.addOrganization(t, "POST-"+def.Key)
				for _, change := range []string{"contract marked", "contract reassigned", "organization marked"} {
					t.Run(change, func(t *testing.T) {
						contract := f.addContract(t, f.supplier, kind, &f.currency)
						body := f.documentBody(def, change)
						body["contractId"], body["organizationId"] = contract, org
						draft := callDocument(t, router, f.ctx, http.MethodPost, path, body, 201)
						require.Equal(t, false, draft["posted"])
						want := settlement_parties.CodeInvalidContract
						switch change {
						case "contract marked":
							f.exec(t, `UPDATE cat_contracts SET deletion_mark = TRUE WHERE id = $1`, contract)
						case "contract reassigned":
							f.exec(t, `UPDATE cat_contracts SET counterparty_id = $1 WHERE id = $2`, payer, contract)
						case "organization marked":
							f.exec(t, `UPDATE cat_organizations SET deletion_mark = TRUE WHERE id = $1`, org)
							want = settlement_parties.CodeInvalidOrganization
						}
						draftPath := path + "/" + draft["id"].(string)
						refused := callDocument(t, router, f.ctx, http.MethodPost, draftPath+"/post", nil, 422)
						require.Equal(t, want, refused["code"])
						after := callDocument(t, router, f.ctx, http.MethodGet, draftPath, nil, 200)
						require.Equal(t, false, after["posted"])
						require.Equal(t, draft["version"], after["version"])
					})
				}
			})
		})
	}
}

type extensionSettlementDocument struct {
	entity.Document
	parties settlement_parties.Parties
}

func (*extensionSettlementDocument) GetDocumentType() string { return "ExtensionSettlementDocument" }

func (d *extensionSettlementDocument) SettlementParties() settlement_parties.Parties {
	return d.parties
}

func TestSettlementPostingChecksOtherDocumentTypes(t *testing.T) {
	f := newStockFixture(t)
	other := f.addCounterparty(t, "OTHER")
	contract := f.addContract(t, other, settlement_parties.Sale, &f.currency)
	doc := &extensionSettlementDocument{
		Document: entity.NewDocument(),
		parties: settlement_parties.Parties{
			OrganizationID: &f.organization, ContractID: &contract, CounterpartyID: f.supplier,
			CurrencyID: f.currency, ContractKind: settlement_parties.Sale,
		},
	}

	err := f.post(doc)
	require.Equal(t, 422, apperror.GetHTTPStatus(err))
	require.Equal(t, settlement_parties.CodeInvalidContract, code(t, err))
	require.False(t, doc.IsPosted())
}
