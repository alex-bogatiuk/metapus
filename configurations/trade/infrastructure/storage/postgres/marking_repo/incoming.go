package marking_repo

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

type Delivery struct {
	Organization, Supplier, Warehouse id.ID
	Lines                             []closing.DeliveryLine
}

func Receipt(ctx context.Context, doc id.ID) (Delivery, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var d Delivery
	if err := q.QueryRow(ctx, `SELECT organization_id,supplier_id,warehouse_id FROM doc_goods_receipts WHERE id=$1 AND posted AND NOT deletion_mark FOR UPDATE`, doc).Scan(&d.Organization, &d.Supplier, &d.Warehouse); err != nil {
		return Delivery{}, marking.Invalid("Выберите проведённую приходную накладную")
	}
	marks, err := Invoice(ctx, "GoodsReceipt", doc)
	if err != nil {
		return Delivery{}, err
	}
	rows, err := q.Query(ctx, `SELECT line_no,okei_code,quantity FROM doc_goods_receipts__goods l JOIN cat_items i ON i.id=l.item_id WHERE document_id=$1 ORDER BY line_no`, doc)
	if err != nil {
		return Delivery{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var l closing.DeliveryLine
		if err := rows.Scan(&l.Number, &l.OKEI, &l.Quantity); err != nil {
			return Delivery{}, err
		}
		l.Codes = marks[l.Number].Codes
		d.Lines = append(d.Lines, l)
	}
	return d, rows.Err()
}

func Attach(ctx context.Context, doc, actor id.ID, match closing.MatchedDelivery, raw []byte) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	tag, err := q.Exec(ctx, `INSERT INTO sys_marking_deliveries(receipt_id,actor_id,file_id,digest,source_xml) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, doc, actor, match.FileID, match.Digest, raw)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 0 {
		return nil
	}
	var replay bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sys_marking_deliveries WHERE receipt_id=$1 AND digest=$2)`, doc, match.Digest).Scan(&replay); err != nil {
		return err
	}
	if !replay {
		return marking.Invalid("УПД уже связан с другим поступлением или изменился. Нужна сверка")
	}
	return nil
}

// CheckReceiptUpdate serializes edits with the inbound file comparison,
// including changes which preserve the same set of package identities.
func CheckReceiptUpdate(ctx context.Context, doc id.ID) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, `SELECT id FROM doc_goods_receipts WHERE id=$1 FOR UPDATE`, doc); err != nil {
		return err
	}
	var matched bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sys_marking_deliveries WHERE receipt_id=$1)`, doc).Scan(&matched); err != nil {
		return err
	}
	if matched {
		return marking.Invalid("Поступление уже сверено с УПД. Оформите отдельную корректировку")
	}
	return nil
}
