package dto

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

type EquipmentWorkplaceRequest struct {
	OrganizationID id.ID   `json:"organizationId" binding:"required"`
	Code           string  `json:"code" binding:"required"`
	Name           string  `json:"name" binding:"required"`
	UserIDs        []id.ID `json:"userIds" binding:"required"`
}

type EquipmentWorkplaceUpdate struct {
	EquipmentWorkplaceRequest
	Version int64 `json:"version" binding:"required"`
	Enabled *bool `json:"enabled" binding:"required"`
}

type EquipmentWorkplace struct {
	Online         bool                 `json:"online"`
	LastSeen       *time.Time           `json:"lastSeen,omitempty"`
	AgentVersion   string               `json:"agentVersion,omitempty"`
	ID             id.ID                `json:"id"`
	OrganizationID id.ID                `json:"organizationId"`
	Code           string               `json:"code"`
	Name           string               `json:"name"`
	Version        int64                `json:"version"`
	Enabled        bool                 `json:"enabled"`
	UserIDs        *[]id.ID             `json:"userIds,omitempty"`
	AgentID        *id.ID               `json:"agentId,omitempty"`
	Pending        *EquipmentEnrollment `json:"pending,omitempty"`
}

type EquipmentPairingCode struct {
	PairingID id.ID     `json:"pairingId"`
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type EquipmentApproval struct {
	AgentID id.ID `json:"agentId" binding:"required"`
}

type EquipmentPairRequest = p.EquipmentPairRequest
type EquipmentEnrollment = p.EquipmentEnrollment
type EquipmentSessionRequest = p.EquipmentSessionRequest
type EquipmentSession = p.EquipmentSession
type EquipmentRotation = p.EquipmentRotation
type EquipmentInventory = p.Inventory
type EquipmentWaitRequest = p.WaitRequest

type EquipmentDevice struct {
	ID           id.ID    `json:"id"`
	PhysicalKey  string   `json:"physicalKey,omitempty"`
	Adapter      string   `json:"adapter"`
	Version      int64    `json:"version"`
	Capabilities []string `json:"capabilities"`
	State        string   `json:"state"`
}
type EquipmentDeviceDecision struct {
	WorkplaceID id.ID `json:"workplaceId" binding:"required"`
	Version     int64 `json:"version" binding:"required"`
}

type EquipmentMarkingDiagnostic struct {
	Source    string    `json:"source"`
	Reference string    `json:"reference"`
	CheckedAt time.Time `json:"checkedAt"`
	Decision  string    `json:"decision"`
}
type EquipmentUser struct {
	ID          id.ID  `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Active      bool   `json:"active"`
}

type EquipmentJob struct {
	Marking         *EquipmentMarkingDiagnostic `json:"marking,omitempty"`
	ResultCode      string                      `json:"resultCode,omitempty"`
	DeviceState     string                      `json:"deviceState,omitempty"`
	CancelRequested bool                        `json:"cancelRequested,omitzero"`
	ID              id.ID                       `json:"id"`
	WorkplaceID     id.ID                       `json:"workplaceId"`
	Operation       string                      `json:"operation"`
	CreatedAt       time.Time                   `json:"createdAt"`
	Status          string                      `json:"status"`
	Version         int64                       `json:"version"`
}

type EquipmentJobList struct {
	Items      []EquipmentJob `json:"items"`
	NextCursor *id.ID         `json:"nextCursor,omitempty"`
}

type EquipmentProbeRequest struct {
	Marking         *p.MarkingRequest `json:"marking,omitempty"`
	WorkplaceID     id.ID             `json:"workplaceId" binding:"required"`
	BindingVersion  int64             `json:"bindingVersion" binding:"required"`
	SettingsVersion int64             `json:"settingsVersion" binding:"required"`
}
type EquipmentAccepted struct {
	JobID id.ID `json:"jobId"`
}
type EquipmentCancel struct {
	Version int64 `json:"version" binding:"required"`
}
type EquipmentClaimRequest = p.EquipmentClaimRequest
type EquipmentDelivery = p.EquipmentDelivery
type EquipmentLease = p.EquipmentLease
type EquipmentStart = p.EquipmentStart
type EquipmentRenewal = p.Renewal
type EquipmentCompletion = p.EquipmentCompletion
