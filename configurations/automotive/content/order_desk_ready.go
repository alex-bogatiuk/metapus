package content

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/order_desk"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/order_line_statuses"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/order_desk_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/notifications"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// receiptReadyObserver observes posted goods receipts and automatically records
// readiness events and triggers readiness notifications without manual flags.
type receiptReadyObserver struct {
	next        trade.ReceiptObserver
	binsEnabled func(context.Context) (bool, error)
}

func (o receiptReadyObserver) OnReceiptPosted(ctx context.Context, receipt *goods_receipt.GoodsReceipt) error {
	if err := o.next.OnReceiptPosted(ctx, receipt); err != nil {
		return err
	}
	var orderIDs []id.ID
	for _, line := range receipt.Goods {
		if line.CustomerOrderID != nil && !id.IsNil(*line.CustomerOrderID) {
			orderIDs = append(orderIDs, *line.CustomerOrderID)
		}
	}
	orderIDs = uniqueIDs(orderIDs)
	if len(orderIDs) == 0 {
		return nil
	}
	for _, orderID := range orderIDs {
		dedupKey := orderID.String() + ":" + receipt.ID.String()
		if _, _, _, _, err := notifyOrderReady(ctx, orderID, dedupKey, false); err != nil {
			return err
		}
	}
	return nil
}

// notifyOrderReady recalculates the order's actual readiness from base
// registers, appends ready events for newly ready lines, sends in-app
// notifications to the order's responsible users and enqueues an outbox event.
// When manual is false (automatic trigger from goods_receipt posting), orders
// with no ready lines are skipped silently; when manual is true, an error is returned.
func notifyOrderReady(ctx context.Context, orderID id.ID, dedupKey string, manual bool) (notifiedUsers int, orderNumber string, readyLines, totalLines int, err error) {
	headers, linesByOrder, err := order_desk_repo.OrdersData(ctx, []id.ID{orderID})
	if err != nil {
		return 0, "", 0, 0, err
	}
	if len(headers) == 0 {
		if manual {
			return 0, "", 0, 0, apperror.NewNotFound("Заказ покупателя", orderID.String())
		}
		return 0, "", 0, 0, nil
	}
	h := headers[0]
	orderNumber = h.Number
	orderLines := linesByOrder[h.ID]
	if len(orderLines) == 0 || !h.Posted || h.Status != "in_progress" {
		if manual {
			return 0, orderNumber, 0, 0, apperror.NewValidation("Заказ покупателя не находится в работе")
		}
		return 0, orderNumber, 0, 0, nil
	}

	snap, err := order_desk_repo.SupplyBalances(ctx, []id.ID{h.ID})
	if err != nil {
		return 0, orderNumber, 0, 0, err
	}
	inputs := make([]order_desk.LineInput, len(orderLines))
	reservedByItem := make(map[id.ID]types.Quantity)
	placedByItem := make(map[id.ID]types.Quantity)
	for i, l := range orderLines {
		bk := order_desk_repo.BalanceKey{OrderID: h.ID, Code: l.Code, ItemID: l.ItemID}
		ik := order_desk_repo.ItemKey{OrderID: h.ID, ItemID: l.ItemID}
		inputs[i] = order_desk.LineInput{
			Code:      l.Code,
			ItemID:    l.ItemID,
			Ordered:   l.Quantity,
			Cancelled: l.Cancelled,
			Awaited:   snap.Awaited[bk],
		}
		reservedByItem[l.ItemID] = snap.Reserved[ik]
		placedByItem[l.ItemID] = snap.Placed[ik]
	}
	distributed := order_desk.DistributeSupply(inputs, reservedByItem, placedByItem)
	orderReadiness := order_desk.EvaluateOrder(distributed)

	var readyLineSupplies []order_desk.LineSupply
	for _, d := range distributed {
		if !d.Awaited.IsPositive() {
			continue
		}
		totalLines++
		if d.Readiness == order_desk.ReadinessReady || d.Readiness == order_desk.ReadinessPartialReady {
			readyLines++
			readyLineSupplies = append(readyLineSupplies, d)
		}
	}
	if readyLines == 0 {
		if manual {
			return 0, orderNumber, 0, totalLines, apperror.NewValidation("По заказу покупателя пока нет готовых к выдаче позиций")
		}
		return 0, orderNumber, 0, totalLines, nil
	}

	// Record ready events in reg_order_line_statuses when the line's latest status is not already ready (or manual resend).
	latest, err := order_desk_repo.LatestEvents(ctx, []id.ID{h.ID})
	if err != nil {
		return 0, orderNumber, readyLines, totalLines, err
	}
	author := currentAuthorID(ctx)
	for _, d := range readyLineSupplies {
		lk := order_line_statuses.OrderLineKey(d.Code)
		prev, hasPrev := latest[order_desk_repo.HistoryKey{OrderID: h.ID, OrderLine: lk}]
		if !manual && hasPrev && prev.Status == order_line_statuses.EventReady {
			continue
		}
		note := "Готово к выдаче"
		if d.Readiness == order_desk.ReadinessPartialReady {
			note = "Частично готово к выдаче"
		}
		if err := order_desk_repo.AppendEvent(ctx, order_line_statuses.Record{
			CustomerOrderID: h.ID,
			OrderLine:       lk,
			Status:          order_line_statuses.EventReady,
			ItemID:          d.ItemID,
			RefusalReason:   note,
			AuthorID:        author,
		}); err != nil {
			return 0, orderNumber, readyLines, totalLines, err
		}
	}

	// Resolve notification recipients (order creator/updater, fallback to active admins).
	recipients := collectOrderRecipients(ctx, h.CreatedBy, h.UpdatedBy)
	if len(recipients) == 0 {
		if admins, err := postgres.ActiveAdminIDs(ctx); err == nil {
			recipients = admins
		}
	}

	notifRepo := postgres.NewNotificationRepo()
	alreadyNotified := map[id.ID]bool{}
	if !manual && dedupKey != "" {
		existing, err := notifRepo.UsersNotifiedWith(ctx, "order_ready_key", dedupKey)
		if err != nil {
			return 0, orderNumber, readyLines, totalLines, err
		}
		for _, uid := range existing {
			alreadyNotified[uid] = true
		}
	}

	title := fmt.Sprintf("Заказ № %s готов к выдаче", orderNumber)
	msg := fmt.Sprintf("По заказу покупателя № %s готовы к выдаче все позиции (%d из %d).", orderNumber, readyLines, totalLines)
	severity := notifications.SeveritySuccess
	if orderReadiness != order_desk.OrderReady {
		title = fmt.Sprintf("Поступление по заказу № %s", orderNumber)
		msg = fmt.Sprintf("По заказу покупателя № %s готовы к выдаче %d из %d позиций.", orderNumber, readyLines, totalLines)
		severity = notifications.SeverityInfo
	}

	var batch []*notifications.Notification
	for _, userID := range recipients {
		if alreadyNotified[userID] {
			continue
		}
		link := "/documents/customer-order/" + h.ID.String()
		batch = append(batch, &notifications.Notification{
			UserID:   userID,
			Title:    title,
			Message:  msg,
			Severity: severity,
			Link:     &link,
			Attributes: map[string]any{
				"order_ready_key": dedupKey,
				"customerOrderId": h.ID.String(),
				"orderReadiness":  string(orderReadiness),
			},
		})
	}
	if len(batch) > 0 {
		if err := notifRepo.CreateBatch(ctx, batch); err != nil {
			return 0, orderNumber, readyLines, totalLines, err
		}
		notifiedUsers = len(batch)
	}

	// Enqueue transactional outbox event for external channels (Telegram / Email / Webhook via Automation Engine).
	if manual || len(alreadyNotified) == 0 {
		payload, err := json.Marshal(struct {
			CustomerOrderID id.ID                     `json:"customerOrderId"`
			Number          string                    `json:"number"`
			CustomerID      id.ID                     `json:"customerId"`
			WarehouseID     id.ID                     `json:"warehouseId"`
			Readiness       order_desk.OrderReadiness `json:"readiness"`
			ReadyLines      int                       `json:"readyLines"`
			TotalLines      int                       `json:"totalLines"`
			DedupKey        string                    `json:"dedupKey"`
		}{h.ID, orderNumber, h.CustomerID, h.WarehouseID, orderReadiness, readyLines, totalLines, dedupKey})
		if err != nil {
			return notifiedUsers, orderNumber, readyLines, totalLines, err
		}
		if err := postgres.EnqueueOutbox(ctx, postgres.OutboxRecord{
			AggregateType: customer_order.Definition.Key,
			AggregateID:   h.ID,
			EventType:     "automotive.customer_order.ready",
			Payload:       payload,
			CreatedAt:     time.Now().UTC(),
		}); err != nil {
			return notifiedUsers, orderNumber, readyLines, totalLines, err
		}
	}
	return notifiedUsers, orderNumber, readyLines, totalLines, nil
}

func collectOrderRecipients(ctx context.Context, rawIDs ...string) []id.ID {
	var parsed []id.ID
	for _, raw := range rawIDs {
		if u, err := id.Parse(raw); err == nil && !id.IsNil(u) && !slices.Contains(parsed, u) {
			parsed = append(parsed, u)
		}
	}
	if len(parsed) == 0 {
		return nil
	}
	cards, err := postgres.UserCards(ctx, parsed)
	if err != nil {
		return nil
	}
	active := make([]id.ID, 0, len(cards))
	for _, u := range parsed {
		if _, ok := cards[u]; ok {
			active = append(active, u)
		}
	}
	return active
}

// issueBinPicker fills storage bins on a goods issue draft created on the basis
// of a customer order, prioritizing storage zones: pickup -> storage -> receiving -> other.
type issueBinPicker struct {
	next        trade.IssueDraftCompleter
	binsEnabled func(context.Context) (bool, error)
}

func (p issueBinPicker) CompleteIssueDraft(ctx context.Context, order *customer_order.CustomerOrder, issue *goods_issue.GoodsIssue) error {
	if err := p.next.CompleteIssueDraft(ctx, order, issue); err != nil {
		return err
	}
	return postgres.ReadSnapshot(ctx, func(ctx context.Context) error {
		_, err := applyBinsToIssue(ctx, issue, p.binsEnabled)
		return err
	})
}

func applyBinsToIssue(ctx context.Context, issue *goods_issue.GoodsIssue, binsEnabled func(context.Context) (bool, error)) (map[id.ID]order_desk.BinStock, error) {
	info := map[id.ID]order_desk.BinStock{}
	if issue == nil || issue.OrganizationID == nil || issue.WarehouseID == nil || len(issue.Goods) == 0 {
		return info, nil
	}
	on, err := binsEnabled(ctx)
	if err != nil || !on {
		return info, err
	}
	if reads, ok := readaccess.FromContext(ctx); ok && !canReadBinRegisters(ctx, reads) {
		return info, nil
	}

	itemIDs := make([]id.ID, 0, len(issue.Goods))
	for _, l := range issue.Goods {
		if pricing.Stocked(l.ItemKind) {
			itemIDs = append(itemIDs, l.ItemID)
		}
	}
	if len(itemIDs) == 0 {
		return info, nil
	}
	stocks, err := order_desk_repo.BinStocks(ctx, *issue.OrganizationID, *issue.WarehouseID, uniqueIDs(itemIDs))
	if err != nil {
		return nil, err
	}
	for _, list := range stocks {
		for _, b := range list {
			if b.BinID != nil {
				info[*b.BinID] = b
			}
		}
	}
	picker := order_desk.NewBinPicker(stocks)

	expanded := make([]goods_issue.GoodsLine, 0, len(issue.Goods))
	for _, line := range issue.Goods {
		if !pricing.Stocked(line.ItemKind) || line.BinID != nil {
			line.LineNo = len(expanded) + 1
			expanded = append(expanded, line)
			continue
		}
		allocs, rem := picker.Pick(line.ItemID, line.Quantity)
		if len(allocs) == 0 {
			line.LineNo = len(expanded) + 1
			expanded = append(expanded, line)
			continue
		}
		if len(allocs) == 1 && !rem.IsPositive() {
			line.BinID = copyIDPtr(allocs[0].Bin.BinID)
			line.LineNo = len(expanded) + 1
			expanded = append(expanded, line)
			continue
		}

		// Split the line across picked bins (plus any unallocated remainder outside bins),
		// preserving exact total Reserve, Amount, VATAmount and Total.
		type slicePart struct {
			binID *id.ID
			qty   types.Quantity
		}
		partsList := make([]slicePart, 0, len(allocs)+1)
		for _, a := range allocs {
			partsList = append(partsList, slicePart{binID: copyIDPtr(a.Bin.BinID), qty: a.Quantity})
		}
		if rem.IsPositive() {
			partsList = append(partsList, slicePart{binID: nil, qty: rem})
		}

		remReserve := line.Reserve
		remAmount := line.Amount
		remVAT := line.VATAmount
		remTotal := line.Total

		for i, part := range partsList {
			sub := line
			sub.LineID = id.New()
			sub.LineNo = len(expanded) + 1
			sub.Quantity = part.qty
			sub.BinID = part.binID
			if i == len(partsList)-1 {
				sub.Reserve = remReserve
				sub.Amount = remAmount
				sub.VATAmount = remVAT
				sub.Total = remTotal
			} else {
				sub.Reserve = min(part.qty, remReserve)
				remReserve -= sub.Reserve
				amt, err := proportion.Of(line.Amount, part.qty, line.Quantity)
				if err != nil {
					return nil, apperror.NewInternal(fmt.Errorf("split issue amount: %w", err))
				}
				tax, err := proportion.Of(line.VATAmount, part.qty, line.Quantity)
				if err != nil {
					return nil, apperror.NewInternal(fmt.Errorf("split issue tax: %w", err))
				}
				tot := amt
				if issue.VATMode == vat.OnTop {
					tot += tax
				}
				sub.Amount = amt
				sub.VATAmount = tax
				sub.Total = tot
				remAmount -= amt
				remVAT -= tax
				remTotal -= tot
			}
			expanded = append(expanded, sub)
		}
	}
	issue.Goods = expanded
	return info, nil
}
