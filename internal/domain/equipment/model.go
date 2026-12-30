// Package equipment models tenant-local device jobs independently of the
// agent transport, database and installed drivers.
package equipment

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

const OptionKey = "equipment"

type Clock interface{ Now() time.Time }

type Contact struct {
	TenantID, AgentID id.ID
	LastSeen          time.Time
	Version           string
}

// Online describes connectivity only. It cannot grant an installation access.
func (c Contact) Online(now time.Time) bool {
	return !c.LastSeen.IsZero() && !now.Before(c.LastSeen) && now.Sub(c.LastSeen) < 45*time.Second
}

type Contacts interface {
	Latest(ctx context.Context, tenantID id.ID, agents []id.ID) (map[id.ID]Contact, error)
	Observe(context.Context, Contact) error
	LastContact(ctx context.Context, tenantID, agentID id.ID) (Contact, error)
}

type Workplace struct {
	ID, OrganizationID id.ID
	Code, Name         string
}

type Agent struct {
	ID, WorkplaceID id.ID
	SecretDigest    [32]byte
}

type Pairing struct {
	ID, WorkplaceID, InitiatorID id.ID
	CodeDigest                   [32]byte
	ExpiresAt                    time.Time
}

type DeviceState string

const (
	Candidate DeviceState = "candidate"
	Active    DeviceState = "active"
	Disabled  DeviceState = "disabled"
)

type Device struct {
	SettingsVersion      int64
	ID, WorkplaceID      id.ID
	PhysicalKey, Adapter string
	Capabilities         []string
	State                DeviceState
}

type Effect string

const (
	Read         Effect = "read"
	Repeatable   Effect = "repeatable"
	Irreversible Effect = "irreversible"
)

type Status string

const (
	Queued    Status = "queued"
	Claimed   Status = "claimed"
	Running   Status = "running"
	Uncertain Status = "uncertain"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Expired   Status = "expired"
	Cancelled Status = "cancelled"
)

type Job struct {
	ID, InitiatorID, WorkplaceID, DeviceID     id.ID
	Owner, BusinessKey, Operation, Fingerprint string
	BindingVersion, SettingsVersion            int64
	SchemaVersion                              int
	Effect                                     Effect
	StartBefore                                time.Time
}

// State is the public projection. Payloads, secrets and driver responses
// never participate in a status read.
type State struct {
	Job
	CreatedAt       time.Time
	Status          Status
	Version         int64
	CancelRequested bool
	Attempts        int
}

type Action string

const (
	Claim         Action = "claim"
	Start         Action = "start"
	Cancel        Action = "cancel"
	AgentRevoked  Action = "agent_revoked"
	TargetChanged Action = "target_changed"
	LeaseExpired  Action = "lease_expired"
	Deadline      Action = "deadline"
	Complete      Action = "complete"
	Refused       Action = "refused"
	MissingReply  Action = "missing_reply"
	// VerifiedNoCall is only for a trusted journal proof, never a timeout.
	VerifiedNoCall Action = "verified_no_call"
	Confirmed      Action = "confirmed"
	Disproved      Action = "disproved"
)

func (s State) BlocksDevice() bool {
	return s.Status == Claimed || s.Status == Running || s.Status == Uncertain && s.Effect == Irreversible
}

// Next checks lifecycle transitions. A running cancellation is a request,
// not an outcome. The caller must fence the lease and verify evidence.
func (s State) Next(action Action, now time.Time) (Status, error) {
	inTime := now.Before(s.StartBefore)
	switch s.Status {
	case Queued, Claimed:
		switch {
		case action == Cancel || action == TargetChanged:
			return Cancelled, nil
		case action == Deadline && !inTime:
			return Expired, nil
		case action == Claim && s.Status == Queued && inTime:
			return Claimed, nil
		case action == Start && s.Status == Claimed && inTime:
			return Running, nil
		case (action == LeaseExpired || action == AgentRevoked) && s.Status == Claimed:
			if !inTime {
				return Expired, nil
			}
			if s.Effect == Read {
				return s.retry(inTime), nil
			}
			return Queued, nil
		}
	case Running:
		switch action {
		case Complete:
			return Succeeded, nil
		case Refused:
			return Failed, nil
		case Cancel:
			if !s.CancelRequested {
				return Running, nil
			}
		case LeaseExpired, AgentRevoked, MissingReply:
			if s.Effect != Read {
				return Uncertain, nil
			}
			return s.retry(inTime), nil
		case VerifiedNoCall:
			return s.retry(inTime), nil
		}
	case Uncertain:
		switch action {
		case Confirmed:
			return Succeeded, nil
		case Disproved:
			return Failed, nil
		case VerifiedNoCall:
			return s.retry(inTime), nil
		}
	}
	return "", apperror.NewConflict("Состояние задания не допускает эту операцию")
}

func (s State) retry(inTime bool) Status {
	if !inTime || s.Attempts >= 3 || s.CancelRequested {
		return Failed
	}
	return Queued
}

// Change identifies the expected job revision. AttemptID and AgentID are
// mandatory for agent calls. Expiry is performed by the system.
type Change struct {
	JobID, AttemptID, AgentID, UserID, CorrelationID, EvidenceID id.ID
	Version, Generation                                          int64
	Action                                                       Action
	LeaseDigest                                                  [32]byte
	LeaseUntil                                                   time.Time
	Snapshot, Result                                             []byte
}

type Repository interface {
	CreateWorkplace(context.Context, Workplace) error
	Assign(ctx context.Context, workplace, user id.ID) error
	IssuePairing(context.Context, Pairing) error
	RegisterAgent(context.Context, Agent) error
	RegisterDevice(context.Context, Device) error
	Enqueue(ctx context.Context, job Job, payload []byte) (id.ID, error)
	State(ctx context.Context, job id.ID) (State, error)
	Apply(context.Context, Change) error
}
