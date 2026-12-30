package equipment

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

type Place struct {
	Contact Contact
	Online  bool
	Workplace
	Version                                   int64
	Enabled                                   bool
	Users                                     []id.ID
	ActiveAgent, PendingAgent, PendingPairing id.ID
}

type Enrollment struct {
	Pairing
	AgentID id.ID
	Status  string
	Tries   int
}

type Installation struct {
	Agent
	Generation int64
	Status     string
}

type UserCard struct {
	ID          id.ID
	Email       string
	DisplayName string
	Active      bool
}

type Session struct {
	Tenant               string
	AgentID, WorkplaceID id.ID
	Generation           int64
	ExpiresAt            time.Time
}

// Bindings are always accessed through the caller's tenant transaction.
// Mutations first lock the workplace, then a pairing or an installation.
type Bindings interface {
	Delivery
	Users(ctx context.Context, search string, ids []id.ID) ([]UserCard, error)
	RegisterDevice(context.Context, Device) error
	Devices(ctx context.Context, place id.ID, lock bool) ([]Device, error)
	SetDeviceState(ctx context.Context, device Device, state DeviceState) error
	CreateWorkplace(context.Context, Workplace) error
	SavePlace(context.Context, Place) error
	Places(ctx context.Context, user, place id.ID, lock bool) ([]Place, error)
	IssuePairing(context.Context, Pairing) error
	Enrollment(ctx context.Context, pairing id.ID, lock bool) (Enrollment, error)
	InvalidatePairings(ctx context.Context, place id.ID) error
	SetPairing(ctx context.Context, pairing id.ID, status string, agent id.ID, tries int) error
	RegisterAgent(context.Context, Agent) error
	Installation(ctx context.Context, agent id.ID, lock bool) (Installation, error)
	Activate(ctx context.Context, agent id.ID) error
	Rotate(ctx context.Context, agent id.ID, digest [32]byte) error
	Revoke(ctx context.Context, agent, actor id.ID) error
	State(context.Context, id.ID) (State, error)
	DiagnosticResult(ctx context.Context, job id.ID, version int64) ([]byte, error)
	Diagnostics(ctx context.Context, workplace, after id.ID) ([]State, error)
}
