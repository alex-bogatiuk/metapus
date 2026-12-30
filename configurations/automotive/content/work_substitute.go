package content

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	request "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/repair_request"
	soauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/supplier_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/order_line_statuses"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/work_substitution"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/order_desk_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/vehicle_repo"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/work_sub_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/demand_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/vat_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _workSubstitute = "work_substitute"

type workSubstituteParams struct {
	WorkOrderID      id.ID             `json:"workOrderId" meta:"label:Заказ-наряд,ref:work_order" binding:"required"`
	WorkOrderVersion int               `json:"workOrderVersion,omitempty" meta:"label:Версия заказ-наряда"`
	LineCode         int               `json:"lineCode" meta:"label:Код строки наряда" binding:"required,gt=0"`
	Quantity         types.Quantity    `json:"quantity,omitempty" meta:"label:Количество замены"`
	NewItemID        *id.ID            `json:"newItemId,omitempty" meta:"label:Новый товар,ref:item"`
	NewBrandID       *id.ID            `json:"newBrandId,omitempty" meta:"label:Бренд замены,ref:part_brand"`
	NewArticle       string            `json:"newArticle,omitempty" meta:"label:Артикул замены" binding:"max=120"`
	NewName          string            `json:"newName,omitempty" meta:"label:Наименование замены" binding:"max=250"`
	Price            *types.MinorUnits `json:"price,omitempty" meta:"label:Новая цена"`
	SupplierID       *id.ID            `json:"supplierId,omitempty" meta:"label:Поставщик замены,ref:counterparty"`
	PurchasePrice    *types.MinorUnits `json:"purchasePrice,omitempty" meta:"label:Закупочная цена"`
	PurchaseCurrency *id.ID            `json:"purchaseCurrencyId,omitempty" meta:"label:Валюта закупки,ref:currency"`
	FitmentChecked   bool              `json:"fitmentChecked,omitempty" meta:"label:Применимость проверена"`
	ClientAgreed     bool              `json:"clientAgreed,omitempty" meta:"label:Клиент согласовал замену"`
	Comment          string            `json:"comment,omitempty" meta:"label:Комментарий" binding:"max=300"`
}

type workSubstituteService struct {
	workOrdersEnabled func(context.Context) (bool, error)
	visitRead         func(*work_order.WorkOrder) work_order_automotive.Reception
	createItem        func(context.Context, *item.Item) error
	workOrders        registry.DocumentOutput[work_order.WorkOrder, *work_order.WorkOrder]
	customerOrders    registry.DocumentOutput[customer_order.CustomerOrder, *customer_order.CustomerOrder]
	supplierOrders    registry.DocumentOutput[supplier_order.SupplierOrder, *supplier_order.SupplierOrder]
	repairRequests    *requestDocuments
}

func registerWorkSubstitute(
	reg *registry.Registry,
	visitRead func(*work_order.WorkOrder) work_order_automotive.Reception,
	repairRequests *requestDocuments,
) {
	svc := &workSubstituteService{
		workOrdersEnabled: registry.HoldOption(reg, trade.WorkOrders),
		visitRead:         visitRead,
		createItem:        registry.CatalogCreator[item.Item](reg, _workSubstitute),
		workOrders:        registry.DocumentOutputs[work_order.WorkOrder](reg, trade.WorkOrders),
		customerOrders:    registry.DocumentOutputs[customer_order.CustomerOrder](reg, nil),
		supplierOrders:    registry.DocumentOutputs[supplier_order.SupplierOrder](reg, nil),
		repairRequests:    repairRequests,
	}
	reg.RegisterProcessing(registry.Processing[workSubstituteParams]{
		Key:       _workSubstitute,
		Label:     "Замена запчасти в ремонте",
		Subsystem: "Продажи",
		Option:    trade.WorkOrders.Key(),
		Description: "Оцените, что нужно вернуть из цеха, перераспределить по обеспечению и закупке и пересогласовать с клиентом, " +
			"затем выполните согласованную замену атомарно по всей цепочке от заказа поставщику до заказ-наряда.",
		Commands: []processing.Command[workSubstituteParams]{
			{Key: "plan", Label: "Рассчитать последствия замены", Preview: svc.plan},
			{Key: "apply", Label: "Выполнить согласованную замену", Restricted: true, Run: svc.apply},
		},
	})
}

type workSubPlanView struct {
	WorkOrder    workSubOrderRefView    `json:"workOrder"`
	Target       workSubTargetView      `json:"target"`
	Replacement  workSubReplacementView `json:"replacement"`
	ReplaceQty   types.Quantity         `json:"replaceQty"`
	KeepQty      types.Quantity         `json:"keepQty"`
	FullReplace  bool                   `json:"fullReplace"`
	Blocked      bool                   `json:"blocked"`
	ToReturn     workSubReturnView      `json:"toReturn"`
	ToReallocate workSubReallocateView  `json:"toReallocate"`
	ToReagree    workSubReagreeView     `json:"toReagree"`
}

type workSubOrderRefView struct {
	ID            id.ID  `json:"id"`
	Number        string `json:"number"`
	Version       int    `json:"version"`
	Status        string `json:"status"`
	WorkshopStock bool   `json:"workshopStock"`
}

type workSubTargetView struct {
	LineID           id.ID                      `json:"lineId"`
	LineNo           int                        `json:"lineNo"`
	Code             int                        `json:"code"`
	Part             work_substitution.PartKind `json:"part"`
	WorkCode         int                        `json:"workCode,omitempty"`
	ItemID           id.ID                      `json:"itemId"`
	ItemName         string                     `json:"itemName"`
	Article          string                     `json:"article,omitempty"`
	RequestedArticle string                     `json:"requestedArticle,omitempty"`
	Quantity         types.Quantity             `json:"quantity"`
	Price            string                     `json:"price,omitempty"`
	Total            string                     `json:"total,omitempty"`
}

type workSubReplacementView struct {
	ItemID    *id.ID           `json:"itemId,omitempty"`
	ItemName  string           `json:"itemName"`
	BrandID   *id.ID           `json:"brandId,omitempty"`
	BrandName string           `json:"brandName,omitempty"`
	Article   string           `json:"article,omitempty"`
	Price     string           `json:"price,omitempty"`
	Total     string           `json:"total,omitempty"`
	FreeStock types.Quantity   `json:"freeStock"`
	Fitment   parts.Assessment `json:"fitment"`
}

type workSubIssueRefView struct {
	ID            id.ID          `json:"id"`
	Number        string         `json:"number"`
	WarehouseID   id.ID          `json:"warehouseId"`
	WarehouseName string         `json:"warehouseName,omitempty"`
	Quantity      types.Quantity `json:"quantity"`
}

type workSubReturnView struct {
	Required       bool                  `json:"required"`
	IssuedQuantity types.Quantity        `json:"issuedQuantity"`
	ReturnQuantity types.Quantity        `json:"returnQuantity"`
	Issues         []workSubIssueRefView `json:"issues"`
}

type workSubSiblingLineView struct {
	Code     int                        `json:"code"`
	Part     work_substitution.PartKind `json:"part"`
	WorkCode int                        `json:"workCode,omitempty"`
	Quantity types.Quantity             `json:"quantity"`
}

type workSubReserveTransferView struct {
	TargetSupplyLineCode int            `json:"targetSupplyLineCode"`
	WorkOrderLine        int            `json:"workOrderLine"`
	TransferQty          types.Quantity `json:"transferQty"`
}

type workSubSupplierRefusalView struct {
	SupplierOrderID     id.ID          `json:"supplierOrderId"`
	SupplierOrderNumber string         `json:"supplierOrderNumber"`
	LineCode            int            `json:"lineCode"`
	SupplierID          id.ID          `json:"supplierId"`
	SupplierName        string         `json:"supplierName,omitempty"`
	Available           types.Quantity `json:"available"`
	RefuseQty           types.Quantity `json:"refuseQty"`
	KeepQty             types.Quantity `json:"keepQty"`
	ExternalNumber      string         `json:"externalNumber,omitempty"`
	ExpectedDate        string         `json:"expectedDate,omitempty"`
}

type workSubReallocateView struct {
	HasSupplyOrder         bool                         `json:"hasSupplyOrder"`
	SupplyOrderID          *id.ID                       `json:"supplyOrderId,omitempty"`
	SupplyOrderNumber      string                       `json:"supplyOrderNumber,omitempty"`
	SupplyOrderLineCode    int                          `json:"supplyOrderLineCode,omitempty"`
	ReduceOldSupplyQty     types.Quantity               `json:"reduceOldSupplyQty"`
	NewSupplyQty           types.Quantity               `json:"newSupplyQty"`
	OtherLinesNeed         types.Quantity               `json:"otherLinesNeed"`
	OrderReserveTotal      types.Quantity               `json:"orderReserveTotal"`
	ReassignedReserve      types.Quantity               `json:"reassignedReserve"`
	AutoReleasedReserve    types.Quantity               `json:"autoReleasedReserve"`
	ReceiptReserveExcess   types.Quantity               `json:"receiptReserveExcess"`
	NewReserveFromFree     types.Quantity               `json:"newReserveFromFree"`
	NewToOrder             types.Quantity               `json:"newToOrder"`
	ReserveTransfers       []workSubReserveTransferView `json:"reserveTransfers"`
	SupplierRefusals       []workSubSupplierRefusalView `json:"supplierRefusals"`
	UntouchedSameItemLines []workSubSiblingLineView     `json:"untouchedSameItemLines"`
}

type workSubReagreeView struct {
	Required            bool   `json:"required"`
	RepairRequestID     *id.ID `json:"repairRequestId,omitempty"`
	RepairRequestNumber string `json:"repairRequestNumber,omitempty"`
	OldPrice            string `json:"oldPrice,omitempty"`
	NewPrice            string `json:"newPrice,omitempty"`
	OldTotal            string `json:"oldTotal,omitempty"`
	NewTotal            string `json:"newTotal,omitempty"`
	PriceDelta          string `json:"priceDelta,omitempty"`
	Reason              string `json:"reason"`
}

type workSubAppliedView struct {
	WorkOrderID         id.ID  `json:"workOrderId"`
	WorkOrderNumber     string `json:"workOrderNumber"`
	OldLineCode         int    `json:"oldLineCode"`
	NewLineCode         int    `json:"newLineCode"`
	NewItemID           id.ID  `json:"newItemId"`
	RequestedArticle    string `json:"requestedArticle,omitempty"`
	SupplyOrderID       *id.ID `json:"supplyOrderId,omitempty"`
	RepairRequestID     *id.ID `json:"repairRequestId,omitempty"`
	EstimateVersion     int    `json:"estimateVersion,omitempty"`
	RefusedSuppliersCnt int    `json:"refusedSuppliersCount"`
}

type resolvedSubstitute struct {
	itemID    id.ID
	brandID   id.ID
	brandName string
	article   string
	name      string
	exists    bool
}

type preparedWorkSub struct {
	wo               *work_order.WorkOrder
	target           work_substitution.WorkOrderLine
	targetItemName   string
	targetArticle    string
	otherLines       []work_substitution.WorkOrderLine
	replacement      resolvedSubstitute
	fitment          parts.Assessment
	fitmentConfirmed bool
	resolvedPrice    types.MinorUnits
	resolvedTotal    types.MinorUnits
	oldTotalReplaced types.MinorUnits
	newFreeStock     types.Quantity
	issues           []work_sub_repo.IssueBalance
	plan             work_substitution.Plan
	showPrices       bool
	showRequested    bool
}

func (s *workSubstituteService) prepare(ctx context.Context, p workSubstituteParams, createMissing bool) (*preparedWorkSub, *readaccess.Service, error) {
	on, err := s.workOrdersEnabled(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !on {
		return nil, nil, apperror.NewValidation("Включите заказ-наряды в настройках")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, nil, apperror.NewForbidden("Нет доступа к замене запчасти в ремонте")
	}
	if err := reads.RequireFields(ctx, "work_order", "number", "date", "version", "status", "organization_id", "warehouse_id", "customer_id", "currency_id",
		"goods.line_id", "goods.code", "goods.item_id", "goods.quantity",
		"materials.line_id", "materials.code", "materials.work_code", "materials.item_id", "materials.quantity"); err != nil {
		return nil, nil, err
	}
	if _, err := reads.ReadOne(ctx, "work_order", p.WorkOrderID); err != nil {
		return nil, nil, err
	}

	wo, err := s.workOrders.ReadForProcessing(ctx, _workSubstitute, p.WorkOrderID, false)
	if err != nil {
		return nil, nil, err
	}
	if wo.DeletionMark || !request.OpenForWork(wo.Status) {
		return nil, nil, apperror.NewConflict("Замена запчасти доступна только в открытом заказ-наряде в статусах «Черновик» или «В работе»")
	}
	if p.WorkOrderVersion > 0 && wo.Version != p.WorkOrderVersion {
		return nil, nil, apperror.NewConflict("Заказ-наряд изменился. Перечитайте документ")
	}

	target, others, found := locateWorkOrderLine(wo, p.LineCode)
	if !found {
		return nil, nil, apperror.NewNotFound("Строка заказ-наряда", strconv.Itoa(p.LineCode))
	}

	rep, err := s.resolveItem(ctx, reads, p, createMissing)
	if err != nil {
		return nil, nil, err
	}
	// Preview may inspect a new brand+article that does not have an item card yet:
	// use a deterministic placeholder distinct from target.ItemID for plan calculation.
	planItemID := rep.itemID
	if id.IsNil(planItemID) {
		planItemID = id.New()
	}

	// Assess vehicle fitment when the work order has a car with model.
	fitment := parts.Assessment{Status: parts.Fits}
	fitmentConfirmed := p.FitmentChecked
	if carID := s.visitRead(wo).VehicleID; carID != nil && !id.IsNil(rep.brandID) && rep.article != "" {
		if norm, err := parts.Article(rep.article); err == nil {
			canFit := reads.RequireFields(ctx, "vehicle", "model_id", "trim_id") == nil &&
				reads.RequireFields(ctx, "part_fitments", "brand_id", "article", "model_id", "trim_id", "fits", "note") == nil
			if !canFit {
				if createMissing {
					return nil, nil, apperror.NewForbidden("Нет доступа к проверке применяемости запчасти к автомобилю")
				}
				fitment = parts.Assessment{Status: parts.Check, Note: "Нет доступа к правилам применяемости"}
			} else {
				car, err := vehicle_repo.CardOf(ctx, *carID)
				if err != nil {
					return nil, nil, err
				}
				if car.ModelID != nil {
					partKey := parts.Part{BrandID: rep.brandID, Article: norm}
					fitments, err := parts_repo.Fitments(ctx, reads, []parts.Part{partKey}, *car.ModelID, uid(car.TrimID))
					if err != nil {
						return nil, nil, err
					}
					fitment = parts.Assess(partKey, *car.ModelID, uid(car.TrimID), fitments[partKey])
					if fitment.Status == parts.Fits {
						fitmentConfirmed = true
					}
				}
			}
		}
	}

	// Load target item card for display name & original article fallback.
	targetCards, err := parts_repo.Cards(ctx, []id.ID{target.ItemID}, nil)
	if err != nil {
		return nil, nil, err
	}
	targetItemName, targetArticle := "", ""
	if len(targetCards) > 0 {
		targetItemName = targetCards[0].Name
		targetArticle = targetCards[0].Article
	}
	if names := safeReadableNames(ctx, reads, "item", []id.ID{target.ItemID}); names[target.ItemID] != "" {
		targetItemName = names[target.ItemID]
	}

	replaceQty := p.Quantity
	if !replaceQty.IsPositive() {
		replaceQty = target.Quantity
	}

	// Determine new line price & totals for goods lines.
	showPrices := reads.RequireFields(ctx, "work_order", "goods.price", "goods.amount", "goods.total", "total_amount") == nil
	reqField := "goods.requested_article"
	if target.Part == work_substitution.PartMaterials {
		reqField = "materials.requested_article"
	}
	showRequested := reads.RequireFields(ctx, "work_order", reqField) == nil
	var resolvedPrice, resolvedTotal, oldTotalReplaced types.MinorUnits
	if target.Part == work_substitution.PartGoods {
		if p.Price != nil {
			resolvedPrice = *p.Price
		} else if rep.exists {
			quoted, err := s.quoteGoodsPrice(ctx, wo, rep.itemID)
			if err != nil {
				return nil, nil, err
			}
			if quoted > 0 {
				resolvedPrice = quoted
			} else {
				resolvedPrice = target.Price
			}
		} else {
			resolvedPrice = target.Price
		}
		if replaceQty > 0 && replaceQty <= target.Quantity {
			oldTotalReplaced, err = proportion.Of(target.Total, replaceQty, target.Quantity)
			if err != nil {
				return nil, nil, apperror.NewInternal(fmt.Errorf("proportional old total: %w", err))
			}
			resolvedTotal, err = s.quoteGoodsTotal(ctx, wo, rep.itemID, replaceQty, resolvedPrice)
			if err != nil {
				return nil, nil, err
			}
		}
	}

	// Read WIP strictly for this target line code.
	issuedQty, issues, err := work_sub_repo.IssuedForLine(ctx, wo.ID, target.Code)
	if err != nil {
		return nil, nil, err
	}

	// Read active supplying customer order and open supplier lines.
	supplyOrder, err := work_sub_repo.ActiveSupplyOrder(ctx, wo.ID, target.ItemID)
	if err != nil {
		return nil, nil, err
	}
	var supplierLines []work_substitution.SupplierOrderLine
	if supplyOrder != nil {
		supplierLines, err = work_sub_repo.OpenSupplierLines(ctx, supplyOrder.ID, target.ItemID)
		if err != nil {
			return nil, nil, err
		}
	}

	// Free stock of replacement item in the work order warehouse.
	var newFreeStock types.Quantity
	if rep.exists && wo.OrganizationID != nil && !id.IsNil(wo.Warehouse()) {
		freeMap, err := order_desk_repo.FreeStock(ctx, *wo.OrganizationID, wo.Warehouse(), []id.ID{rep.itemID})
		if err != nil {
			return nil, nil, err
		}
		newFreeStock = freeMap[rep.itemID]
	}

	// Linked repair request (if any).
	rrRef, err := work_sub_repo.LinkedRepairRequest(ctx, wo.ID)
	if err != nil {
		return nil, nil, err
	}
	if rrRef != nil {
		rc, err := work_sub_repo.OriginReasonCode(ctx, rrRef.ID, target.LineID)
		if err != nil {
			return nil, nil, err
		}
		rrRef.ReasonCode = rc
	}

	plan, err := work_substitution.ComputePlan(work_substitution.PlanInput{
		Target:              target,
		ReplaceQty:          replaceQty,
		NewItemID:           planItemID,
		NewPrice:            resolvedPrice,
		NewTotal:            resolvedTotal,
		OldTotalForReplaced: oldTotalReplaced,
		NewFreeStock:        newFreeStock,
		IssuedToTarget:      issuedQty,
		OtherSameItemLines:  others,
		SupplyOrder:         supplyOrder,
		SupplierLines:       supplierLines,
		RepairRequest:       rrRef,
	})
	if err != nil {
		return nil, nil, err
	}

	return &preparedWorkSub{
		wo:               wo,
		target:           target,
		targetItemName:   targetItemName,
		targetArticle:    targetArticle,
		otherLines:       others,
		replacement:      rep,
		fitment:          fitment,
		fitmentConfirmed: fitmentConfirmed,
		resolvedPrice:    resolvedPrice,
		resolvedTotal:    resolvedTotal,
		oldTotalReplaced: oldTotalReplaced,
		newFreeStock:     newFreeStock,
		issues:           issues,
		plan:             plan,
		showPrices:       showPrices,
		showRequested:    showRequested,
	}, reads, nil
}

func (s *workSubstituteService) plan(ctx context.Context, p workSubstituteParams) (processing.Result, error) {
	prep, reads, err := s.prepare(ctx, p, false)
	if err != nil {
		return processing.Result{}, err
	}
	view := s.buildPlanView(ctx, reads, prep)
	msg := "Последствия замены рассчитаны"
	if view.Blocked {
		msg = "Замена заблокирована: сначала верните детали из цеха"
	}
	return processing.Output(msg, view)
}

func (s *workSubstituteService) apply(ctx context.Context, p workSubstituteParams) (processing.Result, error) {
	on, err := s.workOrdersEnabled(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	if !on {
		return processing.Result{}, apperror.NewValidation("Включите заказ-наряды в настройках")
	}

	// Lock work order FIRST (matching workshop_repo.LockFor and work_supply lock order).
	if _, err := (work_supply_repo.Reader{}).LockWorkOrder(ctx, p.WorkOrderID); err != nil {
		return processing.Result{}, err
	}
	if so, err := work_sub_repo.ActiveSupplyOrder(ctx, p.WorkOrderID, id.Nil()); err != nil {
		return processing.Result{}, err
	} else if so != nil {
		if err := (demand_repo.Reader{}).Lock(ctx, []id.ID{so.ID}); err != nil {
			return processing.Result{}, err
		}
	}

	prep, _, err := s.prepare(ctx, p, true)
	if err != nil {
		return processing.Result{}, err
	}
	if !prep.replacement.exists || id.IsNil(prep.replacement.itemID) {
		return processing.Result{}, apperror.NewValidation("Выберите товар замены").WithDetail("field", "newItemId")
	}

	// Fitment guards.
	switch prep.fitment.Status {
	case parts.Excluded:
		return processing.Result{}, apperror.NewValidation("Замена не подходит к автомобилю наряда: " + prep.fitment.Note).WithDetail("field", "newItemId")
	case parts.Check:
		if !prep.fitmentConfirmed {
			return processing.Result{}, apperror.NewValidation("Подтвердите применяемость нового артикула к автомобилю наряда").WithDetail("field", "fitmentChecked")
		}
	}

	// Return-from-workshop guard (strictly for this lineCode!).
	if prep.plan.Blocked {
		nums := make([]string, 0, len(prep.issues))
		for _, is := range prep.issues {
			if is.Number != "" {
				nums = append(nums, "№ "+is.Number)
			}
		}
		detail := ""
		if len(nums) > 0 {
			detail = " (выдачи: " + strings.Join(nums, ", ") + ")"
		}
		return processing.Result{}, apperror.NewConflict(fmt.Sprintf(
			"По строке %d в цехе числится %s; требуется вернуть %s документом «Возврат из цеха»%s перед заменой",
			prep.target.Code,
			trimQty(prep.plan.ToReturn.IssuedQuantity),
			trimQty(prep.plan.ToReturn.ReturnQuantity),
			detail,
		))
	}

	// Client re-agreement guard.
	if prep.plan.ToReagree.Required && !p.ClientAgreed {
		return processing.Result{}, apperror.NewBusinessRule("AUTO_NOT_AGREED",
			"Для замены детали требуется согласование с клиентом. Отметьте подтверждение согласования после пересогласования условий")
	}

	// Margin guard for goods lines (enforced even if work_order is still a draft!).
	if prep.target.Part == work_substitution.PartGoods {
		goodsKind := item.Goods
		linePrice := prep.resolvedPrice
		lineAmount, err := pricing.LineAmount(linePrice, prep.plan.ReplaceQty)
		if err != nil {
			return processing.Result{}, apperror.NewValidation("Проверьте цену и количество замены")
		}
		var customSources []parts_repo.Bound
		newLineProbeID := id.New()
		if p.SupplierID != nil && !id.IsNil(*p.SupplierID) && p.PurchasePrice != nil && *p.PurchasePrice > 0 {
			curID := prep.wo.CurrencyID
			if p.PurchaseCurrency != nil && !id.IsNil(*p.PurchaseCurrency) {
				curID = *p.PurchaseCurrency
			}
			customSources = append(customSources, parts_repo.Bound{
				Line:     newLineProbeID,
				Item:     prep.replacement.itemID,
				Supplier: *p.SupplierID,
				Currency: curID,
				Purchase: *p.PurchasePrice,
				Quantity: prep.plan.ReplaceQty,
			})
		}
		if err := checkMarginWithSources(ctx, prep.wo.Date, prep.wo.CurrencyID, prep.wo.VATMode, []pricing.SaleLine{{
			LineID:   newLineProbeID,
			ItemID:   prep.replacement.itemID,
			Quantity: prep.plan.ReplaceQty,
			Kind:     &goodsKind,
			Price:    &linePrice,
			Amount:   &lineAmount,
		}}, customSources, false); err != nil {
			return processing.Result{}, err
		}
	}

	origRequested := strings.TrimSpace(prep.target.RequestedArticle)
	if origRequested == "" {
		origRequested = strings.TrimSpace(prep.targetArticle)
	}
	origArticle := strings.TrimSpace(prep.targetArticle)
	if origArticle == "" {
		origArticle = origRequested
	}

	newWOLineID := id.New()
	var agreedVATRateID *id.ID
	effectivePrice := prep.resolvedPrice
	var estimateVersion int

	// If linked to a repair_request and replacing a billable goods line with positive price,
	// append an agreed line to the repair_request estimate and link it to newWOLineID so KeepAgreed passes.
	if prep.target.Part == work_substitution.PartGoods && prep.plan.ToReagree.RepairRequestID != nil && effectivePrice > 0 {
		rrID := *prep.plan.ToReagree.RepairRequestID
		newReqLineID := id.New()
		var updatedReq *request.RepairRequest
		if err := s.repairRequests.UpdateForProcessing(ctx, _workSubstitute, rrID, func(r *request.RepairRequest) error {
			reasonCode := 0
			if prep.plan.ToReagree.RepairRequestID != nil {
				if rc, err := work_sub_repo.OriginReasonCode(ctx, rrID, prep.target.LineID); err == nil && rc > 0 {
					reasonCode = rc
				}
			}
			if reasonCode == 0 {
				if len(r.Reasons) > 0 {
					reasonCode = r.Reasons[0].ReasonCode
				} else {
					reasonCode = 1
					r.Reasons = append(r.Reasons, request.Reason{
						LineID:     id.New(),
						LineNo:     1,
						ReasonCode: 1,
						Complaint:  "Согласованная замена запчасти",
						Source:     request.FromClient,
					})
				}
			}
			r.Lines = append(r.Lines, request.Line{
				LineID:     newReqLineID,
				LineNo:     len(r.Lines) + 1,
				ReasonCode: reasonCode,
				ItemID:     prep.replacement.itemID,
				Quantity:   prep.plan.ReplaceQty,
				Price:      effectivePrice,
				Decision:   request.Agreed,
			})
			updatedReq = r
			return nil
		}); err != nil {
			return processing.Result{}, err
		}
		if updatedReq != nil {
			estimateVersion = updatedReq.EstimateVersion
			for _, l := range updatedReq.Lines {
				if l.LineID == newReqLineID {
					effectivePrice = l.Price
					agreedVATRateID = l.VATRateID
					break
				}
			}
			if err := vehicle_repo.RecordOrigins(ctx, updatedReq, []request.Origin{{Source: newReqLineID, Target: newWOLineID}}); err != nil {
				return processing.Result{}, err
			}
		}
	}

	// Persist custom purchase selection floor before saving work_order so TransactionPost checks it too.
	if prep.target.Part == work_substitution.PartGoods && p.SupplierID != nil && !id.IsNil(*p.SupplierID) && p.PurchasePrice != nil && *p.PurchasePrice > 0 && !id.IsNil(prep.replacement.brandID) {
		curID := prep.wo.CurrencyID
		if p.PurchaseCurrency != nil && !id.IsNil(*p.PurchaseCurrency) {
			curID = *p.PurchaseCurrency
		}
		if err := parts_repo.SaveWorkOrderSources(ctx, prep.wo.ID, []parts_repo.Source{{
			Line:        newWOLineID,
			Item:        prep.replacement.itemID,
			OriginBrand: prep.replacement.brandID,
			Article:     origRequested,
			Supplier:    *p.SupplierID,
			Currency:    curID,
			Purchase:    *p.PurchasePrice,
		}}); err != nil {
			return processing.Result{}, err
		}
	}

	var newWOLineCode int
	var woNumber string
	hasSupplyLine := prep.plan.ToReallocate.SupplyOrderLineExists && prep.plan.ToReallocate.SupplyOrderID != nil

	// Helper to append the new line into the work order.
	appendReplacement := func(wo *work_order.WorkOrder) {
		if prep.target.Part == work_substitution.PartGoods {
			wo.Goods = append(wo.Goods, work_order.GoodsLine{
				LineID:    newWOLineID,
				LineNo:    len(wo.Goods) + 1,
				ItemID:    prep.replacement.itemID,
				Quantity:  prep.plan.ReplaceQty,
				Price:     effectivePrice,
				VATRateID: agreedVATRateID,
			})
			ext := WorkOrderGoodsExtension.OfLine(wo, newWOLineID)
			ext.RequestedArticle = origRequested
			ext.FitmentChecked = prep.fitmentConfirmed
			ext.OriginLineCode = prep.target.Code
		} else {
			wo.Materials = append(wo.Materials, work_order.MaterialLine{
				LineID:   newWOLineID,
				LineNo:   len(wo.Materials) + 1,
				WorkCode: prep.target.WorkCode,
				ItemID:   prep.replacement.itemID,
				Quantity: prep.plan.ReplaceQty,
			})
			ext := WorkOrderMaterialsExtension.OfLine(wo, newWOLineID)
			ext.RequestedArticle = origRequested
			ext.FitmentChecked = prep.fitmentConfirmed
			ext.OriginLineCode = prep.target.Code
		}
	}

	// Helper to remove or reduce the old line in the work order.
	finalizeOldLine := func(wo *work_order.WorkOrder) error {
		if prep.target.Part == work_substitution.PartGoods {
			idx := slices.IndexFunc(wo.Goods, func(l work_order.GoodsLine) bool { return l.Code == prep.target.Code })
			if idx < 0 {
				return apperror.NewConflict("Исходная строка заказ-наряда не найдена. Повторите замену")
			}
			if prep.plan.FullReplace {
				wo.Goods = slices.Delete(wo.Goods, idx, idx+1)
			} else {
				wo.Goods[idx].Quantity = prep.plan.KeepQty
				wo.Goods[idx].Amount = 0
			}
			for i := range wo.Goods {
				wo.Goods[i].LineNo = i + 1
			}
			return nil
		}
		idx := slices.IndexFunc(wo.Materials, func(l work_order.MaterialLine) bool { return l.Code == prep.target.Code })
		if idx < 0 {
			return apperror.NewConflict("Исходная строка заказ-наряда не найдена. Повторите замену")
		}
		if prep.plan.FullReplace {
			wo.Materials = slices.Delete(wo.Materials, idx, idx+1)
		} else {
			wo.Materials[idx].Quantity = prep.plan.KeepQty
		}
		for i := range wo.Materials {
			wo.Materials[i].LineNo = i + 1
		}
		return nil
	}

	// Step 1: Add the replacement line to work_order (and finalize immediately if no supplying order line).
	var step1WO *work_order.WorkOrder
	if err := s.workOrders.UpdateForProcessing(ctx, _workSubstitute, prep.wo.ID, func(wo *work_order.WorkOrder) error {
		if p.WorkOrderVersion > 0 && wo.Version != p.WorkOrderVersion {
			return apperror.NewConflict("Заказ-наряд изменился. Перечитайте документ")
		}
		if wo.DeletionMark || !request.OpenForWork(wo.Status) {
			return apperror.NewConflict("Заказ-наряд больше не открыт для изменений")
		}
		appendReplacement(wo)
		if !hasSupplyLine {
			if err := finalizeOldLine(wo); err != nil {
				return err
			}
		}
		step1WO = wo
		return nil
	}); err != nil {
		return processing.Result{}, err
	}
	if step1WO != nil {
		woNumber = step1WO.Number
		for _, g := range step1WO.Goods {
			if g.LineID == newWOLineID {
				newWOLineCode = g.Code
				break
			}
		}
		if newWOLineCode == 0 {
			for _, m := range step1WO.Materials {
				if m.LineID == newWOLineID {
					newWOLineCode = m.Code
					break
				}
			}
		}
	}

	comment := strings.TrimSpace(p.Comment)
	refusedSuppliersCount := 0

	if hasSupplyLine {
		supplyOrderID := *prep.plan.ToReallocate.SupplyOrderID

		// Step 2a: Refuse ONLY the excess quantity on open supplier orders (sorted by ID to prevent deadlocks).
		refusals := slices.Clone(prep.plan.ToReallocate.SupplierRefusals)
		slices.SortFunc(refusals, func(a, b work_substitution.SupplierRefusal) int {
			return cmp.Or(strings.Compare(a.SupplierOrderID.String(), b.SupplierOrderID.String()), cmp.Compare(a.LineCode, b.LineCode))
		})
		// Group refusals by supplier order so each supplier order is updated once.
		bySO := make(map[id.ID][]work_substitution.SupplierRefusal)
		soOrder := make([]id.ID, 0, len(refusals))
		for _, ref := range refusals {
			if _, ok := bySO[ref.SupplierOrderID]; !ok {
				soOrder = append(soOrder, ref.SupplierOrderID)
			}
			bySO[ref.SupplierOrderID] = append(bySO[ref.SupplierOrderID], ref)
		}
		for _, soID := range soOrder {
			soRefs := bySO[soID]
			if err := s.supplierOrders.UpdateForProcessing(ctx, _workSubstitute, soID, func(so *supplier_order.SupplierOrder) error {
				if so.Status.Closed() {
					return apperror.NewConflict("Заказ поставщику закрыт и не может быть изменён")
				}
				for _, ref := range soRefs {
					idx := slices.IndexFunc(so.Goods, func(l supplier_order.GoodsLine) bool { return l.Code == ref.LineCode })
					if idx < 0 {
						return apperror.NewNotFound("Строка заказа поставщику", strconv.Itoa(ref.LineCode))
					}
					so.Goods[idx].Refused += ref.RefuseQty
					ext := SupplierOrderGoodsExtension.OfLine(so, so.Goods[idx].LineID)
					ext.SupplierStatus = soauto.StatusSubstituted
					ext.SubstituteArticle = prep.replacement.article
					if comment != "" {
						ext.RefusalReason = comment
					}
				}
				return nil
			}); err != nil {
				return processing.Result{}, err
			}
			refusedSuppliersCount += len(soRefs)
			for _, ref := range soRefs {
				if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
					CustomerOrderID:   supplyOrderID,
					OrderLine:         order_line_statuses.OrderLineKey(prep.plan.ToReallocate.SupplyOrderLineCode),
					SupplierOrderID:   soID,
					SupplierLine:      strconv.Itoa(ref.LineCode),
					Status:            order_line_statuses.EventSubstituted,
					OriginalArticle:   origArticle,
					SubstituteArticle: prep.replacement.article,
					ItemID:            prep.replacement.itemID,
					RefusalReason:     comment,
					AuthorID:          currentAuthorID(ctx),
				}); err != nil {
					return processing.Result{}, err
				}
			}
		}

		// Step 2b: Update ONLY the target line (and transfer freed reserve to sibling lines) in supplying customer_order.
		var newSupplyLineCode int
		var updatedCO *customer_order.CustomerOrder
		newSupplyLineID := id.New()
		inPlaceSupply := false
		if err := s.customerOrders.UpdateForProcessing(ctx, _workSubstitute, supplyOrderID, func(co *customer_order.CustomerOrder) error {
			// Apply reserve transfers to untouched sibling lines first.
			for _, tr := range prep.plan.ToReallocate.ReserveTransfers {
				idx := slices.IndexFunc(co.Goods, func(l customer_order.GoodsLine) bool { return l.Code == tr.TargetSupplyLineCode })
				if idx >= 0 {
					co.Goods[idx].Reserve += tr.TransferQty
				}
			}

			idx := slices.IndexFunc(co.Goods, func(l customer_order.GoodsLine) bool {
				return l.WorkOrderLine != nil && *l.WorkOrderLine == prep.target.Code && l.ItemID == prep.target.ItemID
			})
			if idx < 0 {
				return apperror.NewConflict("Строка обеспечивающего заказа изменилась. Повторите замену")
			}
			line := &co.Goods[idx]
			reduce := prep.plan.ToReallocate.ReduceOldSupplyQty
			if reduce.IsPositive() {
				if prep.plan.FullReplace && prep.plan.ToReallocate.OldSupplyFulfilled == 0 && reduce == line.Quantity {
					inPlaceSupply = true
					line.ItemID = prep.replacement.itemID
					line.WorkOrderLine = new(newWOLineCode)
					line.Quantity = prep.plan.ToReallocate.NewSupplyQty
					line.Reserve = prep.plan.ToReallocate.NewReserveFromFree
					ext := CustomerOrderGoodsExtension.OfLine(co, line.LineID)
					ext.RequestedArticle = origRequested
					ext.FitmentChecked = prep.fitmentConfirmed
					newSupplyLineID = line.LineID
				} else {
					line.Quantity -= reduce
					maxKeepReserve := max(types.Quantity(0), line.Quantity-prep.plan.ToReallocate.OldSupplyFulfilled)
					if line.Reserve > maxKeepReserve {
						line.Reserve = maxKeepReserve
					}
					co.Goods = append(co.Goods, customer_order.GoodsLine{
						LineID:        newSupplyLineID,
						LineNo:        len(co.Goods) + 1,
						ItemID:        prep.replacement.itemID,
						WorkOrderLine: new(newWOLineCode),
						Quantity:      prep.plan.ToReallocate.NewSupplyQty,
						Reserve:       prep.plan.ToReallocate.NewReserveFromFree,
					})
					ext := CustomerOrderGoodsExtension.OfLine(co, newSupplyLineID)
					ext.RequestedArticle = origRequested
					ext.FitmentChecked = prep.fitmentConfirmed
					ext.OriginLineCode = line.Code
				}
			}
			for i := range co.Goods {
				co.Goods[i].LineNo = i + 1
			}
			updatedCO = co
			return nil
		}); err != nil {
			return processing.Result{}, err
		}
		if updatedCO != nil {
			for _, l := range updatedCO.Goods {
				if l.LineID == newSupplyLineID {
					newSupplyLineCode = l.Code
					break
				}
			}
		}
		if newSupplyLineCode > 0 && refusedSuppliersCount == 0 {
			note := comment
			if !inPlaceSupply && newSupplyLineCode != prep.plan.ToReallocate.SupplyOrderLineCode {
				note = strings.TrimSpace(fmt.Sprintf("Замена в наряде № %s (строка %d -> %d). %s", woNumber, prep.target.Code, newWOLineCode, comment))
			}
			if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
				CustomerOrderID:   supplyOrderID,
				OrderLine:         order_line_statuses.OrderLineKey(newSupplyLineCode),
				Status:            order_line_statuses.EventSubstituted,
				OriginalArticle:   origArticle,
				SubstituteArticle: prep.replacement.article,
				ItemID:            prep.replacement.itemID,
				RefusalReason:     note,
				AuthorID:          currentAuthorID(ctx),
			}); err != nil {
				return processing.Result{}, err
			}
		}

		// Step 3: Remove or reduce the old line in work_order now that supplying customer_order points to newWOLineCode.
		if err := s.workOrders.UpdateForProcessing(ctx, _workSubstitute, prep.wo.ID, func(wo *work_order.WorkOrder) error {
			return finalizeOldLine(wo)
		}); err != nil {
			return processing.Result{}, err
		}
	}

	return processing.Output("Согласованная замена в заказ-наряде выполнена", workSubAppliedView{
		WorkOrderID:         prep.wo.ID,
		WorkOrderNumber:     woNumber,
		OldLineCode:         prep.target.Code,
		NewLineCode:         newWOLineCode,
		NewItemID:           prep.replacement.itemID,
		RequestedArticle:    origRequested,
		SupplyOrderID:       prep.plan.ToReallocate.SupplyOrderID,
		RepairRequestID:     prep.plan.ToReagree.RepairRequestID,
		EstimateVersion:     estimateVersion,
		RefusedSuppliersCnt: refusedSuppliersCount,
	})
}

func locateWorkOrderLine(wo *work_order.WorkOrder, lineCode int) (target work_substitution.WorkOrderLine, others []work_substitution.WorkOrderLine, found bool) {
	all := make([]work_substitution.WorkOrderLine, 0, len(wo.Goods)+len(wo.Materials))
	for _, g := range wo.Goods {
		ext := WorkOrderGoodsExtension.ReadLine(wo, g.LineID)
		all = append(all, work_substitution.WorkOrderLine{
			LineID:           g.LineID,
			LineNo:           g.LineNo,
			Code:             g.Code,
			Part:             work_substitution.PartGoods,
			ItemID:           g.ItemID,
			Quantity:         g.Quantity,
			Price:            g.Price,
			Amount:           g.Amount,
			Total:            g.Total,
			RequestedArticle: ext.RequestedArticle,
			FitmentChecked:   ext.FitmentChecked,
			OriginLineCode:   ext.OriginLineCode,
		})
	}
	for _, m := range wo.Materials {
		ext := WorkOrderMaterialsExtension.ReadLine(wo, m.LineID)
		all = append(all, work_substitution.WorkOrderLine{
			LineID:           m.LineID,
			LineNo:           m.LineNo,
			Code:             m.Code,
			Part:             work_substitution.PartMaterials,
			WorkCode:         m.WorkCode,
			ItemID:           m.ItemID,
			Quantity:         m.Quantity,
			RequestedArticle: ext.RequestedArticle,
			FitmentChecked:   ext.FitmentChecked,
			OriginLineCode:   ext.OriginLineCode,
		})
	}
	for _, l := range all {
		if l.Code == lineCode {
			target = l
			found = true
			break
		}
	}
	if !found {
		return target, nil, false
	}
	for _, l := range all {
		if l.Code != target.Code && l.ItemID == target.ItemID {
			others = append(others, l)
		}
	}
	return target, others, true
}

func (s *workSubstituteService) resolveItem(ctx context.Context, reads *readaccess.Service, p workSubstituteParams, createMissing bool) (resolvedSubstitute, error) {
	if p.NewItemID != nil && !id.IsNil(*p.NewItemID) {
		if _, err := reads.ReadOne(ctx, "item", *p.NewItemID); err != nil {
			return resolvedSubstitute{}, err
		}
		cards, err := parts_repo.Cards(ctx, []id.ID{*p.NewItemID}, nil)
		if err != nil {
			return resolvedSubstitute{}, err
		}
		if len(cards) == 0 || !cards[0].Active {
			return resolvedSubstitute{}, apperror.NewValidation("Выберите активный товар для замены").WithDetail("field", "newItemId")
		}
		brandName := ""
		if !id.IsNil(cards[0].BrandID) {
			brandName = safeReadableNames(ctx, reads, "part_brand", []id.ID{cards[0].BrandID})[cards[0].BrandID]
		}
		return resolvedSubstitute{
			itemID:    cards[0].ID,
			brandID:   cards[0].BrandID,
			brandName: brandName,
			article:   cards[0].Article,
			name:      cards[0].Name,
			exists:    true,
		}, nil
	}
	if p.NewBrandID == nil || id.IsNil(*p.NewBrandID) || strings.TrimSpace(p.NewArticle) == "" {
		return resolvedSubstitute{}, apperror.NewValidation("Выберите товар замены либо укажите бренд и артикул замены").WithDetail("field", "newItemId")
	}
	if _, err := reads.ReadOne(ctx, "part_brand", *p.NewBrandID); err != nil {
		return resolvedSubstitute{}, err
	}
	norm, err := parts.Article(p.NewArticle)
	if err != nil {
		return resolvedSubstitute{}, err
	}
	brandName := safeReadableNames(ctx, reads, "part_brand", []id.ID{*p.NewBrandID})[*p.NewBrandID]
	if createMissing {
		if err := parts_repo.Lock(ctx, p.NewBrandID.String()+":"+norm); err != nil {
			return resolvedSubstitute{}, err
		}
	}
	existing, err := parts_repo.Cards(ctx, nil, []parts.Part{{BrandID: *p.NewBrandID, Article: norm}})
	if err != nil {
		return resolvedSubstitute{}, err
	}
	if len(existing) > 0 {
		if _, err := reads.ReadOne(ctx, "item", existing[0].ID); err != nil {
			return resolvedSubstitute{}, err
		}
		return resolvedSubstitute{
			itemID:    existing[0].ID,
			brandID:   existing[0].BrandID,
			brandName: brandName,
			article:   existing[0].Article,
			name:      existing[0].Name,
			exists:    true,
		}, nil
	}
	name := strings.TrimSpace(p.NewName)
	if name == "" {
		name = strings.TrimSpace(brandName + " " + strings.TrimSpace(p.NewArticle))
	}
	if !createMissing {
		return resolvedSubstitute{
			brandID:   *p.NewBrandID,
			brandName: brandName,
			article:   strings.TrimSpace(p.NewArticle),
			name:      name,
			exists:    false,
		}, nil
	}
	it := &item.Item{Catalog: entity.NewCatalog("", name), Kind: item.Goods, Unit: "шт.", Article: strings.TrimSpace(p.NewArticle)}
	ItemExtension.Of(it).BrandID = new(*p.NewBrandID)
	if err := s.createItem(ctx, it); err != nil {
		return resolvedSubstitute{}, err
	}
	if _, err := reads.ReadOne(ctx, "item", it.ID); err != nil {
		return resolvedSubstitute{}, err
	}
	return resolvedSubstitute{
		itemID:    it.ID,
		brandID:   *p.NewBrandID,
		brandName: brandName,
		article:   it.Article,
		name:      it.Name,
		exists:    true,
	}, nil
}

func (s *workSubstituteService) quoteGoodsPrice(ctx context.Context, wo *work_order.WorkOrder, itemID id.ID) (types.MinorUnits, error) {
	if wo.PriceTypeID == nil || wo.OrganizationID == nil || id.IsNil(wo.CurrencyID) {
		return 0, nil
	}
	copyOrder := wo.SaleHeader()
	copyOrder.Goods = []customer_order.GoodsLine{{LineID: id.New(), ItemID: itemID, Quantity: types.Quantity(types.QuantityScale)}}
	info, err := customer_order.ApplyPriceType(ctx, price_type_repo.Reader{ReadOnly: true}, copyOrder, false, copyOrder.PriceTypeID)
	if err != nil {
		return 0, err
	}
	pricer := partPrices{pricing.RegisterPrices{Types: price_type_repo.Reader{ReadOnly: true}}}
	if err := customer_order.CalculateSale(ctx, copyOrder, info, vat_repo.Reader{ReadOnly: true}, pricer); err != nil {
		return 0, err
	}
	return copyOrder.Goods[0].Price, nil
}

func (s *workSubstituteService) quoteGoodsTotal(ctx context.Context, wo *work_order.WorkOrder, itemID id.ID, qty types.Quantity, price types.MinorUnits) (types.MinorUnits, error) {
	if wo.OrganizationID == nil || id.IsNil(wo.CurrencyID) || id.IsNil(itemID) {
		return pricing.LineAmount(price, qty)
	}
	copyOrder := wo.SaleHeader()
	copyOrder.Goods = []customer_order.GoodsLine{{LineID: id.New(), ItemID: itemID, Quantity: qty, Price: price}}
	info, err := customer_order.ApplyPriceType(ctx, price_type_repo.Reader{ReadOnly: true}, copyOrder, false, copyOrder.PriceTypeID)
	if err != nil {
		return pricing.LineAmount(price, qty)
	}
	pricer := partPrices{pricing.RegisterPrices{Types: price_type_repo.Reader{ReadOnly: true}}}
	if err := customer_order.CalculateSale(ctx, copyOrder, info, vat_repo.Reader{ReadOnly: true}, pricer); err != nil {
		return pricing.LineAmount(price, qty)
	}
	return copyOrder.Goods[0].Total, nil
}

func (s *workSubstituteService) buildPlanView(ctx context.Context, reads *readaccess.Service, prep *preparedWorkSub) workSubPlanView {
	money := func(v types.MinorUnits) string { return strconv.FormatInt(int64(v), 10) }

	whIDs := make([]id.ID, 0, len(prep.issues))
	issueIDs := make([]id.ID, 0, len(prep.issues))
	for _, is := range prep.issues {
		issueIDs = append(issueIDs, is.DocumentID)
		if !id.IsNil(is.WarehouseID) {
			whIDs = append(whIDs, is.WarehouseID)
		}
	}
	whNames := safeReadableNames(ctx, reads, "warehouse", uniqueIDs(whIDs))
	visibleIssues := map[id.ID]bool{}
	if allowed, err := readableIDs(ctx, reads, "workshop_issue", uniqueIDs(issueIDs)); err == nil {
		for _, oid := range allowed {
			visibleIssues[oid] = true
		}
	}
	issues := make([]workSubIssueRefView, 0, len(prep.issues))
	for _, is := range prep.issues {
		num := ""
		if visibleIssues[is.DocumentID] {
			num = is.Number
		}
		issues = append(issues, workSubIssueRefView{
			ID:            is.DocumentID,
			Number:        num,
			WarehouseID:   is.WarehouseID,
			WarehouseName: whNames[is.WarehouseID],
			Quantity:      is.Quantity,
		})
	}

	supIDs := make([]id.ID, 0, len(prep.plan.ToReallocate.SupplierRefusals))
	soIDs := make([]id.ID, 0, len(prep.plan.ToReallocate.SupplierRefusals))
	for _, r := range prep.plan.ToReallocate.SupplierRefusals {
		supIDs = append(supIDs, r.SupplierID)
		soIDs = append(soIDs, r.SupplierOrderID)
	}
	supNames := safeReadableNames(ctx, reads, "counterparty", uniqueIDs(supIDs))
	visibleSO := map[id.ID]bool{}
	if allowed, err := readableIDs(ctx, reads, "supplier_order", uniqueIDs(soIDs)); err == nil {
		for _, oid := range allowed {
			visibleSO[oid] = true
		}
	}

	refusals := make([]workSubSupplierRefusalView, 0, len(prep.plan.ToReallocate.SupplierRefusals))
	for _, r := range prep.plan.ToReallocate.SupplierRefusals {
		soNum, extNum := "", ""
		if visibleSO[r.SupplierOrderID] {
			soNum = r.Number
			extNum = r.ExternalNumber
		}
		refusals = append(refusals, workSubSupplierRefusalView{
			SupplierOrderID:     r.SupplierOrderID,
			SupplierOrderNumber: soNum,
			LineCode:            r.LineCode,
			SupplierID:          r.SupplierID,
			SupplierName:        supNames[r.SupplierID],
			Available:           r.Available,
			RefuseQty:           r.RefuseQty,
			KeepQty:             r.KeepQty,
			ExternalNumber:      extNum,
			ExpectedDate:        r.ExpectedDate,
		})
	}

	transfers := make([]workSubReserveTransferView, 0, len(prep.plan.ToReallocate.ReserveTransfers))
	for _, tr := range prep.plan.ToReallocate.ReserveTransfers {
		transfers = append(transfers, workSubReserveTransferView{
			TargetSupplyLineCode: tr.TargetSupplyLineCode,
			WorkOrderLine:        tr.WorkOrderLine,
			TransferQty:          tr.TransferQty,
		})
	}

	siblings := make([]workSubSiblingLineView, 0, len(prep.otherLines))
	for _, ol := range prep.otherLines {
		siblings = append(siblings, workSubSiblingLineView{
			Code:     ol.Code,
			Part:     ol.Part,
			WorkCode: ol.WorkCode,
			Quantity: ol.Quantity,
		})
	}

	targetView := workSubTargetView{
		LineID:   prep.target.LineID,
		LineNo:   prep.target.LineNo,
		Code:     prep.target.Code,
		Part:     prep.target.Part,
		WorkCode: prep.target.WorkCode,
		ItemID:   prep.target.ItemID,
		ItemName: prep.targetItemName,
		Article:  prep.targetArticle,
		Quantity: prep.target.Quantity,
	}
	if prep.showRequested {
		targetView.RequestedArticle = prep.target.RequestedArticle
	}
	repView := workSubReplacementView{
		ItemName:  prep.replacement.name,
		BrandName: prep.replacement.brandName,
		Article:   prep.replacement.article,
		FreeStock: prep.newFreeStock,
		Fitment:   prep.fitment,
	}
	if prep.replacement.exists {
		itID := prep.replacement.itemID
		repView.ItemID = &itID
	}
	if !id.IsNil(prep.replacement.brandID) {
		bID := prep.replacement.brandID
		repView.BrandID = &bID
	}
	supplyOrderNum := ""
	if prep.plan.ToReallocate.SupplyOrderID != nil {
		if _, err := reads.ReadOne(ctx, "customer_order", *prep.plan.ToReallocate.SupplyOrderID); err == nil {
			supplyOrderNum = prep.plan.ToReallocate.SupplyOrderNumber
		}
	}
	rrNum := ""
	if prep.plan.ToReagree.RepairRequestID != nil {
		if _, err := reads.ReadOne(ctx, "repair_request", *prep.plan.ToReagree.RepairRequestID); err == nil {
			rrNum = prep.plan.ToReagree.RepairRequestNumber
		}
	}
	reagreeView := workSubReagreeView{
		Required:            prep.plan.ToReagree.Required,
		RepairRequestID:     prep.plan.ToReagree.RepairRequestID,
		RepairRequestNumber: rrNum,
		Reason:              prep.plan.ToReagree.Reason,
	}
	if prep.showPrices && prep.target.Part == work_substitution.PartGoods {
		targetView.Price = money(prep.target.Price)
		targetView.Total = money(prep.target.Total)
		repView.Price = money(prep.resolvedPrice)
		repView.Total = money(prep.resolvedTotal)
		reagreeView.OldPrice = money(prep.plan.ToReagree.OldPrice)
		reagreeView.NewPrice = money(prep.plan.ToReagree.NewPrice)
		reagreeView.OldTotal = money(prep.plan.ToReagree.OldTotal)
		reagreeView.NewTotal = money(prep.plan.ToReagree.NewTotal)
		reagreeView.PriceDelta = money(prep.plan.ToReagree.PriceDelta)
	}

	return workSubPlanView{
		WorkOrder: workSubOrderRefView{
			ID:            prep.wo.ID,
			Number:        prep.wo.Number,
			Version:       prep.wo.Version,
			Status:        string(prep.wo.Status),
			WorkshopStock: prep.wo.WorkshopStock,
		},
		Target:      targetView,
		Replacement: repView,
		ReplaceQty:  prep.plan.ReplaceQty,
		KeepQty:     prep.plan.KeepQty,
		FullReplace: prep.plan.FullReplace,
		Blocked:     prep.plan.Blocked,
		ToReturn: workSubReturnView{
			Required:       prep.plan.ToReturn.Required,
			IssuedQuantity: prep.plan.ToReturn.IssuedQuantity,
			ReturnQuantity: prep.plan.ToReturn.ReturnQuantity,
			Issues:         issues,
		},
		ToReallocate: workSubReallocateView{
			HasSupplyOrder:         prep.plan.ToReallocate.HasSupplyOrder,
			SupplyOrderID:          prep.plan.ToReallocate.SupplyOrderID,
			SupplyOrderNumber:      supplyOrderNum,
			SupplyOrderLineCode:    prep.plan.ToReallocate.SupplyOrderLineCode,
			ReduceOldSupplyQty:     prep.plan.ToReallocate.ReduceOldSupplyQty,
			NewSupplyQty:           prep.plan.ToReallocate.NewSupplyQty,
			OtherLinesNeed:         prep.plan.ToReallocate.OtherLinesNeed,
			OrderReserveTotal:      prep.plan.ToReallocate.OrderReserveTotal,
			ReassignedReserve:      prep.plan.ToReallocate.ReassignedReserve,
			AutoReleasedReserve:    prep.plan.ToReallocate.AutoReleasedReserve,
			ReceiptReserveExcess:   prep.plan.ToReallocate.ReceiptReserveExcess,
			NewReserveFromFree:     prep.plan.ToReallocate.NewReserveFromFree,
			NewToOrder:             prep.plan.ToReallocate.NewToOrder,
			ReserveTransfers:       transfers,
			SupplierRefusals:       refusals,
			UntouchedSameItemLines: siblings,
		},
		ToReagree: reagreeView,
	}
}

func trimQty(q types.Quantity) string {
	return strings.TrimSuffix(strings.TrimRight(q.String(), "0"), ".")
}
