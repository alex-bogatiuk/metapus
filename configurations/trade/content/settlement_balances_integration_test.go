//go:build integration

package content_test

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func settlementKey(organization, counterparty, contract, currency id.ID) accumulation.Filter {
	return accumulation.Filter{
		"organization_id": organization, "counterparty_id": counterparty, "contract_id": contract, "currency_id": currency,
	}
}

// buyerDebt is what the buyer owes in all: the debts less the advances.
func (f *stockFixture) buyerDebt(t *testing.T, key accumulation.Filter) types.MinorUnits {
	t.Helper()
	rows, err := customer_settlements.Register.Balances(f.ctx, key)
	require.NoError(t, err)
	var debt types.MinorUnits
	for _, row := range rows {
		debt += row.Amount
	}
	return debt
}

func (f *stockFixture) supplierDebt(t *testing.T, key accumulation.Filter) types.MinorUnits {
	t.Helper()
	rows, err := supplier_settlements.Register.Balances(f.ctx, key)
	require.NoError(t, err)
	var debt types.MinorUnits
	for _, row := range rows {
		debt += row.Amount
	}
	return debt
}

func TestGoodsIssueOwesThePayer(t *testing.T) {
	f := newStockFixture(t)
	f.fundIssues(t)
	payer := f.addCounterparty(t, "PAYER")
	contract := f.addContract(t, payer, settlement_parties.Sale, nil)
	otherOrganization := f.addOrganization(t, "ORG-B")
	f.stockUp(t, otherOrganization)
	usd := f.addCurrency(t)
	router := f.settlementRouter(t)
	def := goods_issue.Definition
	tests := []struct {
		name            string
		org, currency   id.ID
		payer, contract *id.ID
		wantParty       id.ID
		want            types.MinorUnits
	}{
		{name: "customer without contract", org: f.organization, currency: f.currency, wantParty: f.supplier, want: 230},
		{name: "separate payer with contract", org: f.organization, currency: f.currency, payer: &payer, contract: &contract, wantParty: payer, want: 570},
		{name: "same payer and contract in another organization", org: otherOrganization, currency: f.currency, payer: &payer, contract: &contract, wantParty: payer, want: 660},
		{name: "same payer and contract in another currency", org: f.organization, currency: usd, payer: &payer, contract: &contract, wantParty: payer, want: 900},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := f.documentBody(def, fmt.Sprintf("settlements-%d", i))
			body["organizationId"], body["currencyId"], body["payerId"], body["contractId"] = tt.org, tt.currency, tt.payer, tt.contract
			body["postImmediately"] = true
			body["goods"] = []map[string]any{
				{"itemId": f.oil, "quantity": 1, "amount": "110"},
				{"itemId": f.pads, "quantity": 2, "amount": strconv.FormatInt(int64(tt.want-110), 10)},
			}
			out := callDocument(t, router, f.ctx, http.MethodPost, documentPath(def), body, 201)
			require.Equal(t, true, out["posted"])
			docID := id.MustParse(out["id"].(string))
			records, err := sales.Register.Movements(f.ctx, docID)
			require.NoError(t, err)
			require.Len(t, records, 2)
			for _, row := range records {
				require.Equal(t, f.supplier, row.CustomerID)
			}
		})
	}
	rows, err := customer_settlements.Register.Balances(f.ctx, nil)
	require.NoError(t, err)
	require.Len(t, rows, len(tests))
	for _, tt := range tests {
		key := settlementKey(tt.org, tt.wantParty, customer_settlements.ContractOf(tt.contract), tt.currency)
		require.Equal(t, tt.want, f.buyerDebt(t, key), tt.name)
	}
}

func TestGoodsReceiptOwesTheSupplier(t *testing.T) {
	f := newStockFixture(t)
	contract := f.addContract(t, f.supplier, settlement_parties.Supply, &f.currency)
	otherOrganization := f.addOrganization(t, "ORG-B")
	router, def := f.settlementRouter(t), goods_receipt.Definition
	tests := []struct {
		name     string
		org      id.ID
		contract *id.ID
		want     types.MinorUnits
	}{
		{name: "without contract", org: f.organization, want: 310},
		{name: "with supply contract", org: f.organization, contract: &contract, want: 420},
		{name: "same supplier and contract in another organization", org: otherOrganization, contract: &contract, want: 810},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := f.documentBody(def, fmt.Sprintf("settlements-%d", i))
			body["organizationId"], body["contractId"], body["postImmediately"] = tt.org, tt.contract, true
			body["goods"] = []map[string]any{
				{"itemId": f.oil, "quantity": 2, "amount": "100"},
				{"itemId": f.pads, "quantity": 1, "amount": strconv.FormatInt(int64(tt.want-100), 10)},
			}
			out := callDocument(t, router, f.ctx, http.MethodPost, documentPath(def), body, 201)
			require.Equal(t, true, out["posted"])
		})
	}
	rows, err := supplier_settlements.Register.Balances(f.ctx, nil)
	require.NoError(t, err)
	require.Len(t, rows, len(tests))
	for _, tt := range tests {
		key := settlementKey(tt.org, f.supplier, customer_settlements.ContractOf(tt.contract), f.currency)
		require.Equal(t, tt.want, f.supplierDebt(t, key), tt.name)
	}
}

func TestSettlementsFollowRepostAndUnpost(t *testing.T) {
	f := newStockFixture(t)
	f.fundIssues(t)
	newPayer := f.addCounterparty(t, "PAYER")
	newOrganization := f.addOrganization(t, "ORG-B")
	f.stockUp(t, newOrganization)
	router := f.settlementRouter(t)
	tests := []struct {
		def      entity.Definition
		kind     string
		newParty id.ID
		debt     func(*testing.T, accumulation.Filter) types.MinorUnits
	}{
		{def: goods_issue.Definition, kind: settlement_parties.Sale, newParty: newPayer, debt: f.buyerDebt},
		{def: goods_receipt.Definition, kind: settlement_parties.Supply, newParty: f.supplier, debt: f.supplierDebt},
	}
	for _, tt := range tests {
		t.Run(tt.def.Key, func(t *testing.T) {
			def := tt.def
			oldContract := f.addContract(t, f.supplier, tt.kind, &f.currency)
			newContract := f.addContract(t, tt.newParty, tt.kind, &f.currency)
			oldKey := settlementKey(f.organization, f.supplier, oldContract, f.currency)
			newKey := settlementKey(newOrganization, tt.newParty, newContract, f.currency)
			path := documentPath(def)
			firstBody := f.documentBody(def, "first")
			firstBody["contractId"], firstBody["postImmediately"] = oldContract, true
			first := callDocument(t, router, f.ctx, http.MethodPost, path, firstBody, 201)
			secondBody := f.documentBody(def, "second")
			secondBody["contractId"], secondBody["postImmediately"] = oldContract, true
			second := callDocument(t, router, f.ctx, http.MethodPost, path, secondBody, 201)
			require.Equal(t, types.MinorUnits(240), tt.debt(t, oldKey))

			firstPath, secondPath := path+"/"+first["id"].(string), path+"/"+second["id"].(string)
			delete(firstBody, "postImmediately")
			firstBody["organizationId"], firstBody["version"] = f.organization, first["version"]
			firstBody["goods"] = []map[string]any{{"itemId": f.oil, "quantity": 1, "amount": "260"}}
			reposted := callDocument(t, router, f.ctx, http.MethodPut, firstPath+"/repost", firstBody, 200)
			require.Equal(t, types.MinorUnits(380), tt.debt(t, oldKey))

			// Remove the other document's contribution before replacing the
			// first document's dimensions.
			callDocument(t, router, f.ctx, http.MethodPost, secondPath+"/unpost", nil, 200)
			require.Equal(t, types.MinorUnits(260), tt.debt(t, oldKey))
			firstBody["organizationId"], firstBody["contractId"], firstBody["version"] = newOrganization, newContract, reposted["version"]
			if def.Key == goods_issue.Definition.Key {
				firstBody["payerId"] = newPayer
			}
			callDocument(t, router, f.ctx, http.MethodPut, firstPath+"/repost", firstBody, 200)
			require.Zero(t, tt.debt(t, oldKey))
			require.Equal(t, types.MinorUnits(260), tt.debt(t, newKey))

			callDocument(t, router, f.ctx, http.MethodPost, firstPath+"/unpost", nil, 200)
			require.Zero(t, tt.debt(t, newKey))
			require.Zero(t, tt.debt(t, oldKey))
		})
	}
}
