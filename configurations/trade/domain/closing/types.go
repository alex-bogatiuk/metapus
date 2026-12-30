// Package closing implements closing tax documents for trade: invoices
// (Счёт-фактура), universal transfer documents (УПД status 1 and 2),
// corrective invoices (КСФ), universal correction documents (УКД status 1 and 2),
// immutable revisions, FNS XML 5.03 / 5.02 serialization & validation, and
// EDO exchange state transitions.
//
// Normative basis (verified for 2026):
//   - Government Decree of the RF No. 1137 of 26.12.2011 (as amended by Decree No. 26 of 23.01.2026:
//     line 5b for advance invoices, sole-trader OGRNIP + assignment date, 22% / 5% / 7% VAT rates).
//   - FNS Order No. ED-7-26/970@ of 19.12.2023 (as amended by No. ED-7-26/1032@ of 15.11.2024),
//     Annex 1 — electronic UPD/SF format v5.03 (KND 1115131, ON_NSCHFDOPPR), mandatory since 01.04.2025.
//   - FNS Order No. ED-1-26/29@ of 19.01.2026, Annex 1 — electronic UKD/KSF format v5.02
//     (KND 1115133, ON_NKORSCHFDOPPR), transition period with v5.01 until 01.04.2027.
//   - FNS Letters No. MMV-20-3/96@ of 21.10.2013 (UPD form) and No. MMV-20-15/86@ of 17.10.2014 (UKD form).
//   - Ministry of Finance Orders No. 14n of 05.02.2021 (in force until 01.04.2027) and No. 76n of 16.06.2026
//     (universal messages replacing IoP/UoU from 01.04.2027).
package closing

const (
	// CodeAlreadyExists: a closing document already exists for the source basis.
	CodeAlreadyExists = "TRADE_CLOSING_EXISTS"
	// CodeSourceUnfit: the source document is not posted, not closed, or has no billable lines.
	CodeSourceUnfit = "TRADE_CLOSING_SOURCE_UNFIT"
	// CodeSupplierOwned: purchase documents cannot produce outgoing supplier tax invoices.
	CodeSupplierOwned = "TRADE_CLOSING_SUPPLIER_OWNED"
	// CodeRequisitesMissing: mandatory seller, buyer, currency or VAT requisites are incomplete.
	CodeRequisitesMissing = "TRADE_CLOSING_REQUISITES_MISSING"
	// CodeXMLInvalid: generated XML failed structural or arithmetic schema validation.
	CodeXMLInvalid = "TRADE_CLOSING_XML_INVALID"
	// CodeEDOLocked: EDO transmission is already in flight or finished and cannot be re-sent.
	CodeEDOLocked = "TRADE_CLOSING_EDO_LOCKED"
	// CodeEDOUnknown: previous EDO send outcome is unknown and requires reconciliation first.
	CodeEDOUnknown = "TRADE_CLOSING_EDO_UNKNOWN"
	// CodeRevisionConflict: document version or revision mismatch.
	CodeRevisionConflict = "TRADE_CLOSING_REVISION_CONFLICT"
	// CodeNoChanges: a revision was requested with neither reason nor changed data.
	CodeNoChanges = "TRADE_CLOSING_NO_CHANGES"
	// CodeOriginalMissing: a corrective document requires an issued primary tax invoice first.
	CodeOriginalMissing = "TRADE_CLOSING_ORIGINAL_MISSING"
)

// DocKind identifies the two closing document families.
type DocKind string

const (
	KindTaxInvoice    DocKind = "tax_invoice"
	KindTaxCorrection DocKind = "tax_correction"
)

// DocFunction identifies the legal function of a primary or corrective closing document.
type DocFunction string

const (
	// Primary document functions (KND 1115131, FNS format 5.03).
	FuncSF   DocFunction = "sf"    // СЧФ — счёт-фактура
	FuncUPD1 DocFunction = "upd_1" // СЧФДОП — УПД статус 1 (счёт-фактура и передаточный документ)
	FuncUPD2 DocFunction = "upd_2" // ДОП — УПД статус 2 (только передаточный документ без СФ)

	// Corrective document functions (KND 1115133, FNS format 5.02).
	FuncKSF  DocFunction = "ksf"   // КСЧФ — корректировочный счёт-фактура
	FuncUKD1 DocFunction = "ukd_1" // КСЧФДИС — УКД статус 1 (КСФ и документ об изменении стоимости)
	FuncUKD2 DocFunction = "ukd_2" // ДИС — УКД статус 2 (только документ об изменении стоимости)
)

// IsPrimary reports whether f is valid for TaxInvoice.
func (f DocFunction) IsPrimary() bool {
	return f == FuncSF || f == FuncUPD1 || f == FuncUPD2
}

// IsCorrective reports whether f is valid for TaxCorrection.
func (f DocFunction) IsCorrective() bool {
	return f == FuncKSF || f == FuncUKD1 || f == FuncUKD2
}

// HasTaxInvoiceFunction reports whether the function acts as a VAT invoice (СФ / УПД-1 / КСФ / УКД-1).
func (f DocFunction) HasTaxInvoiceFunction() bool {
	return f == FuncSF || f == FuncUPD1 || f == FuncKSF || f == FuncUKD1
}

// HasTransferFunction reports whether the function includes primary transfer/change confirmation (УПД / УКД).
func (f DocFunction) HasTransferFunction() bool {
	return f == FuncUPD1 || f == FuncUPD2 || f == FuncUKD1 || f == FuncUKD2
}

// UPDStatus returns "1", "2" or "" for pure SF/KSF.
func (f DocFunction) UPDStatus() string {
	switch f {
	case FuncUPD1, FuncUKD1:
		return "1"
	case FuncUPD2, FuncUKD2:
		return "2"
	default:
		return ""
	}
}

// XMLFunction returns the FNS XML attribute «Функция».
func (f DocFunction) XMLFunction() string {
	switch f {
	case FuncSF:
		return "СЧФ"
	case FuncUPD1:
		return "СЧФДОП"
	case FuncUPD2:
		return "ДОП"
	case FuncKSF:
		return "КСЧФ"
	case FuncUKD1:
		return "КСЧФДИС"
	case FuncUKD2:
		return "ДИС"
	default:
		return ""
	}
}

// Label returns the human-readable Russian title of the function.
func (f DocFunction) Label() string {
	switch f {
	case FuncSF:
		return "Счёт-фактура"
	case FuncUPD1:
		return "УПД (статус 1 — СФ и передаточный)"
	case FuncUPD2:
		return "УПД (статус 2 — передаточный)"
	case FuncKSF:
		return "Корректировочный счёт-фактура"
	case FuncUKD1:
		return "УКД (статус 1 — КСФ и изменение стоимости)"
	case FuncUKD2:
		return "УКД (статус 2 — изменение стоимости)"
	default:
		return string(f)
	}
}

// EDOState tracks the lifecycle of a closing document and its EDO transmission.
type EDOState string

const (
	EDODraft                  EDOState = "draft"
	EDOReady                  EDOState = "ready"
	EDOPrepared               EDOState = "prepared"
	EDOSignatureRequired      EDOState = "signature_required"
	EDOSending                EDOState = "sending"
	EDOUnknown                EDOState = "unknown"
	EDOSent                   EDOState = "sent"
	EDODelivered              EDOState = "delivered"
	EDOAccepted               EDOState = "accepted"
	EDOClarificationRequested EDOState = "clarification_requested"
	EDORejected               EDOState = "rejected"
	EDOError                  EDOState = "error"
)

// SigningMode explicitly records how an EDO payload is signed (never faking a real QES).
type SigningMode string

const (
	SignNone               SigningMode = "none"
	SignExternalDetached   SigningMode = "external_detached"
	SignStagingTestSign    SigningMode = "staging_test_signature"
)

// SourceKind mirrors item.Kind in closing document lines.
type SourceKind string

const (
	SourceGoods   SourceKind = "goods"
	SourceService SourceKind = "service"
	SourceWork    SourceKind = "work"
)

// XMLFormatVersion constants matching active FNS orders.
const (
	FormatUPD503 = "5.03"
	FormatUKD502 = "5.02"

	KNDUPD = "1115131"
	KNDUKD = "1115133"

	ProgramVersion = "Metapus Trade 12.14.0"
)
