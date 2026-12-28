package content

import (
	"context"
	"slices"
	"strings"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/selection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type chosen struct {
	key      parts.Part
	supplier id.ID
}
type ordered struct {
	ID id.ID `json:"id"`
}

func (d *desk) transfer(ctx context.Context, p pickParams) (processing.Result, error) {
	if len(p.Cart) == 0 {
		return processing.Result{}, apperror.NewValidation("Добавьте детали в корзину")
	}
	offers := false
	roots := make([]parts.Part, len(p.Cart))
	locks := make([]string, 0, len(p.Cart))
	for i, c := range p.Cart {
		if !id.IsNil(c.SupplierID) {
			offers = true
			locks = append(locks, c.BrandID.String()+":"+c.Article)
		}
		from, err := parts.Article(c.FromArticle)
		if err != nil {
			return processing.Result{}, err
		}
		roots[i] = parts.Part{BrandID: c.FromBrand, Article: from}
	}
	t, err := d.terms(ctx, p, offers)
	if err != nil {
		return processing.Result{}, err
	}
	o := t.order
	if !id.IsNil(p.WorkOrderID) {
		return d.transferWorkOrder(ctx, p, t, roots, locks)
	}
	if !t.prices || t.reads.RequireFields(ctx, "customer_order", "goods.requested_article", "goods.fitment_checked", "goods.reserve") != nil {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к строкам заказа")
	}
	if id.IsNil(o.CustomerID) || id.IsNil(o.Warehouse()) || o.OrganizationID == nil || id.IsNil(o.CurrencyID) {
		return processing.Result{}, apperror.NewValidation("Выберите покупателя, организацию, склад и валюту")
	}
	slices.Sort(locks)
	for _, key := range slices.Compact(locks) {
		if err := parts_repo.Lock(ctx, key); err != nil {
			return processing.Result{}, err
		}
	}
	rows, err := t.rows(ctx, roots, false)
	if err != nil {
		return processing.Result{}, err
	}
	sources := make([]parts_repo.Source, 0, len(p.Cart))
	apply := func(order *customer_order.CustomerOrder) error {
		if !id.IsNil(p.OrderID) && (order.Version != p.Version || order.IsPosted()) {
			return apperror.NewConflict("Заказ изменился. Перечитайте документ")
		}
		if !id.IsNil(p.VehicleID) {
			CustomerOrderExtension.Of(order).VehicleID = &p.VehicleID
		}
		return d.appendCart(ctx, t, order, p.Cart, rows, &sources)
	}
	if id.IsNil(p.OrderID) {
		if err := apply(o); err != nil {
			return processing.Result{}, err
		}
		audit.EnrichCreatedByDirect(ctx, &o.CreatedBy, &o.UpdatedBy)
		err = d.orders.CreateDraftForProcessing(ctx, _pick, o)
	} else {
		err = d.orders.UpdateForProcessing(ctx, _pick, p.OrderID, apply)
	}
	if err != nil {
		return processing.Result{}, err
	}
	if err := parts_repo.SaveSources(ctx, o.ID, sources); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Корзина перенесена в заказ", ordered{o.ID})
}

func (d *desk) appendCart(ctx context.Context, t terms, o *customer_order.CustomerOrder, cart []selection.Choice, rows []pickRow, sources *[]parts_repo.Source) error {
	existing := make(map[id.ID]types.Quantity, len(o.Goods))
	for _, l := range o.Goods {
		existing[l.ItemID] += l.Reserve
	}
	totals := make(map[chosen]types.Quantity, len(cart))
	created := make(map[parts.Part]id.ID, len(cart))
	if o.Version > 0 {
		prior, err := parts_repo.Sources(ctx, o.ID)
		if err != nil {
			return err
		}
		for _, old := range prior {
			for _, r := range rows {
				if uid(r.ItemID) == old.Item && uid(r.SupplierID) == old.Supplier {
					totals[chosen{parts.Part{BrandID: r.BrandID, Article: r.Article}, old.Supplier}] += old.Quantity
					break
				}
			}
		}
	}
	for _, c := range cart {
		k := c.Part()
		key := chosen{k, c.SupplierID}
		index := slices.IndexFunc(rows, func(row pickRow) bool {
			return row.FromBrand == c.FromBrand && row.FromArticle == c.FromArticle && row.Article == c.Article && row.BrandID == c.BrandID && uid(row.SupplierID) == c.SupplierID
		})
		if index < 0 || rows[index].Price == nil {
			return apperror.NewConflict("Предложение изменилось или недоступно. Повторите подбор")
		}
		r := rows[index]
		stock, known := types.Quantity(0), r.Stock != nil
		var reserve types.Quantity
		if r.SupplierID == nil {
			known = true
			for _, loc := range r.Locations {
				if loc.WarehouseID == o.Warehouse() {
					stock = loc.Free - existing[uid(r.ItemID)]
				}
			}
			reserve = c.Quantity
		} else if known {
			stock = *r.Stock
		}
		if err := c.Validate(r.Fitment, *r.Price, r.Multiple, stock, totals[key], known); err != nil {
			return err
		}
		totals[key] += c.Quantity
		card := uid(r.ItemID)
		if id.IsNil(card) {
			card = created[k]
			if id.IsNil(card) {
				matches, err := parts_repo.Cards(ctx, nil, []parts.Part{k})
				if err != nil {
					return err
				}
				if len(matches) > 0 {
					return apperror.NewConflict("Не удалось сопоставить карточку. Обратитесь к администратору")
				}
				name := strings.TrimSpace(r.Name)
				if name == "" {
					name = r.Brand + " " + r.Article
				}
				it := &item.Item{Catalog: entity.NewCatalog("", name), Kind: item.Goods, Unit: "шт.", Article: k.Article}
				ItemExtension.Of(it).BrandID = &k.BrandID
				if err := d.create(ctx, it); err != nil {
					return err
				}
				if _, err := t.reads.ReadOne(ctx, "item", it.ID); err != nil {
					return err
				}
				card = it.ID
				created[k] = card
			}
		}
		line := customer_order.GoodsLine{LineID: id.New(), LineNo: len(o.Goods) + 1, ItemID: card, Quantity: c.Quantity, Reserve: reserve, Price: *r.Price}
		o.Goods = append(o.Goods, line)
		if r.SupplierID != nil {
			source := r.source
			source.Line, source.Item = line.LineID, card
			*sources = append(*sources, source)
		}
		ext := CustomerOrderGoodsExtension.OfLine(o, line.LineID)
		ext.RequestedArticle = c.Query
		if strings.TrimSpace(c.Query) == "" {
			ext.RequestedArticle = c.FromArticle
		}
		ext.FitmentChecked = c.Checked || r.Fitment.Status == parts.Fits
	}
	return nil
}

func (d *desk) transferWorkOrder(ctx context.Context, p pickParams, t terms, roots []parts.Part, locks []string) (processing.Result, error) {
	targetPart := p.TargetPart
	if targetPart == "" {
		targetPart = "goods"
	}
	if targetPart == "goods" {
		if !t.prices || t.reads.RequireFields(ctx, "work_order", "goods.requested_article", "goods.fitment_checked") != nil {
			return processing.Result{}, apperror.NewForbidden("Нет доступа к строкам товаров заказ-наряда")
		}
	} else {
		if t.reads.RequireFields(ctx, "work_order", "materials.work_code", "materials.requested_article", "materials.fitment_checked") != nil {
			return processing.Result{}, apperror.NewForbidden("Нет доступа к строкам материалов заказ-наряда")
		}
	}
	if id.IsNil(t.order.Warehouse()) || t.order.OrganizationID == nil || id.IsNil(t.order.CurrencyID) {
		return processing.Result{}, apperror.NewValidation("Укажите организацию, склад и валюту в заказ-наряде")
	}
	slices.Sort(locks)
	for _, key := range slices.Compact(locks) {
		if err := parts_repo.Lock(ctx, key); err != nil {
			return processing.Result{}, err
		}
	}
	rows, err := t.rows(ctx, roots, false)
	if err != nil {
		return processing.Result{}, err
	}
	sources := make([]parts_repo.Source, 0, len(p.Cart))
	apply := func(wo *work_order.WorkOrder) error {
		if wo.Version != p.Version || !request.OpenForWork(wo.Status) || wo.DeletionMark {
			return apperror.NewConflict("Заказ-наряд изменился. Перечитайте документ")
		}
		workCode := p.WorkCode
		if targetPart == "materials" {
			if workCode == 0 && len(wo.Works) == 1 {
				workCode = wo.Works[0].WorkCode
			}
			foundWork := false
			for _, w := range wo.Works {
				if w.WorkCode == workCode {
					foundWork = true
					break
				}
			}
			if !foundWork {
				return apperror.NewValidation("Выберите работу заказ-наряда для списания включённого материала").WithDetail("field", "workCode")
			}
		}
		return d.appendWorkOrderCart(ctx, t, wo, targetPart, workCode, p.Cart, rows, &sources)
	}
	if err := d.workOrders.UpdateForProcessing(ctx, _pick, p.WorkOrderID, apply); err != nil {
		return processing.Result{}, err
	}
	if targetPart == "goods" && len(sources) > 0 {
		if err := parts_repo.SaveWorkOrderSources(ctx, p.WorkOrderID, sources); err != nil {
			return processing.Result{}, err
		}
	}
	return processing.Output("Корзина перенесена в заказ-наряд", ordered{p.WorkOrderID})
}

func (d *desk) appendWorkOrderCart(ctx context.Context, t terms, wo *work_order.WorkOrder, targetPart string, workCode int, cart []selection.Choice, rows []pickRow, sources *[]parts_repo.Source) error {
	totals := make(map[chosen]types.Quantity, len(cart))
	created := make(map[parts.Part]id.ID, len(cart))
	if targetPart == "goods" {
		prior, err := parts_repo.WorkOrderSources(ctx, wo.ID)
		if err != nil {
			return err
		}
		for _, old := range prior {
			for _, r := range rows {
				if uid(r.ItemID) == old.Item && uid(r.SupplierID) == old.Supplier {
					totals[chosen{parts.Part{BrandID: r.BrandID, Article: r.Article}, old.Supplier}] += old.Quantity
					break
				}
			}
		}
	}
	for _, c := range cart {
		k := c.Part()
		key := chosen{k, c.SupplierID}
		index := slices.IndexFunc(rows, func(row pickRow) bool {
			return row.FromBrand == c.FromBrand && row.FromArticle == c.FromArticle && row.Article == c.Article && row.BrandID == c.BrandID && uid(row.SupplierID) == c.SupplierID
		})
		if index < 0 {
			return apperror.NewConflict("Предложение изменилось или недоступно. Повторите подбор")
		}
		r := rows[index]
		if targetPart == "goods" && r.Price == nil {
			return apperror.NewConflict("Цена предложения недоступна. Повторите подбор")
		}
		stock, known := types.Quantity(0), r.Stock != nil
		if r.SupplierID == nil {
			known = true
			for _, loc := range r.Locations {
				if loc.WarehouseID == wo.Warehouse() {
					stock = loc.Free
				}
			}
		} else if known {
			stock = *r.Stock
		}
		if targetPart == "goods" {
			if err := c.Validate(r.Fitment, *r.Price, r.Multiple, stock, totals[key], known); err != nil {
				return err
			}
		} else {
			if err := c.ValidateMaterial(r.Fitment, r.Multiple, stock, totals[key], known); err != nil {
				return err
			}
		}
		totals[key] += c.Quantity
		card := uid(r.ItemID)
		if id.IsNil(card) {
			card = created[k]
			if id.IsNil(card) {
				matches, err := parts_repo.Cards(ctx, nil, []parts.Part{k})
				if err != nil {
					return err
				}
				if len(matches) > 0 {
					return apperror.NewConflict("Не удалось сопоставить карточку. Обратитесь к администратору")
				}
				name := strings.TrimSpace(r.Name)
				if name == "" {
					name = r.Brand + " " + r.Article
				}
				it := &item.Item{Catalog: entity.NewCatalog("", name), Kind: item.Goods, Unit: "шт.", Article: k.Article}
				ItemExtension.Of(it).BrandID = &k.BrandID
				if err := d.create(ctx, it); err != nil {
					return err
				}
				if _, err := t.reads.ReadOne(ctx, "item", it.ID); err != nil {
					return err
				}
				card = it.ID
				created[k] = card
			}
		}
		requested := c.Query
		if strings.TrimSpace(requested) == "" {
			requested = c.FromArticle
		}
		checked := c.Checked || r.Fitment.Status == parts.Fits
		if targetPart == "goods" {
			line := work_order.GoodsLine{
				LineID:   id.New(),
				LineNo:   len(wo.Goods) + 1,
				ItemID:   card,
				Quantity: c.Quantity,
				Price:    *r.Price,
			}
			wo.Goods = append(wo.Goods, line)
			if r.SupplierID != nil {
				source := r.source
				source.Line, source.Item = line.LineID, card
				*sources = append(*sources, source)
			}
			ext := WorkOrderGoodsExtension.OfLine(wo, line.LineID)
			ext.RequestedArticle = requested
			ext.FitmentChecked = checked
		} else {
			line := work_order.MaterialLine{
				LineID:   id.New(),
				LineNo:   len(wo.Materials) + 1,
				WorkCode: workCode,
				ItemID:   card,
				Quantity: c.Quantity,
			}
			wo.Materials = append(wo.Materials, line)
			ext := WorkOrderMaterialsExtension.OfLine(wo, line.LineID)
			ext.RequestedArticle = requested
			ext.FitmentChecked = checked
		}
	}
	return nil
}
