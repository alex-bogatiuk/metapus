// Package closing_repo persists trade closing documents' extensions, immutable
// revisions and EDO transmission/event state in PostgreSQL.
package closing_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// OrgClosingSettings mirrors cat_organizations__trade.
type OrgClosingSettings struct {
	EDOAccountID              *id.ID
	EDOParticipantID          string
	OGRNIPDate                *types.Date
	DefaultClosingFunction    string
	AutoIssueOnWorkOrderClose bool
}

// CounterpartyClosingSettings mirrors cat_counterparties__trade.
type CounterpartyClosingSettings struct {
	EDOParticipantID string
	OGRNIPDate       *types.Date
}

// RevisionRecord is one immutable row from sys_trade_tax_revisions.
type RevisionRecord struct {
	ID             id.ID
	DocKind        closing.DocKind
	DocumentID     id.ID
	RevisionNo     int
	RevisionDate   time.Time
	DocFunction    closing.DocFunction
	Reason         string
	SnapshotJSON   []byte
	SnapshotSHA256 string
	XMLFormat      string
	XMLFileID      string
	XMLBytes       []byte
	XMLSHA256      string
	IssuedBy       id.ID
	IssuedAt       time.Time
}

// ExistingDoc summarizes an already created TaxInvoice or TaxCorrection for a basis.
type ExistingDoc struct {
	ID             id.ID
	Number         string
	Date           time.Time
	Posted         bool
	DocFunction    closing.DocFunction
	RevisionNo     int
	CorrectionDate *time.Time
	SourceHash     string
	EDOStatus      closing.EDOState
	Version        int
}

// LockSource locks the source document row FOR UPDATE inside the active
// transaction to serialize concurrent closing-document creation and re-closing.
func LockSource(ctx context.Context, basis entity.TypedRef) error {
	var table string
	switch basis.Type {
	case "GoodsIssue":
		table = "doc_goods_issues"
	case "WorkOrder":
		table = "doc_work_orders"
	case "SalesCorrection":
		table = "doc_sales_corrections"
	case "SalesReturn":
		table = "doc_sales_returns"
	default:
		return apperror.NewBusinessRule(closing.CodeSourceUnfit, "Неподдерживаемый документ-основание").WithDetail("basisType", basis.Type)
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var found id.ID
	err := q.QueryRow(ctx, "SELECT id FROM "+table+" WHERE id = $1 FOR UPDATE", basis.ID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperror.NewNotFound(basis.Type, basis.ID.String())
	}
	if err != nil {
		return fmt.Errorf("lock closing source %s/%s: %w", basis.Type, basis.ID, err)
	}
	return nil
}

// FindActivePrimaryByBasis returns the active (non-deleted) TaxInvoice for basis, or nil.
func FindActivePrimaryByBasis(ctx context.Context, basis entity.TypedRef, lock bool) (*ExistingDoc, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	sql := `SELECT id, number, date, posted, doc_function, revision_no, correction_date, source_hash, edo_status, version
		FROM doc_tax_invoices
		WHERE basis_type = $1 AND basis_id = $2 AND NOT deletion_mark`
	if lock {
		sql += " FOR UPDATE"
	}
	var out ExistingDoc
	err := q.QueryRow(ctx, sql, basis.Type, basis.ID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DocFunction,
		&out.RevisionNo, &out.CorrectionDate, &out.SourceHash, &out.EDOStatus, &out.Version,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find primary closing document: %w", err)
	}
	return &out, nil
}

// FindActiveCorrectionByBasis returns the active (non-deleted) TaxCorrection for basis, or nil.
func FindActiveCorrectionByBasis(ctx context.Context, basis entity.TypedRef, lock bool) (*ExistingDoc, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	sql := `SELECT id, number, date, posted, doc_function, revision_no, correction_date, source_hash, edo_status, version
		FROM doc_tax_corrections
		WHERE basis_type = $1 AND basis_id = $2 AND NOT deletion_mark`
	if lock {
		sql += " FOR UPDATE"
	}
	var out ExistingDoc
	err := q.QueryRow(ctx, sql, basis.Type, basis.ID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DocFunction,
		&out.RevisionNo, &out.CorrectionDate, &out.SourceHash, &out.EDOStatus, &out.Version,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find corrective closing document: %w", err)
	}
	return &out, nil
}

// LastCorrectionForInvoice returns the most recent posted TaxCorrection referencing
// taxInvoiceID (excluding exceptID), used to link sequential corrections.
func LastCorrectionForInvoice(ctx context.Context, taxInvoiceID, exceptID id.ID) (*ExistingDoc, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out ExistingDoc
	err := q.QueryRow(ctx, `SELECT id, number, date, posted, doc_function, revision_no, correction_date, source_hash, edo_status, version
		FROM doc_tax_corrections
		WHERE tax_invoice_id = $1 AND posted AND NOT deletion_mark AND id <> $2
		ORDER BY date DESC, id DESC LIMIT 1`, taxInvoiceID, exceptID).Scan(
		&out.ID, &out.Number, &out.Date, &out.Posted, &out.DocFunction,
		&out.RevisionNo, &out.CorrectionDate, &out.SourceHash, &out.EDOStatus, &out.Version,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find previous tax correction: %w", err)
	}
	return &out, nil
}

// OrgSettings reads cat_organizations__trade for orgID (zero values when absent).
func OrgSettings(ctx context.Context, orgID id.ID) (OrgClosingSettings, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out OrgClosingSettings
	err := q.QueryRow(ctx, `SELECT edo_account_id, edo_participant_id, ogrnip_date, default_closing_function, auto_issue_on_work_order_close
		FROM cat_organizations__trade WHERE id = $1`, orgID).Scan(
		&out.EDOAccountID, &out.EDOParticipantID, &out.OGRNIPDate, &out.DefaultClosingFunction, &out.AutoIssueOnWorkOrderClose,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrgClosingSettings{}, nil
	}
	if err != nil {
		return OrgClosingSettings{}, fmt.Errorf("read organization trade closing settings: %w", err)
	}
	return out, nil
}

// CounterpartySettings reads cat_counterparties__trade for counterpartyID.
func CounterpartySettings(ctx context.Context, cpID id.ID) (CounterpartyClosingSettings, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var out CounterpartyClosingSettings
	err := q.QueryRow(ctx, `SELECT edo_participant_id, ogrnip_date
		FROM cat_counterparties__trade WHERE id = $1`, cpID).Scan(&out.EDOParticipantID, &out.OGRNIPDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return CounterpartyClosingSettings{}, nil
	}
	if err != nil {
		return CounterpartyClosingSettings{}, fmt.Errorf("read counterparty trade closing settings: %w", err)
	}
	return out, nil
}

// ItemMeta holds catalog fields required for XML/printing (OKEI, code, name).
type ItemMeta struct {
	Code     string
	Name     string
	Unit     string
	OKEICode string
}

// LoadItemsMeta loads item names, codes and OKEI codes in a single query.
func LoadItemsMeta(ctx context.Context, ids []id.ID) (map[id.ID]ItemMeta, error) {
	out := make(map[id.ID]ItemMeta, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT id, code, name, unit, okei_code FROM cat_items WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("load item closing metadata: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var uid id.ID
		var m ItemMeta
		if err := rows.Scan(&uid, &m.Code, &m.Name, &m.Unit, &m.OKEICode); err != nil {
			return nil, err
		}
		out[uid] = m
	}
	return out, rows.Err()
}

// VATRateMeta holds percent and exempt flag of a VAT rate.
type VATRateMeta struct {
	Percent types.Quantity
	Exempt  bool
}

// LoadVATRatesMeta reads cat_vat_rates rows by IDs.
func LoadVATRatesMeta(ctx context.Context, ids []id.ID) (map[id.ID]VATRateMeta, error) {
	out := make(map[id.ID]VATRateMeta, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT id, percent, exempt FROM cat_vat_rates WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("load vat rates metadata: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var uid id.ID
		var m VATRateMeta
		if err := rows.Scan(&uid, &m.Percent, &m.Exempt); err != nil {
			return nil, err
		}
		out[uid] = m
	}
	return out, rows.Err()
}

// InsertRevision persists an immutable issued revision in sys_trade_tax_revisions.
func InsertRevision(ctx context.Context, rec RevisionRecord) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	_, err := q.Exec(ctx, `INSERT INTO sys_trade_tax_revisions
		(id, doc_kind, document_id, revision_no, revision_date, doc_function, reason,
		 snapshot_json, snapshot_sha256, xml_format, xml_file_id, xml_bytes, xml_sha256, issued_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		rec.ID, rec.DocKind, rec.DocumentID, rec.RevisionNo, rec.RevisionDate, rec.DocFunction, rec.Reason,
		rec.SnapshotJSON, rec.SnapshotSHA256, rec.XMLFormat, rec.XMLFileID, rec.XMLBytes, rec.XMLSHA256, rec.IssuedBy,
	)
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return apperror.NewBusinessRule(closing.CodeRevisionConflict, "Редакция с таким номером уже зафиксирована")
		}
		return fmt.Errorf("insert tax revision: %w", err)
	}
	return nil
}

// HasRevisions reports whether a closing document already has at least one issued revision.
func HasRevisions(ctx context.Context, kind closing.DocKind, docID id.ID) (bool, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sys_trade_tax_revisions WHERE doc_kind = $1 AND document_id = $2)`, kind, docID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check tax revisions: %w", err)
	}
	return exists, nil
}

// ListRevisions returns all immutable revisions of a document ordered by revision_no ASC.
func ListRevisions(ctx context.Context, kind closing.DocKind, docID id.ID) ([]RevisionRecord, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT id, doc_kind, document_id, revision_no, revision_date, doc_function, reason,
		snapshot_json, snapshot_sha256, xml_format, xml_file_id, xml_bytes, xml_sha256, issued_by, issued_at
		FROM sys_trade_tax_revisions
		WHERE doc_kind = $1 AND document_id = $2
		ORDER BY revision_no ASC`, kind, docID)
	if err != nil {
		return nil, fmt.Errorf("list tax revisions: %w", err)
	}
	defer rows.Close()
	var out []RevisionRecord
	for rows.Next() {
		var r RevisionRecord
		if err := rows.Scan(&r.ID, &r.DocKind, &r.DocumentID, &r.RevisionNo, &r.RevisionDate, &r.DocFunction, &r.Reason,
			&r.SnapshotJSON, &r.SnapshotSHA256, &r.XMLFormat, &r.XMLFileID, &r.XMLBytes, &r.XMLSHA256, &r.IssuedBy, &r.IssuedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRevision fetches a specific revision (or the latest one when revNo < 0).
func GetRevision(ctx context.Context, kind closing.DocKind, docID id.ID, revNo int) (*RevisionRecord, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var row pgx.Row
	if revNo < 0 {
		row = q.QueryRow(ctx, `SELECT id, doc_kind, document_id, revision_no, revision_date, doc_function, reason,
			snapshot_json, snapshot_sha256, xml_format, xml_file_id, xml_bytes, xml_sha256, issued_by, issued_at
			FROM sys_trade_tax_revisions
			WHERE doc_kind = $1 AND document_id = $2
			ORDER BY revision_no DESC LIMIT 1`, kind, docID)
	} else {
		row = q.QueryRow(ctx, `SELECT id, doc_kind, document_id, revision_no, revision_date, doc_function, reason,
			snapshot_json, snapshot_sha256, xml_format, xml_file_id, xml_bytes, xml_sha256, issued_by, issued_at
			FROM sys_trade_tax_revisions
			WHERE doc_kind = $1 AND document_id = $2 AND revision_no = $3`, kind, docID, revNo)
	}
	var r RevisionRecord
	err := row.Scan(&r.ID, &r.DocKind, &r.DocumentID, &r.RevisionNo, &r.RevisionDate, &r.DocFunction, &r.Reason,
		&r.SnapshotJSON, &r.SnapshotSHA256, &r.XMLFormat, &r.XMLFileID, &r.XMLBytes, &r.XMLSHA256, &r.IssuedBy, &r.IssuedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get tax revision: %w", err)
	}
	return &r, nil
}

// LoadTransmission returns the EDO transmission record for a specific revision, or nil.
func LoadTransmission(ctx context.Context, kind closing.DocKind, docID id.ID, revNo int, lock bool) (*closing.Transmission, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	sql := `SELECT id, revision_id, doc_kind, document_id, revision_no, organization_id, account_id, provider,
		sender_edo_id, recipient_edo_id, client_message_id, COALESCE(operator_message_id, ''), COALESCE(operator_entity_id, ''),
		state, signing_mode, signature_sha256, signature_bytes, last_error, clarification_text, attempt_count, version, created_by, created_at, updated_at
		FROM sys_trade_edo_transmissions
		WHERE doc_kind = $1 AND document_id = $2 AND revision_no = $3`
	if lock {
		sql += " FOR UPDATE"
	}
	var tr closing.Transmission
	err := q.QueryRow(ctx, sql, kind, docID, revNo).Scan(
		&tr.ID, &tr.RevisionID, &tr.DocKind, &tr.DocumentID, &tr.RevisionNo, &tr.OrganizationID, &tr.AccountID, &tr.Provider,
		&tr.SenderEDOID, &tr.RecipientEDOID, &tr.ClientMessageID, &tr.OperatorMessageID, &tr.OperatorEntityID,
		&tr.State, &tr.SigningMode, &tr.SignatureSHA256, &tr.SignatureBytes, &tr.LastError, &tr.ClarificationText,
		&tr.AttemptCount, &tr.Version, &tr.CreatedBy, &tr.CreatedAt, &tr.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load EDO transmission: %w", err)
	}
	return &tr, nil
}

// CreateTransmission inserts a new EDO transmission record for a revision.
func CreateTransmission(ctx context.Context, tr closing.Transmission) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	_, err := q.Exec(ctx, `INSERT INTO sys_trade_edo_transmissions
		(id, revision_id, doc_kind, document_id, revision_no, organization_id, account_id, provider,
		 sender_edo_id, recipient_edo_id, client_message_id, operator_message_id, operator_entity_id,
		 state, signing_mode, signature_sha256, signature_bytes, last_error, clarification_text, attempt_count, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,''),NULLIF($13,''),$14,$15,$16,$17,$18,$19,$20,$21)`,
		tr.ID, tr.RevisionID, tr.DocKind, tr.DocumentID, tr.RevisionNo, tr.OrganizationID, tr.AccountID, tr.Provider,
		tr.SenderEDOID, tr.RecipientEDOID, tr.ClientMessageID, tr.OperatorMessageID, tr.OperatorEntityID,
		tr.State, tr.SigningMode, tr.SignatureSHA256, tr.SignatureBytes, tr.LastError, tr.ClarificationText, tr.AttemptCount, tr.CreatedBy,
	)
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return apperror.NewBusinessRule(closing.CodeEDOLocked, "Передача в ЭДО для этой редакции уже создана")
		}
		return fmt.Errorf("insert EDO transmission: %w", err)
	}
	return SyncDocumentEDOStatus(ctx, tr.DocKind, tr.DocumentID, tr.State)
}

// UpdateTransmission updates a locked EDO transmission row and bumps version.
func UpdateTransmission(ctx context.Context, tr closing.Transmission) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	tag, err := q.Exec(ctx, `UPDATE sys_trade_edo_transmissions
		SET account_id = $2, provider = $3, sender_edo_id = $4, recipient_edo_id = $5,
		    operator_message_id = NULLIF($6, ''), operator_entity_id = NULLIF($7, ''),
		    state = $8, signing_mode = $9, signature_sha256 = $10, signature_bytes = $11,
		    last_error = $12, clarification_text = $13, attempt_count = $14, version = version + 1
		WHERE id = $1 AND version = $15`,
		tr.ID, tr.AccountID, tr.Provider, tr.SenderEDOID, tr.RecipientEDOID,
		tr.OperatorMessageID, tr.OperatorEntityID, tr.State, tr.SigningMode, tr.SignatureSHA256, tr.SignatureBytes,
		tr.LastError, tr.ClarificationText, tr.AttemptCount, tr.Version,
	)
	if err != nil {
		return fmt.Errorf("update EDO transmission: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperror.NewConcurrentModification("edo_transmission", tr.ID.String())
	}
	return SyncDocumentEDOStatus(ctx, tr.DocKind, tr.DocumentID, tr.State)
}

// AppendEDOEvent appends an immutable event. Returns inserted=false when an
// external_event_id was already recorded (idempotent event deduplication).
func AppendEDOEvent(ctx context.Context, ev closing.EDOEvent) (inserted bool, err error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var extID *string
	if ev.ExternalEventID != "" {
		extID = &ev.ExternalEventID
	}
	tag, err := q.Exec(ctx, `INSERT INTO sys_trade_edo_events
		(id, transmission_id, event_type, external_event_id, state_before, state_after, message, actor_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (transmission_id, external_event_id) WHERE external_event_id IS NOT NULL DO NOTHING`,
		ev.ID, ev.TransmissionID, ev.EventType, extID, ev.StateBefore, ev.StateAfter, ev.Message, ev.ActorID,
	)
	if err != nil {
		return false, fmt.Errorf("append EDO event: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// ListEDOEvents returns the chronological EDO event log for a transmission.
func ListEDOEvents(ctx context.Context, transmissionID id.ID) ([]closing.EDOEvent, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT id, transmission_id, event_type, COALESCE(external_event_id, ''), state_before, state_after, message, actor_id, created_at
		FROM sys_trade_edo_events
		WHERE transmission_id = $1
		ORDER BY created_at ASC, id ASC`, transmissionID)
	if err != nil {
		return nil, fmt.Errorf("list EDO events: %w", err)
	}
	defer rows.Close()
	var out []closing.EDOEvent
	for rows.Next() {
		var ev closing.EDOEvent
		if err := rows.Scan(&ev.ID, &ev.TransmissionID, &ev.EventType, &ev.ExternalEventID, &ev.StateBefore, &ev.StateAfter, &ev.Message, &ev.ActorID, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// SyncDocumentEDOStatus updates the denormalized edo_status on the parent closing document.
func SyncDocumentEDOStatus(ctx context.Context, kind closing.DocKind, docID id.ID, state closing.EDOState) error {
	table := "doc_tax_invoices"
	if kind == closing.KindTaxCorrection {
		table = "doc_tax_corrections"
	}
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	_, err := q.Exec(ctx, "UPDATE "+table+" SET edo_status = $2 WHERE id = $1", docID, state)
	if err != nil {
		return fmt.Errorf("sync %s edo_status: %w", table, err)
	}
	return nil
}

// FindPaymentDocRefs collects posted incoming payment documents linked to a
// GoodsIssue or WorkOrder to prefill line 5 ("К платёжно-расчётному документу").
func FindPaymentDocRefs(ctx context.Context, basis entity.TypedRef, loc *time.Location) (string, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	type refRow struct {
		number string
		date   time.Time
	}
	var refs []refRow
	for _, table := range []string{"doc_bank_receipts", "doc_cash_receipts"} {
		rows, err := q.Query(ctx, `SELECT number, date FROM `+table+`
			WHERE basis_type = $1 AND basis_id = $2 AND posted AND NOT deletion_mark
			ORDER BY date ASC, id ASC LIMIT 20`, basis.Type, basis.ID)
		if err != nil {
			return "", fmt.Errorf("read payment refs from %s: %w", table, err)
		}
		for rows.Next() {
			var r refRow
			if err := rows.Scan(&r.number, &r.date); err != nil {
				rows.Close()
				return "", err
			}
			refs = append(refs, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return "", err
		}
		rows.Close()
	}
	if len(refs) == 0 {
		return "", nil
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if r.number != "" {
			out = append(out, "№ "+r.number+" от "+closing.FormatDateRU(r.date, loc))
		}
	}
	return joinSemicolon(out), nil
}

func joinSemicolon(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	default:
		n := 0
		for _, p := range parts {
			n += len(p) + 2
		}
		buf := make([]byte, 0, n)
		for i, p := range parts {
			if i > 0 {
				buf = append(buf, ';', ' ')
			}
			buf = append(buf, p...)
		}
		return string(buf)
	}
}
