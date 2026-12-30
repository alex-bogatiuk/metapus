package equipmentprotocol

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// Status probes are bounded by five seconds. Short leases leave room for
// recovery within the original 30 second start window.
const StatusLease = 10 * time.Second
const StatusRenew = 3 * time.Second

type EquipmentClaimRequest struct {
	Busy []id.ID `json:"busy" binding:"required"`
}

// Keep the v1 claim and its canonical fingerprint unchanged. The physical
// target and revision are echoed and verified separately before execution.
type EquipmentDelivery struct {
	Claim           Claim  `json:"claim"`
	PhysicalKey     string `json:"physicalKey"`
	SettingsVersion int64  `json:"settingsVersion"`
}

type EquipmentLease struct {
	Attempt
	LeaseToken      string `json:"leaseToken" binding:"required"`
	PhysicalKey     string `json:"physicalKey" binding:"required"`
	SettingsVersion int64  `json:"settingsVersion" binding:"required"`
}

func (d EquipmentDelivery) Lease() EquipmentLease {
	return EquipmentLease{Attempt: d.Claim.Attempt, LeaseToken: d.Claim.LeaseToken, PhysicalKey: d.PhysicalKey, SettingsVersion: d.SettingsVersion}
}

type EquipmentStart struct {
	Attempt
	Execute     bool      `json:"execute"`
	ServerTime  time.Time `json:"serverTime"`
	StartBefore time.Time `json:"startBefore"`
}
type EquipmentCompletion struct {
	Lease EquipmentLease `json:"lease" binding:"required"`
	Reply Result         `json:"reply" binding:"required"`
}
