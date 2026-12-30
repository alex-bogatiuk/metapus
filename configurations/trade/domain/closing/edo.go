package closing

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Transmission represents the EDO exchange state for one specific issued revision.
type Transmission struct {
	ID                id.ID
	RevisionID        id.ID
	DocKind           DocKind
	DocumentID        id.ID
	RevisionNo        int
	OrganizationID    id.ID
	AccountID         id.ID
	Provider          string
	SenderEDOID       string
	RecipientEDOID    string
	ClientMessageID   id.ID
	OperatorMessageID string
	OperatorEntityID  string
	State             EDOState
	SigningMode       SigningMode
	SignatureSHA256   string
	SignatureBytes    []byte
	LastError         string
	ClarificationText string
	AttemptCount      int
	Version           int
	CreatedBy         id.ID
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// EDOEvent is one append-only audit entry in the exchange history.
type EDOEvent struct {
	ID              id.ID
	TransmissionID  id.ID
	EventType       string
	ExternalEventID string
	StateBefore     EDOState
	StateAfter      EDOState
	Message         string
	ActorID         *id.ID
	CreatedAt       time.Time
}

// CanSend reports whether a transmission may initiate an operator Send call.
// Critically, `sending`, `unknown`, `sent`, `delivered`, `accepted` and
// `clarification_requested` are strictly blocked from re-sending to prevent
// duplicate dispatches; `unknown` requires explicit Reconcile first.
func CanSend(state EDOState) error {
	switch state {
	case "", EDOPrepared, EDOError:
		return nil
	case EDOUnknown:
		return apperror.NewBusinessRule(CodeEDOUnknown, "Результат предыдущей отправки в ЭДО неизвестен. Сначала выполните сверку статуса у оператора")
	case EDOSignatureRequired:
		return apperror.NewValidation("Перед отправкой прикрепите откреплённую электронную подпись (УКЭП) или подтвердите тестовый режим стейджинга")
	default:
		return apperror.NewBusinessRule(CodeEDOLocked, "Эта редакция документа уже отправлена или обработана в ЭДО. Для изменений оформите исправление или корректировку")
	}
}

// IsTerminalState reports whether no further automatic transitions are expected.
func IsTerminalState(state EDOState) bool {
	return state == EDOAccepted || state == EDORejected
}

// CanTransition checks whether moving an EDO transmission from -> to is valid.
func CanTransition(from, to EDOState) bool {
	if from == to {
		return true
	}
	switch from {
	case "", EDOPrepared:
		return to == EDOSignatureRequired || to == EDOSending || to == EDOError
	case EDOSignatureRequired:
		return to == EDOPrepared || to == EDOSending
	case EDOSending:
		return to == EDOSent || to == EDOUnknown || to == EDOError
	case EDOUnknown:
		// Reconciliation may discover the send actually succeeded, was delivered/accepted,
		// or never reached the operator (error -> allows safe retry).
		return to == EDOSent || to == EDODelivered || to == EDOAccepted ||
			to == EDOClarificationRequested || to == EDORejected || to == EDOError
	case EDOSent:
		return to == EDODelivered || to == EDOAccepted || to == EDOClarificationRequested || to == EDORejected || to == EDOError
	case EDODelivered:
		return to == EDOAccepted || to == EDOClarificationRequested || to == EDORejected
	case EDOClarificationRequested:
		return to == EDOAccepted || to == EDORejected
	case EDOError:
		return to == EDOPrepared || to == EDOSending || to == EDOSignatureRequired
	case EDOAccepted, EDORejected:
		return false
	default:
		return false
	}
}

// SendRequest is passed to an EDO operator adapter outside DB transactions.
type SendRequest struct {
	ClientMessageID id.ID
	DocKind         DocKind
	DocFunction     DocFunction
	RevisionNo      int
	SenderEDOID     string
	RecipientEDOID  string
	XMLFileName     string
	XMLBytes        []byte
	SigningMode     SigningMode
	SignatureBytes  []byte
}

// SendResult captures the operator response to a Send call.
type SendResult struct {
	State             EDOState // EDOSent | EDOUnknown | EDOError
	OperatorMessageID string
	OperatorEntityID  string
	ExternalEventID   string
	Message           string
}

// StatusRequest asks the operator for the current status and new events of a transmission.
type StatusRequest struct {
	ClientMessageID   id.ID
	OperatorMessageID string
	OperatorEntityID  string
	SenderEDOID       string
}

// StatusEvent is one normalized operator status update (delivery, acceptance,
// rejection, clarification request / universal message).
type StatusEvent struct {
	ExternalEventID string
	State           EDOState
	Message         string
	Clarification   string
	OccurredAt      time.Time
}

// StatusResult is returned by Operator.CheckStatus / Operator.Reconcile.
type StatusResult struct {
	Found             bool
	State             EDOState
	OperatorMessageID string
	OperatorEntityID  string
	Message           string
	Clarification     string
	Events            []StatusEvent
}

// Operator is the port implemented by EDO adapters (e.g. Kontur.Diadoc staging,
// local test emulator). All methods are invoked strictly outside DB transactions.
type Operator interface {
	ProviderName() string
	IsEmulator() bool
	Send(ctx context.Context, req SendRequest) (SendResult, error)
	CheckStatus(ctx context.Context, req StatusRequest) (StatusResult, error)
	Reconcile(ctx context.Context, req StatusRequest) (StatusResult, error)
}
