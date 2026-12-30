package content

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	soauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/supplier_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/order_desk"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/order_line_statuses"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/order_desk_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/audit"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func ctxUserID(ctx context.Context) string { return appctx.GetUserID(ctx) }

func (s *orderDeskService) updateLine(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	if p.SupplierOrderID == nil || id.IsNil(*p.SupplierOrderID) {
		return processing.Result{}, apperror.NewValidation("Укажите заказ поставщику").WithDetail("field", "supplierOrderId")
	}
	if p.SupplierLineCode <= 0 {
		return processing.Result{}, apperror.NewValidation("Укажите строку заказа поставщику").WithDetail("field", "supplierLineCode")
	}
	status := p.SupplierStatus
	if status == "" {
		status = soauto.StatusConfirmed
	}
	if !status.Valid() || status == soauto.StatusRefused || status == soauto.StatusSubstituted {
		return processing.Result{}, apperror.NewValidation("Для отказа или замены используйте отдельную команду").WithDetail("field", "supplierStatus")
	}
	extNum := strings.TrimSpace(p.ExternalNumber)
	comment := strings.TrimSpace(p.Comment)

	var targetCustomerOrder *id.ID
	var targetItemID id.ID
	var effectiveExpected string

	err := s.supplierOrders.UpdateForProcessing(ctx, _orderDesk, *p.SupplierOrderID, func(doc *supplier_order.SupplierOrder) error {
		if p.SupplierOrderVersion > 0 && doc.Version != p.SupplierOrderVersion {
			return apperror.NewConflict("Заказ поставщику изменился. Обновите стол заказов")
		}
		if doc.Status.Closed() {
			return apperror.NewConflict("Заказ поставщику закрыт и не может быть изменён")
		}
		var line *supplier_order.GoodsLine
		for i := range doc.Goods {
			if doc.Goods[i].Code == p.SupplierLineCode {
				line = &doc.Goods[i]
				break
			}
		}
		if line == nil {
			return apperror.NewNotFound("Строка заказа поставщику", strconv.Itoa(p.SupplierLineCode))
		}
		ext := SupplierOrderGoodsExtension.OfLine(doc, line.LineID)
		if extNum != "" {
			ext.ExternalNumber = extNum
		}
		if p.ExpectedDate != nil {
			d := *p.ExpectedDate
			ext.ExpectedDate = &d
		}
		ext.SupplierStatus = status

		targetCustomerOrder = line.CustomerOrderID
		targetItemID = line.ItemID
		if ext.ExpectedDate != nil {
			effectiveExpected = ext.ExpectedDate.String()
		} else if doc.ExpectedDate != nil {
			effectiveExpected = doc.ExpectedDate.String()
		}
		extNum = ext.ExternalNumber
		return nil
	})
	if err != nil {
		return processing.Result{}, err
	}

	if err := recordSupplierLineEvent(ctx, targetCustomerOrder, p.OrderLine, *p.SupplierOrderID, p.SupplierLineCode, targetItemID,
		order_line_statuses.EventKind(status), extNum, effectiveExpected, "", "", comment); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Статус строки поставщика обновлён", struct {
		SupplierOrderID id.ID             `json:"supplierOrderId"`
		Status          soauto.LineStatus `json:"status"`
		ExternalNumber  string            `json:"externalNumber,omitempty"`
		ExpectedDate    string            `json:"expectedDate,omitempty"`
	}{*p.SupplierOrderID, status, extNum, effectiveExpected})
}

func (s *orderDeskService) refuse(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	if p.SupplierOrderID == nil || id.IsNil(*p.SupplierOrderID) {
		return processing.Result{}, apperror.NewValidation("Укажите заказ поставщику").WithDetail("field", "supplierOrderId")
	}
	if p.SupplierLineCode <= 0 {
		return processing.Result{}, apperror.NewValidation("Укажите строку заказа поставщику").WithDetail("field", "supplierLineCode")
	}
	reason := strings.TrimSpace(p.RefusalReason)
	if reason == "" {
		return processing.Result{}, apperror.NewValidation("Укажите причину отказа поставщика").WithDetail("field", "refusalReason")
	}

	receivedByLine, err := order_desk_repo.ReceiptTotalsBySupplierLine(ctx, *p.SupplierOrderID)
	if err != nil {
		return processing.Result{}, err
	}

	var targetCustomerOrder *id.ID
	var targetItemID id.ID
	var refusedQty types.Quantity
	var extNum string

	err = s.supplierOrders.UpdateForProcessing(ctx, _orderDesk, *p.SupplierOrderID, func(doc *supplier_order.SupplierOrder) error {
		if p.SupplierOrderVersion > 0 && doc.Version != p.SupplierOrderVersion {
			return apperror.NewConflict("Заказ поставщику изменился. Обновите стол заказов")
		}
		if doc.Status.Closed() {
			return apperror.NewConflict("Заказ поставщику закрыт: отказ по нему зафиксировать нельзя")
		}
		var line *supplier_order.GoodsLine
		for i := range doc.Goods {
			if doc.Goods[i].Code == p.SupplierLineCode {
				line = &doc.Goods[i]
				break
			}
		}
		if line == nil {
			return apperror.NewNotFound("Строка заказа поставщику", strconv.Itoa(p.SupplierLineCode))
		}
		received := receivedByLine[line.Code]
		available := line.Quantity - line.Refused - line.Cancelled - received
		if !available.IsPositive() {
			return apperror.NewConflict("По этой строке уже нет непоступившего остатка для отказа")
		}
		qty := p.Quantity
		if !qty.IsPositive() {
			qty = available
		}
		if qty > available {
			return apperror.NewValidation("Нельзя оформить отказ больше непоступившего остатка строки").WithDetail("field", "quantity")
		}
		line.Refused += qty
		ext := SupplierOrderGoodsExtension.OfLine(doc, line.LineID)
		ext.SupplierStatus = soauto.StatusRefused
		ext.RefusalReason = reason

		targetCustomerOrder = line.CustomerOrderID
		targetItemID = line.ItemID
		refusedQty = qty
		extNum = ext.ExternalNumber
		return nil
	})
	if err != nil {
		return processing.Result{}, err
	}

	if err := recordSupplierLineEvent(ctx, targetCustomerOrder, p.OrderLine, *p.SupplierOrderID, p.SupplierLineCode, targetItemID,
		order_line_statuses.EventRefused, extNum, "", "", "", reason); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Отказ поставщика зафиксирован, потребность освобождена", struct {
		SupplierOrderID id.ID          `json:"supplierOrderId"`
		Refused         types.Quantity `json:"refused"`
		Reason          string         `json:"reason"`
	}{*p.SupplierOrderID, refusedQty, reason})
}

func (s *orderDeskService) reorder(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	if p.CustomerOrderID == nil || id.IsNil(*p.CustomerOrderID) {
		return processing.Result{}, apperror.NewValidation("Укажите заказ покупателя").WithDetail("field", "customerOrderId")
	}
	if p.OrderLine <= 0 {
		return processing.Result{}, apperror.NewValidation("Укажите строку заказа покупателя").WithDetail("field", "orderLine")
	}
	if p.SupplierID == nil || id.IsNil(*p.SupplierID) {
		return processing.Result{}, apperror.NewValidation("Выберите поставщика").WithDetail("field", "supplierId")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к перезаказу")
	}
	if _, err := reads.ReadOne(ctx, "customer_order", *p.CustomerOrderID); err != nil {
		return processing.Result{}, err
	}
	if _, err := reads.ReadOne(ctx, "counterparty", *p.SupplierID); err != nil {
		return processing.Result{}, err
	}

	// Lock the customer order first to serialize concurrent reorders against demand.Check.
	if err := (demand_repo.Reader{}).Lock(ctx, []id.ID{*p.CustomerOrderID}); err != nil {
		return processing.Result{}, err
	}

	co, err := s.customerOrders.ReadForProcessing(ctx, _orderDesk, *p.CustomerOrderID, false)
	if err != nil {
		return processing.Result{}, err
	}
	if !co.IsPosted() || co.Status != order_state.InProgress || co.WorkOrderID != nil {
		return processing.Result{}, apperror.NewConflict("Перезаказать можно только по проведённому заказу магазина в работе")
	}
	if co.OrganizationID == nil || co.WarehouseID == nil {
		return processing.Result{}, apperror.NewValidation("У заказа покупателя должны быть указаны организация и склад")
	}
	var targetLine *customer_order.GoodsLine
	for i := range co.Goods {
		if co.Goods[i].Code == p.OrderLine {
			targetLine = &co.Goods[i]
			break
		}
	}
	if targetLine == nil {
		return processing.Result{}, apperror.NewNotFound("Строка заказа покупателя", strconv.Itoa(p.OrderLine))
	}

	supplyMap, err := (demand_repo.Reader{}).Supply(ctx, *co.OrganizationID, co.ID)
	if err != nil {
		return processing.Result{}, err
	}
	lacking := supplyMap[demand.Key{Order: co.ID, Item: targetLine.ItemID, Characteristic: analytics.RefOf(targetLine.CharacteristicID)}].Lacking()
	if !lacking.IsPositive() {
		return processing.Result{}, apperror.NewConflict("По этой позиции нет нехватки: товар уже зарезервирован или заказан")
	}
	qty := p.Quantity
	if !qty.IsPositive() {
		qty = lacking
	}
	if qty > lacking {
		return processing.Result{}, apperror.NewValidation("Количество перезаказа превышает текущую нехватку по заказу покупателя").WithDetail("field", "quantity")
	}

	currencyID := co.CurrencyID
	if p.CurrencyID != nil && !id.IsNil(*p.CurrencyID) {
		currencyID = *p.CurrencyID
	}
	lineID := id.New()
	so := &supplier_order.SupplierOrder{
		Document:       entity.NewDocument(),
		Basis:          entity.NewTypedRef(customer_order.Definition.Name, co.ID),
		OrganizationID: new(*co.OrganizationID),
		SupplierID:     *p.SupplierID,
		ContractID:     p.ContractID,
		WarehouseID:    *co.WarehouseID,
		ExpectedDate:   p.ExpectedDate,
		CurrencyID:     currencyID,
		Status:         supplier_order.InProgress,
		Goods: []supplier_order.GoodsLine{{
			LineID:           lineID,
			LineNo:           1,
			ItemID:           targetLine.ItemID,
			CharacteristicID: analytics.CopyPtr(targetLine.CharacteristicID),
			Quantity:         qty,
			Price:            p.Price,
			CustomerOrderID:  &co.ID,
		}},
	}
	ext := SupplierOrderGoodsExtension.OfLine(so, lineID)
	ext.ExternalNumber = strings.TrimSpace(p.ExternalNumber)
	ext.ExpectedDate = p.ExpectedDate
	ext.SupplierStatus = soauto.StatusOrdered

	audit.EnrichCreatedByDirect(ctx, &so.CreatedBy, &so.UpdatedBy)
	if p.Post {
		err = s.supplierOrders.CreateAndPostForProcessing(ctx, _orderDesk, so)
	} else {
		err = s.supplierOrders.CreateDraftForProcessing(ctx, _orderDesk, so)
	}
	if err != nil {
		return processing.Result{}, err
	}

	// Determine whether this line already had history to distinguish reorder from first order.
	eventKind := order_line_statuses.EventOrdered
	prior, err := order_desk_repo.History(ctx, co.ID, []string{order_line_statuses.OrderLineKey(p.OrderLine)})
	if err == nil && len(prior) > 0 {
		eventKind = order_line_statuses.EventReordered
	}
	expectedStr := ""
	if p.ExpectedDate != nil {
		expectedStr = p.ExpectedDate.String()
	}
	if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
		CustomerOrderID: co.ID,
		OrderLine:       order_line_statuses.OrderLineKey(p.OrderLine),
		SupplierOrderID: so.ID,
		SupplierLine:    strconv.Itoa(so.Goods[0].Code),
		Status:          eventKind,
		ExternalNumber:  ext.ExternalNumber,
		ExpectedDate:    expectedStr,
		ItemID:          targetLine.ItemID,
		RefusalReason:   strings.TrimSpace(p.Comment),
		AuthorID:        currentAuthorID(ctx),
	}); err != nil {
		return processing.Result{}, err
	}

	msg := "Создан черновик заказа поставщику № " + so.Number
	if p.Post {
		msg = "Оформлен и проведён заказ поставщику № " + so.Number
	}
	return processing.Output(msg, struct {
		SupplierOrderID id.ID  `json:"supplierOrderId"`
		Number          string `json:"number"`
		Posted          bool   `json:"posted"`
	}{so.ID, so.Number, so.IsPosted()})
}

func (s *orderDeskService) substitute(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	if p.CustomerOrderID == nil || id.IsNil(*p.CustomerOrderID) {
		return processing.Result{}, apperror.NewValidation("Укажите заказ покупателя").WithDetail("field", "customerOrderId")
	}
	if p.OrderLine <= 0 {
		return processing.Result{}, apperror.NewValidation("Укажите строку заказа покупателя").WithDetail("field", "orderLine")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к замене артикула")
	}
	if _, err := reads.ReadOne(ctx, "customer_order", *p.CustomerOrderID); err != nil {
		return processing.Result{}, err
	}

	// Resolve or lazily create the target replacement item.
	newItemID, newBrandID, newArticle, err := s.resolveSubstituteItem(ctx, reads, p)
	if err != nil {
		return processing.Result{}, err
	}

	// Lock customer order first (consistent lock order: customer_order -> supplier_order).
	if err := (demand_repo.Reader{}).Lock(ctx, []id.ID{*p.CustomerOrderID}); err != nil {
		return processing.Result{}, err
	}

	coSnapshot, err := s.customerOrders.ReadForProcessing(ctx, _orderDesk, *p.CustomerOrderID, false)
	if err != nil {
		return processing.Result{}, err
	}
	if !coSnapshot.IsPosted() || coSnapshot.Status != order_state.InProgress || coSnapshot.WorkOrderID != nil {
		return processing.Result{}, apperror.NewConflict("Заменить артикул можно только в проведённом заказе магазина в работе")
	}
	if p.CustomerOrderVersion > 0 && coSnapshot.Version != p.CustomerOrderVersion {
		return processing.Result{}, apperror.NewConflict("Заказ покупателя изменился. Обновите стол заказов")
	}

	// Check fitment against the customer order's vehicle when available.
	fitmentConfirmed := p.FitmentChecked
	if carID := CustomerOrderExtension.Read(coSnapshot).VehicleID; carID != nil && !id.IsNil(newBrandID) && newArticle != "" {
		if norm, err := parts.Article(newArticle); err == nil {
			car, err := vehicle_repo.CardOf(ctx, *carID)
			if err != nil {
				return processing.Result{}, err
			}
			if car.ModelID != nil {
				partKey := parts.Part{BrandID: newBrandID, Article: norm}
				fitments, err := parts_repo.Fitments(ctx, reads, []parts.Part{partKey}, *car.ModelID, uid(car.TrimID))
				if err != nil {
					return processing.Result{}, err
				}
				verdict := parts.Assess(partKey, *car.ModelID, uid(car.TrimID), fitments[partKey])
				switch verdict.Status {
				case parts.Excluded:
					return processing.Result{}, apperror.NewValidation("Замена не подходит к автомобилю заказа: " + verdict.Note).WithDetail("field", "newItemId")
				case parts.Fits:
					fitmentConfirmed = true
				case parts.Check:
					if !p.FitmentChecked {
						return processing.Result{}, apperror.NewValidation("Подтвердите применяемость нового артикула к автомобилю заказа").WithDetail("field", "fitmentChecked")
					}
				}
			}
		}
	}

	// Load current line balances to determine shipped / reserved / replaceable quantity.
	snap, err := order_desk_repo.SupplyBalances(ctx, []id.ID{coSnapshot.ID})
	if err != nil {
		return processing.Result{}, err
	}
	_, orderLinesMap, err := order_desk_repo.OrdersData(ctx, []id.ID{coSnapshot.ID})
	if err != nil {
		return processing.Result{}, err
	}
	var oldLineData *order_desk_repo.OrderLine
	for i := range orderLinesMap[coSnapshot.ID] {
		if orderLinesMap[coSnapshot.ID][i].Code == p.OrderLine {
			oldLineData = &orderLinesMap[coSnapshot.ID][i]
			break
		}
	}
	if oldLineData == nil {
		return processing.Result{}, apperror.NewNotFound("Строка заказа покупателя", strconv.Itoa(p.OrderLine))
	}
	if oldLineData.ItemID == newItemID {
		return processing.Result{}, apperror.NewValidation("Выберите другой товар для замены").WithDetail("field", "newItemId")
	}

	bk := order_desk_repo.BalanceKey{OrderID: coSnapshot.ID, Code: oldLineData.Code, ItemID: oldLineData.ItemID}
	ik := order_desk_repo.ItemKey{OrderID: coSnapshot.ID, ItemID: oldLineData.ItemID}
	awaited := snap.Awaited[bk]
	reserved := min(awaited, snap.Reserved[ik])
	shipped := max(types.Quantity(0), oldLineData.Quantity-oldLineData.Cancelled-awaited)
	replaceable := max(types.Quantity(0), awaited-reserved)
	// If nothing is shipped yet and reserve comes only from the order's own line reserve, allow replacing full awaited.
	if replaceable == 0 && awaited.IsPositive() && reserved <= oldLineData.Reserve {
		replaceable = awaited
	}
	if !replaceable.IsPositive() {
		return processing.Result{}, apperror.NewConflict("Нельзя заменить строку: товар уже отгружен или поступил в резерв")
	}
	qty := p.Quantity
	if !qty.IsPositive() {
		qty = replaceable
	}
	if qty > replaceable {
		return processing.Result{}, apperror.NewValidation("Количество замены превышает доступный к замене остаток строки").WithDetail("field", "quantity")
	}

	// If a supplier order line was specified, mark refusal + substitute article on it first so supplier_orders releases demand.
	var supplierOrderID id.ID
	var supplierLineStr string
	if p.SupplierOrderID != nil && !id.IsNil(*p.SupplierOrderID) && p.SupplierLineCode > 0 {
		supplierOrderID = *p.SupplierOrderID
		supplierLineStr = strconv.Itoa(p.SupplierLineCode)
		receivedByLine, err := order_desk_repo.ReceiptTotalsBySupplierLine(ctx, supplierOrderID)
		if err != nil {
			return processing.Result{}, err
		}
		if err := s.supplierOrders.UpdateForProcessing(ctx, _orderDesk, supplierOrderID, func(so *supplier_order.SupplierOrder) error {
			if p.SupplierOrderVersion > 0 && so.Version != p.SupplierOrderVersion {
				return apperror.NewConflict("Заказ поставщику изменился. Обновите стол заказов")
			}
			if so.Status.Closed() {
				return apperror.NewConflict("Заказ поставщику закрыт")
			}
			var line *supplier_order.GoodsLine
			for i := range so.Goods {
				if so.Goods[i].Code == p.SupplierLineCode {
					line = &so.Goods[i]
					break
				}
			}
			if line == nil {
				return apperror.NewNotFound("Строка заказа поставщику", supplierLineStr)
			}
			avail := line.Quantity - line.Refused - line.Cancelled - receivedByLine[line.Code]
			refusePart := min(qty, max(types.Quantity(0), avail))
			if refusePart.IsPositive() {
				line.Refused += refusePart
			}
			ext := SupplierOrderGoodsExtension.OfLine(so, line.LineID)
			ext.SupplierStatus = soauto.StatusSubstituted
			ext.SubstituteArticle = newArticle
			if c := strings.TrimSpace(p.Comment); c != "" {
				ext.RefusalReason = c
			}
			return nil
		}); err != nil {
			return processing.Result{}, err
		}
	}

	// Preserve original requested article; fallback to the original item's article if it was never filled.
	origRequested := strings.TrimSpace(oldLineData.RequestedArticle)
	if origRequested == "" {
		origRequested = strings.TrimSpace(oldLineData.Article)
	}
	origArticle := strings.TrimSpace(oldLineData.Article)
	if origArticle == "" {
		origArticle = origRequested
	}

	var targetLineID id.ID
	var updatedDoc *customer_order.CustomerOrder
	var split bool
	var originCode int

	if err := s.customerOrders.UpdateForProcessing(ctx, _orderDesk, coSnapshot.ID, func(doc *customer_order.CustomerOrder) error {
		if p.CustomerOrderVersion > 0 && doc.Version != p.CustomerOrderVersion {
			return apperror.NewConflict("Заказ покупателя изменился. Обновите стол заказов")
		}
		var line *customer_order.GoodsLine
		for i := range doc.Goods {
			if doc.Goods[i].Code == p.OrderLine {
				line = &doc.Goods[i]
				break
			}
		}
		if line == nil {
			return apperror.NewNotFound("Строка заказа покупателя", strconv.Itoa(p.OrderLine))
		}
		newPrice := line.Price
		if p.Price != nil {
			newPrice = *p.Price
		}
		if qty == line.Quantity && shipped == 0 {
			// Full in-place replacement: keeps stable line code and original requested article.
			line.ItemID = newItemID
			line.Reserve = 0
			line.Price = newPrice
			line.Amount = 0
			line.VATRateID = nil
			ext := CustomerOrderGoodsExtension.OfLine(doc, line.LineID)
			ext.RequestedArticle = origRequested
			ext.FitmentChecked = fitmentConfirmed
			targetLineID = line.LineID
			originCode = ext.OriginLineCode
		} else {
			// Partial replacement: keep shipped/reserved on original line, create linked replacement line.
			split = true
			line.Quantity -= qty
			if line.Reserve > line.Quantity {
				line.Reserve = line.Quantity
			}
			line.Amount = 0
			newLineID := id.New()
			doc.Goods = append(doc.Goods, customer_order.GoodsLine{
				LineID:   newLineID,
				LineNo:   len(doc.Goods) + 1,
				ItemID:   newItemID,
				Quantity: qty,
				Reserve:  0,
				Price:    newPrice,
			})
			ext := CustomerOrderGoodsExtension.OfLine(doc, newLineID)
			ext.RequestedArticle = origRequested
			ext.FitmentChecked = fitmentConfirmed
			ext.OriginLineCode = line.Code
			targetLineID = newLineID
			originCode = line.Code
		}
		for i := range doc.Goods {
			doc.Goods[i].LineNo = i + 1
		}
		updatedDoc = doc
		return nil
	}); err != nil {
		return processing.Result{}, err
	}

	newLineCode := p.OrderLine
	if updatedDoc != nil {
		for _, l := range updatedDoc.Goods {
			if l.LineID == targetLineID {
				newLineCode = l.Code
				break
			}
		}
	}

	comment := strings.TrimSpace(p.Comment)
	if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
		CustomerOrderID:   coSnapshot.ID,
		OrderLine:         order_line_statuses.OrderLineKey(newLineCode),
		SupplierOrderID:   supplierOrderID,
		SupplierLine:      supplierLineStr,
		Status:            order_line_statuses.EventSubstituted,
		OriginalArticle:   origArticle,
		SubstituteArticle: newArticle,
		ItemID:            newItemID,
		RefusalReason:     comment,
		AuthorID:          currentAuthorID(ctx),
	}); err != nil {
		return processing.Result{}, err
	}
	if split && newLineCode != p.OrderLine {
		if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
			CustomerOrderID:   coSnapshot.ID,
			OrderLine:         order_line_statuses.OrderLineKey(p.OrderLine),
			SupplierOrderID:   supplierOrderID,
			SupplierLine:      supplierLineStr,
			Status:            order_line_statuses.EventSubstituted,
			OriginalArticle:   origArticle,
			SubstituteArticle: newArticle,
			ItemID:            newItemID,
			RefusalReason:     fmt.Sprintf("Частичная замена перенесена в строку %d. %s", newLineCode, comment),
			AuthorID:          currentAuthorID(ctx),
		}); err != nil {
			return processing.Result{}, err
		}
	}

	return processing.Output("Артикул заменён с сохранением исходного запроса", struct {
		CustomerOrderID  id.ID  `json:"customerOrderId"`
		LineCode         int    `json:"lineCode"`
		OriginLineCode   int    `json:"originLineCode,omitempty"`
		NewItemID        id.ID  `json:"newItemId"`
		RequestedArticle string `json:"requestedArticle"`
		Article          string `json:"article"`
	}{coSnapshot.ID, newLineCode, originCode, newItemID, origRequested, newArticle})
}

func (s *orderDeskService) resolveSubstituteItem(ctx context.Context, reads *readaccess.Service, p orderDeskParams) (itemID, brandID id.ID, article string, err error) {
	if p.NewItemID != nil && !id.IsNil(*p.NewItemID) {
		if _, err := reads.ReadOne(ctx, "item", *p.NewItemID); err != nil {
			return id.Nil(), id.Nil(), "", err
		}
		cards, err := parts_repo.Cards(ctx, []id.ID{*p.NewItemID}, nil)
		if err != nil {
			return id.Nil(), id.Nil(), "", err
		}
		if len(cards) == 0 {
			return id.Nil(), id.Nil(), "", apperror.NewNotFound("Номенклатура", p.NewItemID.String())
		}
		return cards[0].ID, cards[0].BrandID, cards[0].Article, nil
	}
	if p.NewBrandID == nil || id.IsNil(*p.NewBrandID) || strings.TrimSpace(p.NewArticle) == "" {
		return id.Nil(), id.Nil(), "", apperror.NewValidation("Выберите товар замены либо укажите бренд и артикул замены").WithDetail("field", "newItemId")
	}
	if _, err := reads.ReadOne(ctx, "part_brand", *p.NewBrandID); err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	norm, err := parts.Article(p.NewArticle)
	if err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	key := p.NewBrandID.String() + ":" + norm
	if err := parts_repo.Lock(ctx, key); err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	existing, err := parts_repo.Cards(ctx, nil, []parts.Part{{BrandID: *p.NewBrandID, Article: norm}})
	if err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	if len(existing) > 0 {
		if _, err := reads.ReadOne(ctx, "item", existing[0].ID); err != nil {
			return id.Nil(), id.Nil(), "", err
		}
		return existing[0].ID, existing[0].BrandID, existing[0].Article, nil
	}
	brandNames := safeReadableNames(ctx, reads, "part_brand", []id.ID{*p.NewBrandID})
	name := strings.TrimSpace(p.NewName)
	if name == "" {
		name = strings.TrimSpace(brandNames[*p.NewBrandID] + " " + strings.TrimSpace(p.NewArticle))
	}
	it := &item.Item{Catalog: entity.NewCatalog("", name), Kind: item.Goods, Unit: "шт.", Article: strings.TrimSpace(p.NewArticle)}
	ItemExtension.Of(it).BrandID = new(*p.NewBrandID)
	if err := s.createItem(ctx, it); err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	if _, err := reads.ReadOne(ctx, "item", it.ID); err != nil {
		return id.Nil(), id.Nil(), "", err
	}
	return it.ID, *p.NewBrandID, it.Article, nil
}

type pickIssuePlan struct {
	CustomerOrderID     id.ID           `json:"customerOrderId"`
	CustomerOrderNumber string          `json:"customerOrderNumber"`
	WarehouseID         id.ID           `json:"warehouseId"`
	BinsEnabled         bool            `json:"binsEnabled"`
	Lines               []pickIssueLine `json:"lines"`
}

type pickIssueLine struct {
	OrderLine        int            `json:"orderLine"`
	ItemID           id.ID          `json:"itemId"`
	ItemName         string         `json:"itemName"`
	Article          string         `json:"article,omitempty"`
	RequestedArticle string         `json:"requestedArticle,omitempty"`
	Quantity         types.Quantity `json:"quantity"`
	FromReserve      types.Quantity `json:"fromReserve"`
	BinID            *id.ID         `json:"binId,omitempty"`
	BinName          string         `json:"binName,omitempty"`
	ZoneLabel        string         `json:"zoneLabel,omitempty"`
	Location         string         `json:"location,omitempty"`
}

func (s *orderDeskService) buildIssueDraft(ctx context.Context, p orderDeskParams) (*customer_order.CustomerOrder, *goods_issue.GoodsIssue, pickIssuePlan, error) {
	if p.CustomerOrderID == nil || id.IsNil(*p.CustomerOrderID) {
		return nil, nil, pickIssuePlan{}, apperror.NewValidation("Укажите заказ покупателя").WithDetail("field", "customerOrderId")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, nil, pickIssuePlan{}, apperror.NewForbidden("Нет доступа к подбору при выдаче")
	}
	if _, err := reads.ReadOne(ctx, "customer_order", *p.CustomerOrderID); err != nil {
		return nil, nil, pickIssuePlan{}, err
	}
	if !canReadOrderDeskRegisters(ctx, reads) {
		return nil, nil, pickIssuePlan{}, apperror.NewForbidden("Нет прав на чтение остатков и заказов")
	}
	co, err := s.customerOrders.ReadForProcessing(ctx, _orderDesk, *p.CustomerOrderID, false)
	if err != nil {
		return nil, nil, pickIssuePlan{}, err
	}
	if !co.IsPosted() || co.Status != order_state.InProgress || co.WorkOrderID != nil {
		return nil, nil, pickIssuePlan{}, apperror.NewValidation("По заказу покупателя нечего отгружать: заказ должен быть проведён и находиться в работе")
	}
	if co.OrganizationID == nil || co.WarehouseID == nil {
		return nil, nil, pickIssuePlan{}, apperror.NewValidation("У заказа покупателя должны быть указаны организация и склад")
	}

	awaitedList, err := customer_orders.Register.Balances(ctx, accumulation.Filter{"customer_order_id": co.ID})
	if err != nil {
		return nil, nil, pickIssuePlan{}, err
	}
	type olKey struct {
		line       string
		item, char id.ID
	}
	left := map[olKey]types.Quantity{}
	for _, b := range awaitedList {
		left[olKey{b.OrderLine, b.ItemID, b.CharacteristicID}] += b.Quantity
	}
	reservedList, err := stock.Register.Balances(ctx, accumulation.Filter{
		"organization_id": *co.OrganizationID, "warehouse_id": *co.WarehouseID, "customer_order_id": co.ID,
	})
	if err != nil {
		return nil, nil, pickIssuePlan{}, err
	}
	type icKey struct{ item, char id.ID }
	reserve := map[icKey]types.Quantity{}
	for _, b := range reservedList {
		reserve[icKey{b.ItemID, b.CharacteristicID}] += b.Quantity
	}

	itemIDs := make([]id.ID, 0, len(co.Goods))
	for _, l := range co.Goods {
		itemIDs = append(itemIDs, l.ItemID)
	}
	free := map[id.ID]types.Quantity{}
	if !p.OnlyReady {
		if free, err = order_desk_repo.FreeStock(ctx, *co.OrganizationID, *co.WarehouseID, uniqueIDs(itemIDs)); err != nil {
			return nil, nil, pickIssuePlan{}, err
		}
	}

	issue := &goods_issue.GoodsIssue{
		Document:        entity.NewDocument(),
		Basis:           entity.NewTypedRef(customer_order.Definition.Name, co.ID),
		OrganizationID:  new(*co.OrganizationID),
		PayerID:         copyIDPtr(co.PayerID),
		ContractID:      copyIDPtr(co.ContractID),
		CustomerID:      co.CustomerID,
		WarehouseID:     new(*co.WarehouseID),
		CurrencyID:      co.CurrencyID,
		VATMode:         co.VATMode,
		CustomerOrderID: &co.ID,
	}

	for _, line := range co.Goods {
		if p.OrderLine > 0 && line.Code != p.OrderLine {
			continue
		}
		charID := analytics.RefOf(line.CharacteristicID)
		need := min(line.Quantity, left[olKey{customer_orders.Line(line.Code), line.ItemID, charID}])
		if !need.IsPositive() {
			continue
		}
		fromReserve := max(types.Quantity(0), min(need, reserve[icKey{line.ItemID, charID}]))
		var shipQty types.Quantity
		if p.OnlyReady {
			shipQty = fromReserve
		} else {
			fromFree := max(types.Quantity(0), min(need-fromReserve, free[line.ItemID]))
			free[line.ItemID] -= fromFree
			shipQty = fromReserve + fromFree
		}
		if !shipQty.IsPositive() {
			continue
		}
		reserve[icKey{line.ItemID, charID}] -= fromReserve

		amount, err := pricing.RestAmount(line.Price, line.Amount, line.Quantity, shipQty)
		if err != nil {
			return nil, nil, pickIssuePlan{}, apperror.NewInternal(fmt.Errorf("issue amount for line %d: %w", line.Code, err))
		}
		tax, err := proportion.Of(line.VATAmount, shipQty, line.Quantity)
		if err != nil {
			return nil, nil, pickIssuePlan{}, apperror.NewInternal(fmt.Errorf("issue tax for line %d: %w", line.Code, err))
		}
		total := amount
		if co.VATMode == vat.OnTop {
			total += tax
		}
		issue.Goods = append(issue.Goods, goods_issue.GoodsLine{
			LineID:           id.New(),
			LineNo:           len(issue.Goods) + 1,
			ItemID:           line.ItemID,
			CharacteristicID: analytics.CopyPtr(line.CharacteristicID),
			SeriesID:         analytics.CopyPtr(line.SeriesID),
			ItemKind:         line.ItemKind,
			Unit:             line.Unit,
			TimeNorm:         line.TimeNorm,
			Tariff:           line.Tariff,
			Quantity:         shipQty,
			Reserve:          fromReserve,
			Price:            line.Price,
			Amount:           amount,
			VATRateID:        copyIDPtr(line.VATRateID),
			VATAmount:        tax,
			Total:            total,
			OrderLine:        new(line.Code),
		})
	}
	if len(issue.Goods) == 0 {
		return nil, nil, pickIssuePlan{}, apperror.NewValidation("Нет готовых позиций для выдачи по заказу покупателя")
	}

	binsOn, err := s.binsEnabled(ctx)
	if err != nil {
		return nil, nil, pickIssuePlan{}, err
	}
	binInfoByID := map[id.ID]order_desk.BinStock{}
	if binsOn {
		if binInfoByID, err = applyBinsToIssue(ctx, issue, s.binsEnabled); err != nil {
			return nil, nil, pickIssuePlan{}, err
		}
	}

	_, orderLinesMap, err := order_desk_repo.OrdersData(ctx, []id.ID{co.ID})
	if err != nil {
		return nil, nil, pickIssuePlan{}, err
	}
	lineMeta := make(map[int]order_desk_repo.OrderLine, len(orderLinesMap[co.ID]))
	for _, l := range orderLinesMap[co.ID] {
		lineMeta[l.Code] = l
	}

	plan := pickIssuePlan{
		CustomerOrderID:     co.ID,
		CustomerOrderNumber: co.Number,
		WarehouseID:         *co.WarehouseID,
		BinsEnabled:         binsOn,
		Lines:               make([]pickIssueLine, 0, len(issue.Goods)),
	}
	for _, gl := range issue.Goods {
		code := 0
		if gl.OrderLine != nil {
			code = *gl.OrderLine
		}
		lm := lineMeta[code]
		pl := pickIssueLine{
			OrderLine:        code,
			ItemID:           gl.ItemID,
			ItemName:         lm.ItemName,
			Article:          lm.Article,
			RequestedArticle: lm.RequestedArticle,
			Quantity:         gl.Quantity,
			FromReserve:      gl.Reserve,
			BinID:            gl.BinID,
		}
		if gl.BinID != nil {
			if b, ok := binInfoByID[*gl.BinID]; ok {
				pl.BinName = b.BinName
				pl.ZoneLabel = b.Zone.Label()
				pl.Location = formatBinLocation(b.Rack, b.Row, b.Shelf)
			}
		} else if binsOn {
			pl.BinName = "Вне ячеек"
		}
		plan.Lines = append(plan.Lines, pl)
	}
	return co, issue, plan, nil
}

func (s *orderDeskService) pickIssue(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	_, _, plan, err := s.buildIssueDraft(ctx, p)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Подобрано строк к выдаче: "+strconv.Itoa(len(plan.Lines)), plan)
}

func (s *orderDeskService) createIssue(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	_, issue, plan, err := s.buildIssueDraft(ctx, p)
	if err != nil {
		return processing.Result{}, err
	}
	audit.EnrichCreatedByDirect(ctx, &issue.CreatedBy, &issue.UpdatedBy)
	if err := s.goodsIssues.CreateDraftForProcessing(ctx, _orderDesk, issue); err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Создана расходная накладная № "+issue.Number, struct {
		GoodsIssueID id.ID           `json:"goodsIssueId"`
		Number       string          `json:"number"`
		Lines        []pickIssueLine `json:"lines"`
	}{issue.ID, issue.Number, plan.Lines})
}

func (s *orderDeskService) labels(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к печати этикеток заказа")
	}
	binsOn, err := s.binsEnabled(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	canReadBins := binsOn && canReadBinRegisters(ctx, reads)
	canReadBarcodes := reads.RequireFields(ctx, "item_barcode", "name", "owner_id") == nil

	var labelItems []printforms.OrderLabelItem

	if p.ReceiptID != nil && !id.IsNil(*p.ReceiptID) {
		if _, err := reads.ReadOne(ctx, "goods_receipt", *p.ReceiptID); err != nil {
			return processing.Result{}, err
		}
		recLines, err := order_desk_repo.ReceiptOrderLines(ctx, *p.ReceiptID)
		if err != nil {
			return processing.Result{}, err
		}
		if len(recLines) == 0 {
			return processing.Result{}, apperror.NewValidation("В приходной накладной нет проведённых строк под заказы покупателей")
		}
		orderIDs := make([]id.ID, 0, len(recLines))
		binIDs := make([]id.ID, 0, len(recLines))
		itemIDs := make([]id.ID, 0, len(recLines))
		for _, rl := range recLines {
			orderIDs = append(orderIDs, rl.CustomerOrderID)
			itemIDs = append(itemIDs, rl.ItemID)
			if rl.BinID != nil {
				binIDs = append(binIDs, *rl.BinID)
			}
		}
		allowedOrders, err := readableIDs(ctx, reads, "customer_order", uniqueIDs(orderIDs))
		if err != nil {
			return processing.Result{}, err
		}
		headers, linesByOrder, err := order_desk_repo.OrdersData(ctx, allowedOrders)
		if err != nil {
			return processing.Result{}, err
		}
		headerByID := make(map[id.ID]order_desk_repo.OrderHeader, len(headers))
		var custIDs, whIDs, vehIDs []id.ID
		for _, h := range headers {
			headerByID[h.ID] = h
			custIDs = append(custIDs, h.CustomerID)
			whIDs = append(whIDs, h.WarehouseID)
			if h.VehicleID != nil {
				vehIDs = append(vehIDs, *h.VehicleID)
			}
		}
		customerNames := safeReadableNames(ctx, reads, "counterparty", uniqueIDs(custIDs))
		warehouseNames := safeReadableNames(ctx, reads, "warehouse", uniqueIDs(whIDs))
		vehicleNames := safeReadableNames(ctx, reads, "vehicle", uniqueIDs(vehIDs))
		barcodes := map[id.ID]string{}
		if canReadBarcodes {
			barcodes, _ = order_desk_repo.ItemBarcodes(ctx, uniqueIDs(itemIDs))
		}
		binsMap := map[id.ID]order_desk.BinStock{}
		if canReadBins {
			binsMap, _ = order_desk_repo.BinInfo(ctx, uniqueIDs(binIDs))
		}
		showVehicle := reads.RequireFields(ctx, "customer_order", "vehicle_id") == nil
		showVIN := reads.RequireFields(ctx, "customer_order", "vin") == nil
		showRequested := reads.RequireFields(ctx, "customer_order", "goods.requested_article") == nil

		for _, rl := range recLines {
			h, ok := headerByID[rl.CustomerOrderID]
			if !ok {
				continue
			}
			var matchLine *order_desk_repo.OrderLine
			for i := range linesByOrder[h.ID] {
				if linesByOrder[h.ID][i].ItemID == rl.ItemID {
					matchLine = &linesByOrder[h.ID][i]
					break
				}
			}
			if matchLine == nil {
				continue
			}
			binDisplay := ""
			if canReadBins && rl.BinID != nil {
				if b, ok := binsMap[*rl.BinID]; ok {
					binDisplay = formatBinDisplay(b)
				}
			}
			copies := p.Copies
			if copies <= 0 {
				copies = quantityCopies(rl.Quantity)
			}
			itemLabel := printforms.OrderLabelItem{
				OrderNumber:    h.Number,
				CustomerName:   customerNames[h.CustomerID],
				VehicleDisplay: formatVehicleDisplay(showVehicle, showVIN, h.VehicleID, vehicleNames, h.VIN),
				BrandName:      matchLine.BrandName,
				Article:        matchLine.Article,
				ItemName:       matchLine.ItemName,
				Barcode:        barcodes[rl.ItemID],
				BinDisplay:     binDisplay,
				QuantityLabel:  formatQty(rl.Quantity, matchLine.Unit),
				WarehouseName:  warehouseNames[rl.WarehouseID],
				Copies:         copies,
			}
			if showRequested {
				itemLabel.RequestedArticle = matchLine.RequestedArticle
			}
			labelItems = append(labelItems, itemLabel)
		}
	} else {
		if p.CustomerOrderID == nil || id.IsNil(*p.CustomerOrderID) {
			return processing.Result{}, apperror.NewValidation("Укажите заказ покупателя или приходную накладную").WithDetail("field", "customerOrderId")
		}
		if _, err := reads.ReadOne(ctx, "customer_order", *p.CustomerOrderID); err != nil {
			return processing.Result{}, err
		}
		headers, linesByOrder, err := order_desk_repo.OrdersData(ctx, []id.ID{*p.CustomerOrderID})
		if err != nil || len(headers) == 0 {
			return processing.Result{}, apperror.NewNotFound("Заказ покупателя", p.CustomerOrderID.String())
		}
		h := headers[0]
		lines := linesByOrder[h.ID]
		if len(lines) == 0 {
			return processing.Result{}, apperror.NewValidation("В заказе покупателя нет товарных строк для этикеток")
		}
		snap, err := order_desk_repo.SupplyBalances(ctx, []id.ID{h.ID})
		if err != nil {
			return processing.Result{}, err
		}
		itemIDs := make([]id.ID, 0, len(lines))
		for _, l := range lines {
			itemIDs = append(itemIDs, l.ItemID)
		}
		customerNames := safeReadableNames(ctx, reads, "counterparty", []id.ID{h.CustomerID})
		warehouseNames := safeReadableNames(ctx, reads, "warehouse", []id.ID{h.WarehouseID})
		var vehIDs []id.ID
		if h.VehicleID != nil {
			vehIDs = append(vehIDs, *h.VehicleID)
		}
		vehicleNames := safeReadableNames(ctx, reads, "vehicle", vehIDs)
		barcodes := map[id.ID]string{}
		if canReadBarcodes {
			barcodes, _ = order_desk_repo.ItemBarcodes(ctx, uniqueIDs(itemIDs))
		}
		binStocks := map[id.ID][]order_desk.BinStock{}
		if canReadBins {
			binStocks, _ = order_desk_repo.BinStocks(ctx, h.OrganizationID, h.WarehouseID, uniqueIDs(itemIDs))
		}
		showVehicle := reads.RequireFields(ctx, "customer_order", "vehicle_id") == nil
		showVIN := reads.RequireFields(ctx, "customer_order", "vin") == nil
		showRequested := reads.RequireFields(ctx, "customer_order", "goods.requested_article") == nil

		for _, l := range lines {
			if p.OrderLine > 0 && l.Code != p.OrderLine {
				continue
			}
			ik := order_desk_repo.ItemKey{OrderID: h.ID, ItemID: l.ItemID}
			qty := l.Quantity
			if res := snap.Reserved[ik]; res.IsPositive() {
				qty = min(qty, res)
			}
			binDisplay := ""
			if canReadBins {
				sorted := order_desk.SortPickBins(binStocks[l.ItemID])
				if len(sorted) > 0 && sorted[0].BinID != nil {
					binDisplay = formatBinDisplay(sorted[0])
				}
			}
			copies := p.Copies
			if copies <= 0 {
				copies = quantityCopies(qty)
			}
			itemLabel := printforms.OrderLabelItem{
				OrderNumber:    h.Number,
				CustomerName:   customerNames[h.CustomerID],
				VehicleDisplay: formatVehicleDisplay(showVehicle, showVIN, h.VehicleID, vehicleNames, h.VIN),
				BrandName:      l.BrandName,
				Article:        l.Article,
				ItemName:       l.ItemName,
				Barcode:        barcodes[l.ItemID],
				BinDisplay:     binDisplay,
				QuantityLabel:  formatQty(qty, l.Unit),
				WarehouseName:  warehouseNames[h.WarehouseID],
				Copies:         copies,
			}
			if showRequested {
				itemLabel.RequestedArticle = l.RequestedArticle
			}
			labelItems = append(labelItems, itemLabel)
		}
	}

	page, total, err := printforms.RenderOrderLabels(labelItems)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Result{
		Message: "Этикетки заказов: " + strconv.Itoa(total),
		Page:    page,
	}, nil
}

func (s *orderDeskService) notifyReady(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	if p.CustomerOrderID == nil || id.IsNil(*p.CustomerOrderID) {
		return processing.Result{}, apperror.NewValidation("Укажите заказ покупателя").WithDetail("field", "customerOrderId")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к уведомлению о готовности")
	}
	if _, err := reads.ReadOne(ctx, "customer_order", *p.CustomerOrderID); err != nil {
		return processing.Result{}, err
	}
	notified, orderNum, readyCount, totalCount, err := notifyOrderReady(ctx, *p.CustomerOrderID, "manual:"+time.Now().UTC().Format(time.RFC3339Nano), true)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output(
		fmt.Sprintf("Уведомление о готовности заказа № %s отправлено (готово %d из %d)", orderNum, readyCount, totalCount),
		struct {
			CustomerOrderID id.ID `json:"customerOrderId"`
			NotifiedUsers   int   `json:"notifiedUsers"`
			ReadyLines      int   `json:"readyLines"`
			TotalLines      int   `json:"totalLines"`
		}{*p.CustomerOrderID, notified, readyCount, totalCount},
	)
}

func recordSupplierLineEvent(ctx context.Context, customerOrderID *id.ID, explicitOrderLine int, supplierOrderID id.ID, supplierLineCode int, itemID id.ID,
	status order_line_statuses.EventKind, extNum, expectedDate, origArticle, subArticle, reason string) error {
	targetOrder := id.Nil()
	var lineKeys []string
	if customerOrderID != nil && !id.IsNil(*customerOrderID) {
		targetOrder = *customerOrderID
		if explicitOrderLine > 0 {
			lineKeys = []string{order_line_statuses.OrderLineKey(explicitOrderLine)}
		} else {
			codes, err := order_desk_repo.CustomerOrderLineCodes(ctx, targetOrder, itemID)
			if err != nil {
				return err
			}
			for _, code := range codes {
				lineKeys = append(lineKeys, order_line_statuses.OrderLineKey(code))
			}
		}
	}
	if len(lineKeys) == 0 {
		lineKeys = []string{order_line_statuses.StockSupplierLineKey(supplierLineCode)}
	}
	author := currentAuthorID(ctx)
	for _, lk := range lineKeys {
		if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
			CustomerOrderID:   targetOrder,
			OrderLine:         lk,
			SupplierOrderID:   supplierOrderID,
			SupplierLine:      strconv.Itoa(supplierLineCode),
			Status:            status,
			ExternalNumber:    extNum,
			ExpectedDate:      expectedDate,
			OriginalArticle:   origArticle,
			SubstituteArticle: subArticle,
			ItemID:            itemID,
			RefusalReason:     reason,
			AuthorID:          author,
		}); err != nil {
			return err
		}
	}
	return nil
}

func formatBinDisplay(b order_desk.BinStock) string {
	name := strings.TrimSpace(b.BinName)
	if z := b.Zone.Label(); z != "" {
		if name != "" {
			return name + " (" + z + ")"
		}
		return z
	}
	return name
}

func quantityCopies(q types.Quantity) int {
	if !q.IsPositive() {
		return 1
	}
	whole := int(math.Ceil(float64(q) / float64(types.QuantityScale)))
	if whole < 1 {
		return 1
	}
	return whole
}

func formatQty(q types.Quantity, unit string) string {
	s := strings.TrimRight(strings.TrimRight(q.String(), "0"), ".")
	if unit != "" {
		return s + " " + unit
	}
	return s
}

func copyIDPtr(v *id.ID) *id.ID {
	if v == nil {
		return nil
	}
	return new(*v)
}
