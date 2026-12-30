package equipmentprotocol

import (
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

const (
	Succeeded  = "succeeded"
	Failed     = "failed"
	Uncertain  = "uncertain"
	NotStarted = "not_started"

	StatusRead    = "status_read"
	SpoolAccepted = "spool_accepted"
	Unavailable   = "unavailable"
	Rejected      = "rejected_before_effect"
	Timeout       = "timeout"
	LostReply     = "lost_reply"
	Incomplete    = "incomplete"
	StartLost     = "start_lost"
	Cancelled     = "cancelled_before_call"
)

type Status struct {
	PhysicalID string `json:"physicalId"`
	State      string `json:"state"`
}

type PrintReceipt struct {
	SpoolID string `json:"spoolId"`
}

type Journal struct {
	ID       id.ID  `json:"id"`
	Sequence uint64 `json:"sequence"`
}

type Result struct {
	Attempt
	Outcome string          `json:"outcome"`
	Code    string          `json:"code"`
	Result  json.RawMessage `json:"result,omitzero"`
	Journal json.RawMessage `json:"journal,omitzero"`
}

// Prior journal state MUST come from the server's trusted record for this
// installation and attempt. A wire assertion cannot prove non-execution.
type Prior struct {
	Journal        Journal
	CanProveNoCall bool
	PhysicalID     string
}

func validReference(s string) bool {
	return len(s) > 0 && len(s) <= 64 && asciiKey(s, "-_.")
}

// DecodeResult checks an authenticated reply against an already validated
// claim. On error no state transition is authorized. A matching but incomplete
// success after a possible effect is explicitly normalized to uncertain.
func DecodeResult(data []byte, claim Claim, prior Prior) (Result, error) {
	var r Result
	if decode(data, &r) != nil || id.IsNil(claim.JobID) || id.IsNil(claim.AttemptID) || claim.Fingerprint == "" {
		return Result{}, invalid()
	}
	if r.Attempt != claim.Attempt {
		return Result{}, conflict()
	}
	if r.Outcome != NotStarted && len(r.Journal) != 0 || r.Outcome != Succeeded && len(r.Result) != 0 {
		return Result{}, invalid()
	}
	var err error
	switch r.Outcome {
	case Succeeded:
		switch claim.Operation {
		case DeviceStatus:
			var s Status
			if r.Code != StatusRead || decode(r.Result, &s) != nil || !validReference(s.PhysicalID) ||
				s.State != "ready" && s.State != "busy" && s.State != "offline" {
				return Result{}, invalid()
			}
			if s.PhysicalID != prior.PhysicalID {
				return Result{}, conflict()
			}
			r.Result, err = json.Marshal(s)
		case MarkingCheck:
			var evidence MarkingEvidence
			if r.Code != MarkingChecked || decode(r.Result, &evidence) != nil || !evidence.valid(prior.PhysicalID) {
				return Result{}, invalid()
			}
			r.Result, err = json.Marshal(evidence)
		case LabelPrint:
			var receipt PrintReceipt
			if r.Code != SpoolAccepted {
				return Result{}, invalid()
			}
			if len(r.Result) > 0 && decode(r.Result, &receipt) != nil {
				return Result{}, invalid()
			}
			if !validReference(receipt.SpoolID) {
				return Result{Attempt: r.Attempt, Outcome: Uncertain, Code: Incomplete}, nil
			}
			r.Result, err = json.Marshal(receipt)
		default:
			return Result{}, invalid()
		}
	case Failed:
		readFailure := (claim.Operation == DeviceStatus || claim.Operation == MarkingCheck) && (r.Code == Unavailable || r.Code == Timeout)
		refused := claim.Operation == LabelPrint && r.Code == Rejected
		if !readFailure && !refused {
			return Result{}, invalid()
		}
	case Uncertain:
		if claim.Operation != LabelPrint || (r.Code != Timeout && r.Code != LostReply && r.Code != Incomplete) {
			return Result{}, invalid()
		}
	case NotStarted:
		var proof Journal
		if (r.Code != StartLost && r.Code != Cancelled) || decode(r.Journal, &proof) != nil || id.IsNil(proof.ID) {
			return Result{}, invalid()
		}
		if !prior.CanProveNoCall || proof.ID != prior.Journal.ID || proof.Sequence <= prior.Journal.Sequence {
			return Result{}, conflict()
		}
		r.Journal, err = json.Marshal(proof)
	default:
		return Result{}, invalid()
	}
	if err != nil {
		return Result{}, invalid()
	}
	return r, nil
}

// Renewal carries a cancellation request, never proof that a device stopped.
type Renewal struct {
	Attempt
	CancelRequested *bool `json:"cancelRequested"`
}

func DecodeRenewal(data []byte, expected Attempt) (Renewal, error) {
	var r Renewal
	if decode(data, &r) != nil || r.CancelRequested == nil || id.IsNil(expected.JobID) ||
		id.IsNil(expected.AttemptID) || expected.Fingerprint == "" {
		return Renewal{}, invalid()
	}
	if r.Attempt != expected {
		return Renewal{}, conflict()
	}
	return r, nil
}
