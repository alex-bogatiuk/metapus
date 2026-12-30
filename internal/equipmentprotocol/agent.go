package equipmentprotocol

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

type EquipmentPairRequest struct {
	SecretDigest string `json:"secretDigest" binding:"required"`
}

type EquipmentEnrollment struct {
	PairingID id.ID  `json:"pairingId"`
	AgentID   id.ID  `json:"agentId"`
	CheckID   string `json:"checkId"`
	Status    string `json:"status"`
}

type EquipmentSessionRequest struct {
	ProtocolVersion int `json:"protocolVersion" binding:"required"`
}

type EquipmentSession struct {
	Token       string    `json:"token"`
	WorkplaceID id.ID     `json:"workplaceId"`
	Generation  int64     `json:"generation"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type EquipmentRotation struct {
	CurrentSecret    string `json:"currentSecret" binding:"required"`
	NextSecretDigest string `json:"nextSecretDigest" binding:"required"`
}

// Discovery is the closed wire projection. Transport addresses, operating
// system paths, manufacturer serials and adapter settings never cross it.
type Discovery struct {
	PhysicalKey string `json:"physicalKey" binding:"required"`
	Adapter     string `json:"adapter" binding:"required"`
	Version     int    `json:"version" binding:"required"`
}
type Inventory struct {
	ProtocolVersion int         `json:"protocolVersion" binding:"required"`
	Devices         []Discovery `json:"devices" binding:"required"`
}

type WaitRequest struct {
	AgentVersion string `json:"agentVersion" binding:"required"`
}

const (
	MaxDevices       = 32
	EmulatedPrinter  = "emulator.printer"
	EmulatedRegister = "emulator.register"
)

// Capabilities are defined by the platform, never supplied by a client.
func Capabilities(adapter string, version int) []string {
	if version != 1 {
		return nil
	}
	switch adapter {
	case EmulatedPrinter:
		return []string{"device.status@1", "label.print@1"}
	case EmulatedRegister:
		return []string{"device.status@1", "marking.check@1"}
	}
	return nil
}
