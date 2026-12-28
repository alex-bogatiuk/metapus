package repair_request_test

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func sample() *request.RepairRequest {
	return &request.RepairRequest{Document: entity.NewDocument(), ClientName: " Иван ", Phone: "+7 900 000 00 01", Model: "Golf", VIN: "w-999999",
		Reasons: []request.Reason{{LineID: id.New(), Complaint: " Стук спереди "}},
		Lines:   []request.Line{{LineID: id.New(), ItemID: id.New(), ItemKind: item.Service, Quantity: types.Quantity(types.QuantityScale), Price: 1000, Decision: request.Agreed}},
	}
}

func TestEstimateValidation(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		change func(*request.RepairRequest)
	}{
		{"no name", func(r *request.RepairRequest) { r.ClientName = " " }},
		{"no phone", func(r *request.RepairRequest) { r.Phone = "--" }},
		{"no model", func(r *request.RepairRequest) { r.Model = "" }},
		{"invalid VIN", func(r *request.RepairRequest) { r.VIN = "W0I" }},
		{"late arrival", func(r *request.RepairRequest) {
			r.PlannedAt = new(time.Now())
			r.DueAt = new(r.PlannedAt.Add(-time.Hour))
		}},
		{"empty reason", func(r *request.RepairRequest) { r.Reasons[0].Complaint = " " }},
		{"duplicate code", func(r *request.RepairRequest) { r.Reasons = append(r.Reasons, r.Reasons[0]) }},
		{"absent reason", func(r *request.RepairRequest) { r.Lines[0].ReasonCode = 90 }},
		{"zero quantity", func(r *request.RepairRequest) { r.Lines[0].Quantity = 0 }},
		{"negative price", func(r *request.RepairRequest) { r.Lines[0].Price = -1 }},
		{"refusal without a reason", func(r *request.RepairRequest) { r.Lines[0].Decision = request.Declined }},
		{"missing agreed price", func(r *request.RepairRequest) { r.Lines[0].Price = 0 }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := sample()
			require.NoError(t, r.AssignReasons(nil))
			tt.change(r)
			require.Error(t, r.Validate(t.Context()))
		})
	}
}

func TestReasonIdentityAndDraft(t *testing.T) {
	t.Parallel()
	r := sample()
	require.NoError(t, r.AssignReasons(nil))
	require.NoError(t, r.Validate(t.Context()))
	require.Equal(t, "W999999", r.VIN)
	require.Equal(t, "Стук спереди", r.Reasons[0].Complaint)
	require.Equal(t, 1, r.Lines[0].ReasonCode)
	changed := sample()
	changed.Reasons[0].ReasonCode = 1
	require.Error(t, changed.AssignReasons(r))
	changed.Reasons[0].LineID = r.Reasons[0].LineID
	changed.Reasons[0].ReasonCode = 2
	require.Error(t, changed.AssignReasons(r))
	p := request.Reception{RequestID: r.ID, Version: r.Version, CustomerID: id.New(), VehicleID: id.New()}
	r.Lines[0].Decision = request.Pending
	_, _, err := r.Draft(p)
	require.Error(t, err)
	r.Lines[0].Decision = request.Agreed
	r.Lines[0].ItemKind = item.Goods
	_, _, err = r.Draft(p)
	require.Error(t, err)
	r.WarehouseID = new(id.New())
	o, origins, err := r.Draft(p)
	require.NoError(t, err)
	require.Len(t, o.Goods, 1)
	require.NotEqual(t, r.Lines[0].LineID, o.Goods[0].LineID)
	require.Equal(t, []request.Origin{{Source: r.Lines[0].LineID, Target: o.Goods[0].LineID}}, origins)
	r.MarkDeleted()
	_, _, err = r.Draft(p)
	require.Error(t, err)
}

func TestEstimateVersionsAndAnswers(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	stored := sample()
	require.NoError(t, stored.AssignReasons(nil))
	stored.Lines[0].Decision = ""
	stored.Decide(nil, first)
	require.Equal(t, 1, stored.EstimateVersion)
	require.Equal(t, request.Pending, stored.Lines[0].Decision)
	require.Nil(t, stored.Lines[0].DecidedAt)

	edit := func(from *request.RepairRequest) *request.RepairRequest {
		next := *from
		next.Lines, next.Reasons = slices.Clone(from.Lines), slices.Clone(from.Reasons)
		return &next
	}
	// An answer is given on the version the client has read.
	answered := edit(stored)
	answered.Lines[0].Decision = request.Declined
	answered.Decide(stored, first)
	require.Equal(t, 1, answered.EstimateVersion)
	require.Equal(t, first, *answered.Lines[0].DecidedAt)
	again := edit(answered)
	again.Phone = "+7 900 000 00 02"
	again.Decide(answered, first.Add(time.Hour))
	require.Equal(t, 1, again.EstimateVersion)
	require.Equal(t, first, *again.Lines[0].DecidedAt)

	for name, change := range map[string]func(*request.RepairRequest){
		"price":    func(r *request.RepairRequest) { r.Lines[0].Price++ },
		"quantity": func(r *request.RepairRequest) { r.Lines[0].Quantity++ },
		"item":     func(r *request.RepairRequest) { r.Lines[0].ItemID = id.New() },
		"currency": func(r *request.RepairRequest) { r.CurrencyID = id.New() },
		"source":   func(r *request.RepairRequest) { r.Reasons[0].Source = "inspection" },
		"no lines": func(r *request.RepairRequest) { r.Lines = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			next := edit(answered)
			change(next)
			next.Decide(answered, first.Add(time.Hour))
			require.Equal(t, 2, next.EstimateVersion)
		})
	}
}

func TestEstimateGrowsAfterReception(t *testing.T) {
	t.Parallel()
	stored := sample()
	require.NoError(t, stored.AssignReasons(nil))
	moved := map[id.ID]id.ID{stored.Lines[0].LineID: id.New()}
	edit := func(change func(*request.RepairRequest)) error {
		next := *stored
		next.Lines = slices.Clone(stored.Lines)
		change(&next)
		return next.Grow(stored, moved)
	}
	require.NoError(t, edit(func(r *request.RepairRequest) {
		r.Lines = append(r.Lines, request.Line{LineID: id.New(), ItemID: id.New(), Decision: request.Agreed})
	}))
	require.Error(t, edit(func(r *request.RepairRequest) { r.Lines[0].Price++ }))
	require.Error(t, edit(func(r *request.RepairRequest) { r.Lines[0].Decision = request.Declined }))
	require.Error(t, edit(func(r *request.RepairRequest) { r.Lines = nil }))
	require.Error(t, edit(func(r *request.RepairRequest) { r.CurrencyID = id.New() }))
	require.Error(t, edit(func(r *request.RepairRequest) { r.Lines[0].RecommendationID = new(id.New()) }))
	require.Error(t, edit(func(r *request.RepairRequest) {
		r.Reasons = slices.Clone(stored.Reasons)
		r.Reasons[0].RecommendationID = new(id.New())
	}))
}

func TestRecommendationsOfARequest(t *testing.T) {
	t.Parallel()
	r := sample()
	work, advice := id.New(), id.New()
	r.Lines[0].RecommendationID, r.Reasons[0].RecommendationID = &work, &advice
	require.NoError(t, r.AssignReasons(nil))
	require.Equal(t, request.FromRecommendation, r.Reasons[0].Source)
	links, err := r.Links()
	require.NoError(t, err)
	require.Len(t, links, 2)
	require.Equal(t, r.Lines[0].ItemID, links[work].ItemID())
	require.True(t, id.IsNil(links[advice].ItemID()), "a reason takes any work")

	r.Lines[0].RecommendationID = &advice
	_, err = r.Links()
	require.Error(t, err, "one recommendation is carried out once")
}

// Put off work keeps no reason of a refusal and is an answer like any other.
func TestDeferredLine(t *testing.T) {
	t.Parallel()
	r := sample()
	require.NoError(t, r.AssignReasons(nil))
	r.Lines[0].Decision, r.Lines[0].RefusalReasonID = request.Deferred, new(id.New())
	require.NoError(t, r.Validate(t.Context()))
	require.Nil(t, r.Lines[0].RefusalReasonID)
	r.Decide(nil, time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC))
	require.NotNil(t, r.Lines[0].DecidedAt)
	require.Equal(t, request.Deferred, r.Lines[0].Decision)
}
