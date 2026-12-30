package contracts

import "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"

func equipmentContracts() []Contract {
	return []Contract{
		Request[dto.EquipmentProbeRequest]("EquipmentProbeRequest"),
		Request[dto.EquipmentCancel]("EquipmentCancel"),
		Request[dto.EquipmentClaimRequest]("EquipmentClaimRequest"),
		Request[dto.EquipmentLease]("EquipmentLease"),
		Request[dto.EquipmentCompletion]("EquipmentCompletion"),
		Response[dto.EquipmentAccepted]("EquipmentAccepted"),
		Response[dto.EquipmentDelivery]("EquipmentDelivery"),
		Response[dto.EquipmentStart]("EquipmentStart"),
		Response[dto.EquipmentRenewal]("EquipmentRenewal"),
		Request[dto.EquipmentInventory]("EquipmentInventory"),
		Request[dto.EquipmentWaitRequest]("EquipmentWaitRequest"),
		Request[dto.EquipmentDeviceDecision]("EquipmentDeviceDecision"),
		Response[dto.EquipmentDevice]("EquipmentDevice"),
		Response[[]dto.EquipmentDevice]("EquipmentDeviceList"),
		Response[[]dto.EquipmentWorkplace]("EquipmentWorkplaceList"),
		Response[dto.EquipmentWorkplace]("EquipmentWorkplace"),
		Response[dto.EquipmentUser]("EquipmentUser"),
		Response[[]dto.EquipmentUser]("EquipmentUserList"),
		Request[dto.EquipmentWorkplaceRequest]("EquipmentWorkplaceRequest"),
		Request[dto.EquipmentWorkplaceUpdate]("EquipmentWorkplaceUpdate"),
		Response[dto.EquipmentPairingCode]("EquipmentPairingCode"),
		Request[dto.EquipmentApproval]("EquipmentApproval"),
		Response[dto.EquipmentMarkingDiagnostic]("EquipmentMarkingDiagnostic"),
		Response[dto.EquipmentJobList]("EquipmentJobList"),
		Response[dto.EquipmentJob]("EquipmentJob"),
		Request[dto.EquipmentPairRequest]("EquipmentPairRequest"),
		Response[dto.EquipmentEnrollment]("EquipmentEnrollment"),
		Request[dto.EquipmentSessionRequest]("EquipmentSessionRequest"),
		Response[dto.EquipmentSession]("EquipmentSession"),
		Request[dto.EquipmentRotation]("EquipmentRotation"),
	}
}

func equipmentRoutes() []RouteContract {
	return []RouteContract{
		{Scope: "api", Method: "POST", Path: "/equipment/devices/:id/check", Request: "EquipmentProbeRequest", Response: "EquipmentAccepted"},
		{Scope: "api", Method: "POST", Path: "/equipment/jobs/:id/cancel", Request: "EquipmentCancel"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/claim", Request: "EquipmentClaimRequest", Response: "EquipmentDelivery"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/attempts/:id/start", Request: "EquipmentLease", Response: "EquipmentStart"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/attempts/:id/renew", Request: "EquipmentLease", Response: "EquipmentRenewal"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/attempts/:id/result", Request: "EquipmentCompletion"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/inventory", Request: "EquipmentInventory"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/wait", Request: "EquipmentWaitRequest"},
		{Scope: "api", Method: "GET", Path: "/equipment/workplaces/:id/devices", Response: "EquipmentDeviceList"},
		{Scope: "api", Method: "POST", Path: "/equipment/devices/:id/approve", Request: "EquipmentDeviceDecision"},
		{Scope: "api", Method: "POST", Path: "/equipment/devices/:id/disable", Request: "EquipmentDeviceDecision"},
		{Scope: "api", Method: "GET", Path: "/equipment/workplaces", Response: "EquipmentWorkplaceList"},
		{Scope: "api", Method: "GET", Path: "/equipment/workplaces/:id", Response: "EquipmentWorkplace"},
		{Scope: "api", Method: "GET", Path: "/equipment/users", Response: "EquipmentUserList"},
		{Scope: "api", Method: "POST", Path: "/equipment/workplaces", Request: "EquipmentWorkplaceRequest", Response: "EquipmentWorkplace"},
		{Scope: "api", Method: "PUT", Path: "/equipment/workplaces/:id", Request: "EquipmentWorkplaceUpdate", Response: "EquipmentWorkplace"},
		{Scope: "api", Method: "POST", Path: "/equipment/workplaces/:id/pairings", Response: "EquipmentPairingCode"},
		{Scope: "api", Method: "POST", Path: "/equipment/pairings/:id/approve", Request: "EquipmentApproval"},
		{Scope: "api", Method: "POST", Path: "/equipment/agents/:id/revoke"},
		{Scope: "api", Method: "GET", Path: "/equipment/jobs", Response: "EquipmentJobList"},
		{Scope: "api", Method: "GET", Path: "/equipment/jobs/:id", Response: "EquipmentJob"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/pair", Request: "EquipmentPairRequest", Response: "EquipmentEnrollment"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/pairing-status", Response: "EquipmentEnrollment"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/sessions", Request: "EquipmentSessionRequest", Response: "EquipmentSession"},
		{Scope: "api", Method: "POST", Path: "/equipment-agent/rotate", Request: "EquipmentRotation"},
	}
}
