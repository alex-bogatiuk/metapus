package content

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type shelf struct {
	Name     string         `json:"name"`
	Quantity types.Quantity `json:"quantity"`
}
type locationStock struct {
	WarehouseID id.ID          `json:"warehouseId"`
	Warehouse   string         `json:"warehouse"`
	Quantity    types.Quantity `json:"quantity"`
	Free        types.Quantity `json:"free"`
	Bins        []shelf        `json:"bins,omitempty"`
}
type previous struct {
	Date     time.Time      `json:"date"`
	Quantity types.Quantity `json:"quantity"`
}
type place struct{ item, warehouse id.ID }

func availability(ctx context.Context, reads *readaccess.Service, org id.ID, items []id.ID) (map[id.ID][]locationStock, error) {
	if len(items) == 0 || id.IsNil(org) || !parts_repo.MayReadBalances(ctx, reads, "stock", org, "customer_order_id") || reads.RequireFields(ctx, "warehouse", "name") != nil {
		return nil, nil
	}
	filter := accumulation.Filter{"organization_id": org, "item_id": items}
	balances, err := stock.Register.Balances(ctx, filter)
	if err != nil {
		return nil, err
	}
	ids := make([]id.ID, 0, len(balances))
	all := make(map[place]locationStock, len(balances))
	for _, b := range balances {
		key := place{b.ItemID, b.WarehouseID}
		row := all[key]
		row.WarehouseID = b.WarehouseID
		row.Quantity += b.Quantity
		if b.CustomerOrderID == stock.Free() {
			row.Free += b.Quantity
		}
		all[key] = row
		ids = append(ids, b.WarehouseID)
	}
	names, err := parts_repo.Names(ctx, reads, "warehouse", ids)
	if err != nil {
		return nil, err
	}
	if parts_repo.MayReadBalances(ctx, reads, "bin_stock", org, "bin_id") && reads.RequireFields(ctx, "storage_bin", "name") == nil {
		bins, err := bin_stock.Register.Balances(ctx, filter)
		if err != nil {
			return nil, err
		}
		keys := make([]id.ID, 0, len(bins))
		for _, b := range bins {
			if !id.IsNil(b.BinID) {
				keys = append(keys, b.BinID)
			}
		}
		labels, err := parts_repo.Names(ctx, reads, "storage_bin", keys)
		if err != nil {
			return nil, err
		}
		for _, b := range bins {
			if labels[b.BinID] == "" || b.Quantity == 0 {
				continue
			}
			key := place{b.ItemID, b.WarehouseID}
			row := all[key]
			row.Bins = append(row.Bins, shelf{labels[b.BinID], b.Quantity})
			all[key] = row
		}
	}
	out := make(map[id.ID][]locationStock, len(items))
	for key, r := range all {
		if r.Warehouse = names[key.warehouse]; r.Warehouse == "" || r.Quantity == 0 {
			continue
		}
		slices.SortFunc(r.Bins, func(a, b shelf) int { return cmp.Compare(a.Name, b.Name) })
		out[key.item] = append(out[key.item], r)
	}
	for _, rows := range out {
		slices.SortFunc(rows, func(a, b locationStock) int { return cmp.Compare(a.Warehouse, b.Warehouse) })
	}
	return out, nil
}
