package content

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/item_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/supplier_offers"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/selection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/contract_trade_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _pick = "part_pick"

type pickParams struct {
	Query          string             `json:"query" meta:"label:Запрос" binding:"max=500"`
	Brand          string             `json:"brand" meta:"label:Бренд" binding:"max=200"`
	VehicleID      id.ID              `json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	OrganizationID id.ID              `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID    id.ID              `json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	CustomerID     id.ID              `json:"customerId,omitempty" meta:"label:Покупатель,ref:counterparty"`
	ContractID     id.ID              `json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CurrencyID     id.ID              `json:"currencyId,omitempty" meta:"label:Валюта,ref:currency"`
	PriceTypeID    id.ID              `json:"priceTypeId,omitempty" meta:"label:Вид цен,ref:price_type"`
	VATMode        string             `json:"vatMode" meta:"label:НДС"`
	Date           time.Time          `json:"date,omitempty" meta:"label:Дата"`
	OrderID        id.ID              `json:"orderId,omitempty" meta:"label:Заказ,ref:customer_order"`
	WorkOrderID    id.ID              `json:"workOrderId,omitempty" meta:"label:Заказ-наряд,ref:work_order"`
	TargetPart     string             `json:"targetPart,omitempty" meta:"label:Раздел наряда"`
	WorkCode       int                `json:"workCode,omitempty" meta:"label:Код работы"`
	Version        int                `json:"version" meta:"label:Версия"`
	Cart           []selection.Choice `json:"cart" meta:"label:Корзина" binding:"max=60,dive"`
}
type desk struct {
	search            trade.ItemSearch
	create            func(context.Context, *item.Item) error
	orders            registry.DocumentOutput[customer_order.CustomerOrder, *customer_order.CustomerOrder]
	workOrders        registry.DocumentOutput[work_order.WorkOrder, *work_order.WorkOrder]
	workOrdersEnabled func(context.Context) (bool, error)
	visitRead         func(*work_order.WorkOrder) work_order_automotive.Reception
}
type orderSearch struct{ next trade.ItemSearch }

func (s orderSearch) Search(ctx context.Context, text string) ([]registry.ScanMatch, error) {
	found, err := s.next.Search(ctx, text)
	if err != nil || len(found) > 0 {
		return found, err
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok || reads.RequireFields(ctx, "item", "article", "normalized_article", "kind") != nil {
		return nil, nil
	}
	ids, err := parts_repo.ItemIDs(ctx, item_automotive.NormalizeArticle(text), "")
	if err != nil {
		return nil, err
	}
	for _, key := range ids {
		found = append(found, registry.ScanMatch{ItemID: key})
	}
	return found, nil
}
func registerDesk(reg *registry.Registry, visitRead func(*work_order.WorkOrder) work_order_automotive.Reception) {
	d := &desk{
		create:            registry.CatalogCreator[item.Item](reg, _pick),
		orders:            registry.DocumentOutputs[customer_order.CustomerOrder](reg, nil),
		workOrders:        registry.DocumentOutputs[work_order.WorkOrder](reg, trade.WorkOrders),
		workOrdersEnabled: registry.HoldOption(reg, trade.WorkOrders),
		visitRead:         visitRead,
	}
	registry.ReplacePoint(reg, trade.OrderSearch, func(next trade.ItemSearch) trade.ItemSearch { d.search = orderSearch{next}; return d.search })
	reg.RegisterProcessing(registry.Processing[pickParams]{
		Key: _pick, Label: "Подбор автозапчастей", Subsystem: "Продажи", Description: "Найдите запчасти, проверьте применяемость и перенесите корзину в заказ покупателя или заказ-наряд.",
		Commands: []processing.Command[pickParams]{
			{Key: "find", Label: "Найти на складе", Preview: d.preview(false)},
			{Key: "offers", Label: "Найти с предложениями поставщиков", Restricted: true, Preview: d.preview(true)},
			{Key: "transfer", Label: "Перенести в документ", Restricted: true, Run: d.transfer},
		},
	})
}

type terms struct {
	reads          *readaccess.Service
	order          *customer_order.CustomerOrder
	workOrder      *work_order.WorkOrder
	kind           price_type.Info
	model, trim    id.ID
	offers, prices bool
}

func perm(ctx context.Context, code string) bool {
	u := appctx.GetUser(ctx)
	return u != nil && (u.IsAdmin || slices.Contains(u.Permissions, code))
}
func ptr(key id.ID) *id.ID {
	if id.IsNil(key) {
		return nil
	}
	return &key
}
func uid(key *id.ID) id.ID {
	if key == nil {
		return id.Nil()
	}
	return *key
}
func (d *desk) terms(ctx context.Context, p pickParams, offers bool) (terms, error) {
	reads, ok := readaccess.FromContext(ctx)
	t := terms{reads: reads, offers: offers}
	if !ok || !perm(ctx, "processing:part_lookup:run") {
		return t, apperror.NewForbidden("Нет доступа к подбору")
	}
	if !id.IsNil(p.OrderID) && !id.IsNil(p.WorkOrderID) {
		return t, apperror.NewValidation("Выберите либо заказ покупателя, либо заказ-наряд")
	}
	if p.TargetPart != "" && p.TargetPart != "goods" && p.TargetPart != "materials" {
		return t, apperror.NewValidation("Укажите раздел заказ-наряда: goods или materials").WithDetail("field", "targetPart")
	}
	workMode := !id.IsNil(p.WorkOrderID)
	required := map[string][]string{
		"item":          {"name", "kind", "brand_id", "article", "normalized_article", "unit", "price_group_id"},
		"part_brand":    {"name"},
		"part_crosses":  {"brand_id", "article", "target_brand_id", "target_article", "kind", "priority", "source", "bilateral"},
		"part_fitments": {"brand_id", "article", "model_id", "trim_id", "fits", "note"},
	}
	if workMode {
		required["work_order"] = []string{"organization_id", "warehouse_id", "customer_id", "currency_id", "price_type_id", "vat_mode", "date", "contract_id", "version", "status", "goods.item_id", "goods.quantity", "materials.item_id", "materials.quantity"}
	} else {
		required["customer_order"] = []string{"organization_id", "warehouse_id", "customer_id", "currency_id", "price_type_id", "vehicle_id", "goods.item_id", "goods.quantity"}
	}
	for key, fields := range required {
		if err := reads.RequireFields(ctx, key, fields...); err != nil {
			return t, err
		}
	}
	if len(security.GetApplicableRules(ctx, "part_crosses", "read")) > 0 || len(security.GetApplicableRules(ctx, "part_fitments", "read")) > 0 {
		return t, apperror.NewForbidden("Для поиска нужны доступные правила замен")
	}
	if offers && (!perm(ctx, "processing:part_pick:offers") || !canReadTerms(ctx)) {
		return t, apperror.NewForbidden("Нет доступа к условиям поставки")
	}
	vehicleID := p.VehicleID
	var o *customer_order.CustomerOrder
	scopeEntity := "customer_order"
	if workMode {
		on, err := d.workOrdersEnabled(ctx)
		if err != nil {
			return t, err
		}
		if !on {
			return t, apperror.NewValidation("Включите заказ-наряды в настройках")
		}
		if _, err := reads.ReadOne(ctx, "work_order", p.WorkOrderID); err != nil {
			return t, err
		}
		saved, err := d.workOrders.ReadForProcessing(ctx, _pick, p.WorkOrderID, false)
		if err != nil {
			return t, err
		}
		if !request.OpenForWork(saved.Status) || saved.DeletionMark || saved.Version != p.Version {
			return t, apperror.NewConflict("Перечитайте заказ-наряд. Подбор доступен в наряде в статусах «Черновик» или «В работе»")
		}
		if car := d.visitRead(saved).VehicleID; car != nil {
			if !id.IsNil(vehicleID) && *car != vehicleID {
				return t, apperror.NewConflict("Проверьте автомобиль заказ-наряда")
			}
			vehicleID = *car
		}
		o = saved.SaleHeader()
		o.Goods = make([]customer_order.GoodsLine, 0, len(saved.Goods)+len(saved.Materials))
		for _, g := range saved.Goods {
			o.Goods = append(o.Goods, customer_order.GoodsLine{ItemID: g.ItemID, Quantity: g.Quantity})
		}
		for _, m := range saved.Materials {
			o.Goods = append(o.Goods, customer_order.GoodsLine{ItemID: m.ItemID, Quantity: m.Quantity})
		}
		t.workOrder = saved
		t.prices = reads.RequireFields(ctx, "work_order", "goods.price", "goods.amount", "total_amount") == nil
		scopeEntity = "work_order"
	} else {
		t.prices = reads.RequireFields(ctx, "customer_order", "goods.price", "goods.amount", "total_amount") == nil
		o = &customer_order.CustomerOrder{Document: entity.NewDocument(), OrganizationID: ptr(p.OrganizationID), WarehouseID: ptr(p.WarehouseID), CustomerID: p.CustomerID, CurrencyID: p.CurrencyID, PriceTypeID: ptr(p.PriceTypeID), ContractID: ptr(p.ContractID), VATMode: vat.Mode(p.VATMode)}
		if !p.Date.IsZero() {
			o.Date = p.Date
		}
		if !id.IsNil(p.OrderID) {
			if err := reads.RequireFields(ctx, "customer_order", "date", "contract_id", "vat_mode", "goods.reserve", "version"); err != nil {
				return t, err
			}
			if _, err := reads.ReadOne(ctx, "customer_order", p.OrderID); err != nil {
				return t, err
			}
			saved, err := d.orders.ReadForProcessing(ctx, _pick, p.OrderID, false)
			if err != nil {
				return t, err
			}
			if saved.WorkOrderID != nil || saved.IsPosted() || saved.Version != p.Version || saved.DeletionMark {
				return t, apperror.NewConflict("Перечитайте заказ. Подбор доступен в непроведённом заказе магазина")
			}
			car := CustomerOrderExtension.Read(saved).VehicleID
			if car != nil && *car != vehicleID {
				return t, apperror.NewConflict("Проверьте автомобиль заказа")
			}
			o = saved
		}
	}
	t.order = o
	for key, value := range map[string]id.ID{"organization": uid(o.OrganizationID), "warehouse": o.Warehouse(), "counterparty": o.CustomerID, "currency": o.CurrencyID, "contract": uid(o.ContractID), "vehicle": vehicleID} {
		if !id.IsNil(value) {
			if _, err := reads.ReadOne(ctx, key, value); err != nil {
				return t, err
			}
		}
	}
	if o.OrganizationID != nil && !security.GetDataScope(ctx).CanAccessRecord(scopeEntity, map[string]string{"organization": o.OrganizationID.String()}) {
		return t, apperror.NewForbidden("Нет доступа к организации")
	}
	if !id.IsNil(vehicleID) {
		if err := reads.RequireFields(ctx, "vehicle", "vin", "model_id", "trim_id"); err != nil {
			return t, err
		}
		car, err := vehicle_repo.CardOf(ctx, vehicleID)
		if err != nil {
			return t, err
		}
		t.model, t.trim = uid(car.ModelID), uid(car.TrimID)
		if err := checkModel(ctx, reads, t.model, t.trim); err != nil {
			return t, err
		}
	}
	if !t.prices || id.IsNil(o.CurrencyID) {
		return t, nil
	}
	fresh := !workMode && id.IsNil(p.OrderID)
	if o.ContractID != nil && reads.RequireFields(ctx, "contract", "price_type_id") != nil {
		return t, apperror.NewForbidden("Нет доступа к условиям договора")
	}
	if err := customer_order.ApplyContractPriceType(ctx, contract_trade_repo.Reader{}, o, fresh); err != nil {
		return t, err
	}
	info, err := customer_order.ApplyPriceType(ctx, price_type_repo.Reader{ReadOnly: true}, o, fresh, o.PriceTypeID)
	if err != nil {
		return t, err
	}
	if o.PriceTypeID != nil {
		if _, err := reads.ReadOne(ctx, "price_type", *o.PriceTypeID); err != nil {
			return t, err
		}
	}
	t.kind = info
	if o.OrganizationID != nil {
		_, err = vat.Fill(ctx, vat_repo.Reader{ReadOnly: true}, vat.Terms{Mode: &o.VATMode, Organization: o.OrganizationID, PricesWithoutVAT: info.WithoutVAT})
	}
	return t, err
}

// A seller has a projection of terms, never the register's raw price.
// Without full register access do not attempt to interpret record policies.
func canReadTerms(ctx context.Context) bool {
	const key = "supplier_offers"
	if len(security.GetApplicableRules(ctx, key, "read")) != 0 || !security.GetDataScope(ctx).CanAccessRecord(key, nil) {
		return false
	}
	if f := security.GetFieldPolicy(ctx, key, "read"); f != nil {
		for _, col := range []string{"supplier_id", "article", "brand_id", "name", "stock", "stock_known", "delivery_days", "multiplicity"} {
			if !f.IsFieldAllowed(col) {
				return false
			}
		}
	}
	return true
}

type candidate struct {
	from     parts.Part
	key      parts.Part
	kind     string
	priority int
}

func (d *desk) roots(ctx context.Context, p pickParams, t terms) ([]parts.Part, error) {
	text := strings.TrimSpace(p.Query)
	article := item_automotive.NormalizeArticle(text)
	var brand id.ID
	if strings.TrimSpace(p.Brand) != "" {
		spelling := part_brand.Spelling(p.Brand)
		if spelling == "" {
			return nil, apperror.NewValidation("Проверьте бренд")
		}
		brands, err := parts_repo.Brands(ctx, t.reads, spelling)
		if err != nil {
			return nil, err
		}
		brand = brands[spelling]
		if id.IsNil(brand) {
			return nil, apperror.NewValidation("Бренд не найден")
		}
	}
	if text == "" && id.IsNil(t.model) {
		return nil, apperror.NewValidation("Введите запрос или выберите автомобиль с моделью")
	}
	keys, err := parts_repo.Seeds(ctx, t.reads, article, text, brand, t.model, t.offers)
	if err != nil {
		return nil, err
	}
	if text != "" {
		ids, err := parts_repo.ItemIDs(ctx, article, text)
		if err != nil {
			return nil, err
		}
		found, err := d.search.Search(ctx, text)
		if err != nil {
			return nil, err
		}
		for _, m := range found {
			ids = append(ids, m.ItemID)
		}
		if len(ids) > 0 {
			cards, err := parts_repo.Cards(ctx, ids, nil)
			if err != nil {
				return nil, err
			}
			visible, err := parts_repo.VisibleCards(ctx, t.reads, cards)
			if err != nil {
				return nil, err
			}
			for _, c := range cards {
				if !id.IsNil(c.BrandID) && c.Article != "" && (id.IsNil(brand) || brand == c.BrandID) && visible[c.Part()].ID == c.ID {
					keys = append(keys, c.Part())
				}
			}
		}
	}
	return keys, nil
}

type pickRow struct {
	FromBrand   id.ID             `json:"fromBrand"`
	FromArticle string            `json:"fromArticle"`
	Origin      string            `json:"origin"`
	BrandID     id.ID             `json:"brandId"`
	Brand       string            `json:"brand"`
	Article     string            `json:"article"`
	Name        string            `json:"name"`
	ItemID      *id.ID            `json:"itemId,omitempty"`
	Kind        string            `json:"kind"`
	Priority    int               `json:"priority"`
	Fitment     parts.Assessment  `json:"fitment"`
	Locations   []locationStock   `json:"locations,omitempty"`
	History     []previous        `json:"history,omitempty"`
	SupplierID  *id.ID            `json:"supplierId,omitempty"`
	Supplier    string            `json:"supplier"`
	Delivery    types.Quantity    `json:"delivery"`
	Multiple    types.Quantity    `json:"multiple"`
	Stock       *types.Quantity   `json:"stock,omitempty"`
	Price       *types.MinorUnits `json:"-"`
	Sale        string            `json:"price,omitempty"`
	Purchase    string            `json:"purchase,omitempty"`
	InOrder     types.Quantity    `json:"inOrder"`
	source      parts_repo.Source
	cost        types.MinorUnits
}

func (d *desk) preview(offers bool) processing.Handler[pickParams] {
	return func(ctx context.Context, p pickParams) (processing.Result, error) {
		t, err := d.terms(ctx, p, offers)
		if err != nil {
			return processing.Result{}, err
		}
		roots, err := d.roots(ctx, p, t)
		if err != nil {
			return processing.Result{}, err
		}
		rows, err := t.rows(ctx, roots, strings.TrimSpace(p.Query) == "")
		if err != nil {
			return processing.Result{}, err
		}
		for i, r := range rows {
			if r.Price != nil {
				rows[i].Sale = strconv.FormatInt(int64(*r.Price), 10)
			}
		}
		return processing.Output("Подбор автозапчастей", rows)
	}
}
func (t terms) rows(ctx context.Context, roots []parts.Part, byCar bool) ([]pickRow, error) {
	seen := make(map[parts.Part]bool, len(roots))
	unique := make([]parts.Part, 0, len(roots))
	for _, root := range roots {
		if seen[root] {
			continue
		}
		seen[root] = true
		if len(seen) > 100 {
			return nil, apperror.NewValidation("Слишком много совпадений. Уточните артикул или бренд")
		}
		unique = append(unique, root)
	}
	if len(unique) == 0 {
		return []pickRow{}, nil
	}
	crosses, err := parts_repo.CrossesFor(ctx, t.reads, unique)
	if err != nil {
		return nil, err
	}
	list := make([]candidate, 0, len(unique))
	for _, root := range unique {
		list = append(list, candidate{from: root, key: root})
		for _, m := range parts.Matches(root, crosses) {
			list = append(list, candidate{root, m.Part, m.Kind, m.Priority})
		}
	}
	keys := make([]parts.Part, 0, len(list))
	clear(seen)
	brands := make([]id.ID, len(list))
	for i, r := range list {
		if !seen[r.key] {
			keys = append(keys, r.key)
			seen[r.key] = true
		}
		brands[i] = r.key.BrandID
	}
	names, err := parts_repo.Names(ctx, t.reads, "part_brand", brands)
	if err != nil {
		return nil, err
	}
	fits, err := parts_repo.Fitments(ctx, t.reads, keys, t.model, t.trim)
	if err != nil {
		return nil, err
	}
	cards, err := parts_repo.Cards(ctx, nil, keys)
	if err != nil {
		return nil, err
	}
	visible, err := parts_repo.VisibleCards(ctx, t.reads, cards)
	if err != nil {
		return nil, err
	}
	details, err := t.details(ctx, visible)
	if err != nil {
		return nil, err
	}
	offers, err := t.supply(ctx, keys)
	if err != nil {
		return nil, err
	}
	rules, err := t.rules(ctx)
	if err != nil {
		return nil, err
	}
	rate, err := parts_repo.MainRate(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]pickRow, 0, len(list))
	for _, c := range list {
		k := c.key
		if names[k.BrandID] == "" || names[c.from.BrandID] == "" {
			continue
		}
		fit := parts.Assess(k, t.model, t.trim, fits[k])
		if byCar && fit.Status != parts.Fits {
			continue
		}
		card := visible[k]
		r := details[card.ID]
		r.Article, r.BrandID, r.Brand = k.Article, k.BrandID, names[k.BrandID]
		r.FromArticle, r.FromBrand, r.Origin = c.from.Article, c.from.BrandID, names[c.from.BrandID]
		r.Fitment, r.Kind, r.Priority = fit, c.kind, c.priority
		if r.ItemID != nil && (c.kind == "" || len(r.Locations) > 0) {
			out = append(out, r)
		}
		for _, offer := range offers[k] {
			row, err := t.offerRow(ctx, r, card, rate, offer, rules)
			if err != nil {
				return nil, err
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func (t terms) rules(ctx context.Context) ([]selection.Rule, error) {
	if !t.prices || id.IsNil(t.kind.ID) {
		return nil, nil
	}
	return matrix(ctx, t.kind.ID)
}
func (t terms) details(ctx context.Context, cards map[parts.Part]parts_repo.Card) (map[id.ID]pickRow, error) {
	ids := make([]id.ID, 0, len(cards))
	out := make(map[id.ID]pickRow, len(cards))
	o := t.order
	for _, c := range cards {
		ids = append(ids, c.ID)
		out[c.ID] = pickRow{ItemID: &c.ID, Name: c.Name}
	}
	stock, err := availability(ctx, t.reads, uid(o.OrganizationID), ids)
	if err != nil {
		return nil, err
	}
	sales, err := parts_repo.History(ctx, t.reads, o.CustomerID, uid(o.OrganizationID), ids)
	if err != nil {
		return nil, err
	}
	for key, locations := range stock {
		r := out[key]
		r.Locations = locations
		out[key] = r
	}
	for _, s := range sales {
		r := out[s.ItemID]
		if len(r.History) < 3 {
			r.History = append(r.History, previous{s.Date, s.Quantity})
			out[s.ItemID] = r
		}
	}
	for _, line := range o.Goods {
		if r, ok := out[line.ItemID]; ok {
			r.InOrder += line.Quantity
			out[line.ItemID] = r
		}
	}
	if len(ids) == 0 || !t.prices || o.PriceTypeID == nil || o.OrganizationID == nil {
		return out, nil
	}
	if err := t.visiblePurchases(ctx, ids, cards, out); err != nil {
		return nil, err
	}
	copyOrder := *o
	copyOrder.Goods = make([]customer_order.GoodsLine, len(ids))
	for i, k := range ids {
		copyOrder.Goods[i] = customer_order.GoodsLine{LineID: id.New(), ItemID: k, Quantity: types.Quantity(types.QuantityScale)}
	}
	pricer := partPrices{pricing.RegisterPrices{Types: price_type_repo.Reader{ReadOnly: true}}}
	if err := customer_order.CalculateSale(ctx, &copyOrder, t.kind, vat_repo.Reader{ReadOnly: true}, pricer); err != nil {
		return nil, err
	}
	for _, l := range copyOrder.Goods {
		if l.Price > 0 {
			r := out[l.ItemID]
			r.Price = &l.Price
			out[l.ItemID] = r
		}
	}
	return out, nil
}

type termsOffer struct {
	supplier_offers.Record
	supplier string
}

func (t terms) supply(ctx context.Context, keys []parts.Part) (map[parts.Part][]termsOffer, error) {
	if !t.offers {
		return nil, nil
	}
	records, err := parts_repo.Offers(ctx, keys)
	if err != nil {
		return nil, err
	}
	ids := make([]id.ID, len(records))
	for i, r := range records {
		ids[i] = r.SupplierID
	}
	suppliers, err := parts_repo.Names(ctx, t.reads, "counterparty", ids)
	if err != nil {
		return nil, err
	}
	out := make(map[parts.Part][]termsOffer, len(keys))
	for _, r := range records {
		if suppliers[r.SupplierID] == "" {
			continue
		}
		key := parts.Part{BrandID: r.BrandID, Article: r.Article}
		out[key] = append(out[key], termsOffer{r, suppliers[r.SupplierID]})
	}
	return out, nil
}
func (t terms) offerRow(ctx context.Context, r pickRow, card parts_repo.Card, rate types.Quantity, s termsOffer, rules []selection.Rule) (pickRow, error) {
	r.Purchase = ""
	r.source = parts_repo.Source{OriginBrand: r.FromBrand, Article: r.FromArticle, Supplier: s.SupplierID, Currency: s.CurrencyID, Purchase: s.Price}
	r.SupplierID, r.Supplier, r.Delivery, r.Multiple = &s.SupplierID, s.supplier, s.DeliveryDays, s.Multiplicity
	if s.Name != "" {
		r.Name = s.Name
	}
	if s.StockKnown {
		r.Stock = &s.Stock
	}
	if !t.prices || t.order.OrganizationID == nil || id.IsNil(t.kind.ID) {
		return r, nil
	}
	if r.ItemID != nil {
		rate = card.Rate
	}
	mode := vat.Included
	if t.kind.WithoutVAT {
		mode = vat.OnTop
	}
	gross, err := converted(ctx, t.order.Date, t.order.CurrencyID, vat.Included, rate, supplier_prices.Record{Price: s.Price, CurrencyID: s.CurrencyID})
	if err != nil {
		if refusal, ok := apperror.AsAppError(err); ok && refusal.HTTPStatus < 500 {
			r.Price = nil
			return r, nil
		}
		return r, err
	}
	cost, err := vat.ConvertPrice(gross, false, mode, rate)
	if err != nil {
		return r, err
	}
	r.cost, err = vat.ConvertPrice(gross, false, t.order.VATMode, rate)
	if err != nil {
		return r, err
	}
	if t.reads.RequireFields(ctx, "supplier_offers", "price", "currency_id") == nil && security.GetDataScope(ctx).CanAccessRecord("supplier_prices", nil) && t.reads.RequireFields(ctx, "supplier_prices", "price", "currency_id") == nil && len(security.GetApplicableRules(ctx, "supplier_prices", "read")) == 0 {
		r.Purchase = strconv.FormatInt(int64(r.cost), 10)
	}
	sale, err := selection.Quote(rules, t.kind.ID, t.order.CurrencyID, r.BrandID, card.GroupID, cost)
	if err != nil {
		return r, err
	}
	if sale != 0 {
		price, err := vat.ConvertPrice(sale, t.kind.WithoutVAT, t.order.VATMode, rate)
		if err != nil {
			return r, err
		}
		r.Price = &price
	}
	if r.Price != nil && *r.Price < r.cost {
		r.Price = nil
	}
	return r, nil
}
