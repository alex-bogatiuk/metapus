// Package equipmentprotocol defines the closed v1 messages shared by Metapus
// and its equipment agent. It has no transport, driver or storage dependency.
package equipmentprotocol

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

const (
	ProtocolVersion = 1
	MaxMessageBytes = 8192
	DeviceStatus    = "device.status"
	LabelPrint      = "label.print"
	Read            = "read"
	Repeatable      = "repeatable"
)

// Limits returns the maximum queue age at start and driver call duration.
func Limits(operation string) (start, call time.Duration, err error) {
	switch operation {
	case DeviceStatus, MarkingCheck:
		return 30 * time.Second, 5 * time.Second, nil
	case LabelPrint:
		return 2 * time.Minute, 15 * time.Second, nil
	default:
		return 0, 0, invalid()
	}
}

// Attempt binds replies to this delivery. The fingerprint, unlike the lease,
// remains stable when another attempt is issued for the same job.
type Attempt struct {
	JobID       id.ID  `json:"jobId"`
	AttemptID   id.ID  `json:"attemptId"`
	Fingerprint string `json:"fingerprint"`
}

type Label struct {
	Template string `json:"template"`
	Caption  string `json:"caption"`
}

type Claim struct {
	Attempt
	ProtocolVersion int             `json:"protocolVersion"`
	LeaseToken      string          `json:"leaseToken"`
	LeaseUntil      time.Time       `json:"leaseUntil"`
	DeviceID        id.ID           `json:"deviceId"`
	BindingVersion  int64           `json:"bindingVersion"`
	Operation       string          `json:"operation"`
	SchemaVersion   int             `json:"schemaVersion"`
	EffectClass     string          `json:"effectClass"`
	Payload         json.RawMessage `json:"payload"`
}

func invalid() error {
	return apperror.NewValidation("Некорректное сообщение оборудования")
}

func conflict() error {
	return apperror.NewConflict("Сообщение не соответствует заданию оборудования")
}

func decode[T Claim | MarkingRequest | MarkingEvidence | Label | *struct{} | Status | PrintReceipt | Journal | Result | Renewal](data []byte, target *T) error {
	if len(data) == 0 || len(data) > MaxMessageBytes || json.UnmarshalStrict(data, target) != nil {
		return invalid()
	}
	return nil
}

// Label decodes the only printable format in v1. The driver adds the job ID
// to one copy locally. Captions are plain text, never raw printer language.
func (c Claim) Label() (Label, error) {
	var label Label
	if c.Operation != LabelPrint || decode(c.Payload, &label) != nil || label.Template != "test" ||
		strings.TrimSpace(label.Caption) == "" || utf8.RuneCountInString(label.Caption) > 48 {
		return Label{}, invalid()
	}
	for _, ch := range label.Caption {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && !strings.ContainsRune(" .,-№", ch) {
			return Label{}, invalid()
		}
	}
	return label, nil
}

// ComputeFingerprint canonicalizes the typed command, never the received
// JSON bytes. Protocol and delivery metadata do not identify the action.
func (c Claim) ComputeFingerprint() (string, error) {
	var payload json.RawMessage
	switch c.Operation {
	case DeviceStatus:
		var empty *struct{}
		if c.EffectClass != Read || decode(c.Payload, &empty) != nil || empty == nil {
			return "", invalid()
		}
		payload = json.RawMessage("{}")
	case MarkingCheck:
		m, err := c.Marking()
		if err != nil || c.EffectClass != Read {
			return "", invalid()
		}
		payload, err = json.Marshal(m)
		if err != nil {
			return "", invalid()
		}
	case LabelPrint:
		label, err := c.Label()
		if err != nil || c.EffectClass != Repeatable {
			return "", invalid()
		}
		payload, err = json.Marshal(label)
		if err != nil {
			return "", invalid()
		}
	default:
		return "", invalid()
	}
	if c.SchemaVersion != 1 || id.IsNil(c.DeviceID) || c.BindingVersion < 1 {
		return "", invalid()
	}
	return command.Fingerprint(struct {
		DeviceID       id.ID           `json:"deviceId"`
		BindingVersion int64           `json:"bindingVersion"`
		Operation      string          `json:"operation"`
		SchemaVersion  int             `json:"schemaVersion"`
		EffectClass    string          `json:"effectClass"`
		Payload        json.RawMessage `json:"payload"`
	}{c.DeviceID, c.BindingVersion, c.Operation, c.SchemaVersion, c.EffectClass, payload})
}

// DecodeClaim runs before a start request. The caller must additionally
// check the local device, binding and the server's one-use start decision.
func DecodeClaim(data []byte, now time.Time) (Claim, error) {
	var c Claim
	if decode(data, &c) != nil || c.ProtocolVersion != ProtocolVersion ||
		id.IsNil(c.JobID) || id.IsNil(c.AttemptID) || c.JobID == c.AttemptID ||
		len(c.LeaseToken) < 32 || len(c.LeaseToken) > 128 ||
		!c.LeaseUntil.After(now) || c.LeaseUntil.Location() != time.UTC {
		return Claim{}, invalid()
	}
	if !asciiKey(c.LeaseToken, "-_") {
		return Claim{}, invalid()
	}
	fp, err := c.ComputeFingerprint()
	if err != nil {
		return Claim{}, err
	}
	if fp != c.Fingerprint {
		return Claim{}, conflict()
	}
	return c, nil
}

// asciiKey accepts identifiers from the protocol's restricted alphabet.
func asciiKey(s, punctuation string) bool {
	for _, ch := range s {
		if ch > 127 || !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && !strings.ContainsRune(punctuation, ch) {
			return false
		}
	}
	return true
}
