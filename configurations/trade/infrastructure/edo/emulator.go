package edo

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// EmulatorFault configures deterministic fault injection for testing timeout,
// lost response, clarification request, rejection and duplicate events.
type EmulatorFault string

const (
	FaultNone          EmulatorFault = ""
	FaultTimeoutLost   EmulatorFault = "timeout_lost"   // Operator registered the doc, but response dropped -> unknown -> reconcile finds it!
	FaultTimeoutAbsent EmulatorFault = "timeout_absent" // Request never reached operator -> unknown -> reconcile confirms absent (safe retry)!
	FaultReject        EmulatorFault = "reject"         // Counterparty rejects document
	FaultClarify       EmulatorFault = "clarify"        // Counterparty requests clarification (УоУ / УС)
	FaultRejectBefore  EmulatorFault = "reject_before"  // Operator refuses before registration (error)
)

type emulatedRecord struct {
	clientID          id.ID
	operatorMessageID string
	operatorEntityID  string
	state             closing.EDOState
	clarification     string
	sendCalls         int
	events            []closing.StatusEvent
}

// Emulator is an in-process deterministic EDO test operator.
// It is explicitly marked as an emulator (IsEmulator() == true) and never
// masquerades as a production EDO operator or qualified electronic signature.
type Emulator struct {
	mu      sync.Mutex
	stand   string
	fault   EmulatorFault
	records map[id.ID]*emulatedRecord
	byMsgID map[string]*emulatedRecord
}

var (
	_emulatorsMu sync.Mutex
	_emulators   = map[string]*Emulator{}
)

// DefaultEmulator returns the named emulator stand instance (created lazily).
func DefaultEmulator(stand string) *Emulator {
	stand = strings.TrimSpace(stand)
	if stand == "" {
		stand = "default"
	}
	_emulatorsMu.Lock()
	defer _emulatorsMu.Unlock()
	if em, ok := _emulators[stand]; ok {
		return em
	}
	em := &Emulator{
		stand:   stand,
		records: map[id.ID]*emulatedRecord{},
		byMsgID: map[string]*emulatedRecord{},
	}
	_emulators[stand] = em
	return em
}

// Reset clears stored records and fault mode on the stand.
func (e *Emulator) Reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fault = FaultNone
	e.records = map[id.ID]*emulatedRecord{}
	e.byMsgID = map[string]*emulatedRecord{}
}

// SetFault switches fault injection mode for subsequent calls.
func (e *Emulator) SetFault(f EmulatorFault) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fault = f
}

// SendCount returns how many times a document with clientID was registered.
func (e *Emulator) SendCount(clientID id.ID) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r := e.records[clientID]; r != nil {
		return r.sendCalls
	}
	return 0
}

// PushStatus allows tests to simulate an incoming buyer acceptance, rejection
// or clarification event (including duplicate events with the same externalID).
func (e *Emulator) PushStatus(clientID id.ID, state closing.EDOState, externalID, message, clarification string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.records[clientID]
	if r == nil {
		return
	}
	r.state = state
	if clarification != "" {
		r.clarification = clarification
	}
	r.events = append(r.events, closing.StatusEvent{
		ExternalEventID: externalID,
		State:           state,
		Message:         message,
		Clarification:   clarification,
		OccurredAt:      time.Now().UTC(),
	})
}

func (e *Emulator) ProviderName() string { return string(ProviderEmulator) }
func (e *Emulator) IsEmulator() bool     { return true }

func (e *Emulator) Send(_ context.Context, req closing.SendRequest) (closing.SendResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.fault == FaultRejectBefore {
		return closing.SendResult{
			State:   closing.EDOError,
			Message: "Эмулятор ЭДО: отказ оператора до регистрации документа",
		}, nil
	}
	if e.fault == FaultTimeoutAbsent {
		return closing.SendResult{
			State:   closing.EDOUnknown,
			Message: "Эмулятор ЭДО: потерян ответ оператора до регистрации. Выполните сверку",
		}, nil
	}

	rec := e.records[req.ClientMessageID]
	if rec == nil {
		msgID := "emu-msg-" + id.Compact(id.New())
		entID := "emu-ent-" + id.Compact(id.New())
		rec = &emulatedRecord{
			clientID:          req.ClientMessageID,
			operatorMessageID: msgID,
			operatorEntityID:  entID,
			state:             closing.EDOSent,
			sendCalls:         1,
			events: []closing.StatusEvent{{
				ExternalEventID: "emu:sent:" + msgID,
				State:           closing.EDOSent,
				Message:         "Эмулятор ЭДО: документ зарегистрирован",
				OccurredAt:      time.Now().UTC(),
			}},
		}
		e.records[req.ClientMessageID] = rec
		e.byMsgID[msgID] = rec
	} else {
		rec.sendCalls++
	}

	if e.fault == FaultTimeoutLost {
		// Registered at the operator, but network response was lost before reaching Metapus.
		return closing.SendResult{
			State:   closing.EDOUnknown,
			Message: "Эмулятор ЭДО: ответ потерян после отправки. Выполните сверку статуса",
		}, nil
	}
	return closing.SendResult{
		State:             closing.EDOSent,
		OperatorMessageID: rec.operatorMessageID,
		OperatorEntityID:  rec.operatorEntityID,
		ExternalEventID:   "emu:sent:" + rec.operatorMessageID,
		Message:           "Эмулятор ЭДО (тестовый режим): документ передан оператору",
	}, nil
}

func (e *Emulator) CheckStatus(_ context.Context, req closing.StatusRequest) (closing.StatusResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	rec := e.records[req.ClientMessageID]
	if rec == nil && req.OperatorMessageID != "" {
		rec = e.byMsgID[req.OperatorMessageID]
	}
	if rec == nil {
		return closing.StatusResult{
			Found:   false,
			State:   closing.EDOError,
			Message: "Эмулятор ЭДО: документ не найден у оператора",
		}, nil
	}

	// Deterministic progression on status poll when no explicit event was pushed.
	switch rec.state {
	case closing.EDOSent:
		rec.state = closing.EDODelivered
		rec.events = append(rec.events, closing.StatusEvent{
			ExternalEventID: "emu:delivered:" + rec.operatorMessageID,
			State:           closing.EDODelivered,
			Message:         "Эмулятор ЭДО: доставлено контрагенту (подтверждение оператора)",
			OccurredAt:      time.Now().UTC(),
		})
	case closing.EDODelivered:
		switch e.fault {
		case FaultReject:
			rec.state = closing.EDORejected
			rec.events = append(rec.events, closing.StatusEvent{
				ExternalEventID: "emu:rejected:" + rec.operatorMessageID,
				State:           closing.EDORejected,
				Message:         "Эмулятор ЭДО: покупатель отклонил документ",
				OccurredAt:      time.Now().UTC(),
			})
		case FaultClarify:
			rec.state = closing.EDOClarificationRequested
			rec.clarification = "Просим уточнить реквизиты адреса грузополучателя"
			rec.events = append(rec.events, closing.StatusEvent{
				ExternalEventID: "emu:clarify:" + rec.operatorMessageID,
				State:           closing.EDOClarificationRequested,
				Message:         "Эмулятор ЭДО: получено уведомление об уточнении (УС)",
				Clarification:   rec.clarification,
				OccurredAt:      time.Now().UTC(),
			})
		default:
			rec.state = closing.EDOAccepted
			rec.events = append(rec.events, closing.StatusEvent{
				ExternalEventID: "emu:accepted:" + rec.operatorMessageID,
				State:           closing.EDOAccepted,
				Message:         "Эмулятор ЭДО: документ принят контрагентом",
				OccurredAt:      time.Now().UTC(),
			})
		}
	}

	events := make([]closing.StatusEvent, len(rec.events))
	copy(events, rec.events)
	return closing.StatusResult{
		Found:             true,
		State:             rec.state,
		OperatorMessageID: rec.operatorMessageID,
		OperatorEntityID:  rec.operatorEntityID,
		Message:           "Эмулятор ЭДО: статус обновлён",
		Clarification:     rec.clarification,
		Events:            events,
	}, nil
}

func (e *Emulator) Reconcile(_ context.Context, req closing.StatusRequest) (closing.StatusResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	rec := e.records[req.ClientMessageID]
	if rec == nil {
		return closing.StatusResult{
			Found:   false,
			State:   closing.EDOError,
			Message: "Эмулятор ЭДО: сверка подтвердила отсутствие документа у оператора, можно повторить отправку",
		}, nil
	}
	events := make([]closing.StatusEvent, len(rec.events))
	copy(events, rec.events)
	return closing.StatusResult{
		Found:             true,
		State:             rec.state,
		OperatorMessageID: rec.operatorMessageID,
		OperatorEntityID:  rec.operatorEntityID,
		Message:           "Эмулятор ЭДО: сверка нашла исходный документ у оператора, повторная отправка не требуется",
		Clarification:     rec.clarification,
		Events:            events,
	}, nil
}
