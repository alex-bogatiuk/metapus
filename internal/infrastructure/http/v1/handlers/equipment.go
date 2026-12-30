package handlers

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/equipmentapp"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

type Equipment struct{ Service *equipmentapp.Service }

func equipmentID(c *gin.Context, raw string) (id.ID, bool) {
	uid, err := id.Parse(raw)
	if err != nil || id.IsNil(uid) {
		abortWith(c, apperror.NewValidation("Проверьте идентификатор"))
		return id.Nil(), false
	}
	return uid, true
}

// Do not attach parser errors or credential material to Gin, traces or audit.
func equipmentBody(c *gin.Context, target any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	if err != nil || json.UnmarshalStrict(data, target) != nil {
		abortWith(c, apperror.NewValidation("Проверьте формат запроса оборудования"))
		return false
	}
	return true
}

func equipmentReply(c *gin.Context, status int, body any, err error) {
	if err != nil {
		abortWith(c, err)
		return
	}
	if status == http.StatusNoContent {
		c.Status(status)
		return
	}
	c.JSON(status, body)
}

func enrollment(pair, agent id.ID, status string) dto.EquipmentEnrollment {
	return dto.EquipmentEnrollment{PairingID: pair, AgentID: agent, Status: status, CheckID: strings.ToUpper(id.Compact(agent)[22:])}
}

func workplace(p e.Place) dto.EquipmentWorkplace {
	out := dto.EquipmentWorkplace{ID: p.ID, OrganizationID: p.OrganizationID, Code: p.Code, Name: p.Name, Enabled: p.Enabled, Version: p.Version}
	if !p.Contact.LastSeen.IsZero() {
		out.AgentVersion = p.Contact.Version
		out.LastSeen = &p.Contact.LastSeen
		out.Online = p.Online
	}
	if p.Users != nil {
		out.UserIDs = &p.Users
	}
	if !id.IsNil(p.ActiveAgent) {
		out.AgentID = &p.ActiveAgent
	}
	if !id.IsNil(p.PendingAgent) {
		pending := enrollment(p.PendingPairing, p.PendingAgent, "pending")
		out.Pending = &pending
	}
	return out
}

func (h Equipment) Places(c *gin.Context) {
	var uid id.ID
	if raw := c.Param("id"); raw != "" {
		var ok bool
		if uid, ok = equipmentID(c, raw); !ok {
			return
		}
	}
	places, err := h.Service.Places(c.Request.Context(), uid)
	if err != nil {
		abortWith(c, err)
		return
	}
	if !id.IsNil(uid) {
		c.JSON(http.StatusOK, workplace(places[0]))
		return
	}
	out := make([]dto.EquipmentWorkplace, 0, len(places))
	for _, p := range places {
		out = append(out, workplace(p))
	}
	c.JSON(http.StatusOK, out)
}

func (h Equipment) Save(c *gin.Context) {
	var input dto.EquipmentWorkplaceRequest
	var p e.Place
	status := http.StatusCreated
	if c.Request.Method == http.MethodPut {
		uid, ok := equipmentID(c, c.Param("id"))
		if !ok {
			return
		}
		var req dto.EquipmentWorkplaceUpdate
		if !equipmentBody(c, &req) {
			return
		}
		if req.Enabled == nil || req.Version <= 0 {
			abortWith(c, apperror.NewValidation("Укажите состояние и версию"))
			return
		}
		input = req.EquipmentWorkplaceRequest
		p.ID, p.Version, p.Enabled = uid, req.Version, *req.Enabled
		status = http.StatusOK
	} else if !equipmentBody(c, &input) {
		return
	}
	p.OrganizationID, p.Code, p.Name, p.Users = input.OrganizationID, input.Code, input.Name, input.UserIDs
	saved, err := h.Service.Save(c.Request.Context(), p)
	equipmentReply(c, status, workplace(saved), err)
}

func (h Equipment) Issue(c *gin.Context) {
	uid, ok := equipmentID(c, c.Param("id"))
	if !ok {
		return
	}
	p, code, err := h.Service.Issue(c.Request.Context(), uid)
	equipmentReply(c, http.StatusCreated, dto.EquipmentPairingCode{PairingID: p.ID, Code: code, ExpiresAt: p.ExpiresAt}, err)
}

func (h Equipment) Approve(c *gin.Context) {
	uid, ok := equipmentID(c, c.Param("id"))
	var req dto.EquipmentApproval
	if !ok || !equipmentBody(c, &req) {
		return
	}
	equipmentReply(c, http.StatusNoContent, nil, h.Service.Approve(c.Request.Context(), uid, req.AgentID))
}

func (h Equipment) Revoke(c *gin.Context) {
	uid, ok := equipmentID(c, c.Param("id"))
	if ok {
		equipmentReply(c, http.StatusNoContent, nil, h.Service.Revoke(c.Request.Context(), uid))
	}
}

func (h Equipment) Users(c *gin.Context) {
	var ids []id.ID
	if raw := strings.TrimSpace(c.Query("ids")); raw != "" {
		parts := strings.Split(raw, ",")
		ids = make([]id.ID, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			uid, ok := equipmentID(c, part)
			if !ok {
				return
			}
			ids = append(ids, uid)
		}
	}
	users, err := h.Service.Users(c.Request.Context(), c.Query("search"), ids)
	out := make([]dto.EquipmentUser, 0, len(users))
	for _, u := range users {
		out = append(out, dto.EquipmentUser{ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, Active: u.Active})
	}
	equipmentReply(c, http.StatusOK, out, err)
}

func diagnostic(s e.State) dto.EquipmentJob {
	return dto.EquipmentJob{
		ID:              s.ID,
		WorkplaceID:     s.WorkplaceID,
		Operation:       s.Operation,
		Status:          string(s.Status),
		CancelRequested: s.CancelRequested,
		CreatedAt:       s.CreatedAt,
		Version:         s.Version,
	}
}

func (h Equipment) Jobs(c *gin.Context) {
	if raw := c.Param("id"); raw != "" {
		uid, ok := equipmentID(c, raw)
		if !ok {
			return
		}
		state, err := h.Service.Diagnostic(c.Request.Context(), uid)
		out := diagnostic(state.State)
		out.ResultCode, out.DeviceState = state.Code, state.DeviceState
		if m := state.Marking; m != nil {
			out.Marking = &dto.EquipmentMarkingDiagnostic{Source: m.Source, Reference: m.Reference, CheckedAt: m.CheckedAt, Decision: m.Decision}
		}
		equipmentReply(c, http.StatusOK, out, err)
		return
	}
	place, ok := equipmentID(c, c.Query("workplaceId"))
	if !ok {
		return
	}
	var after id.ID
	if raw := c.Query("after"); raw != "" {
		if after, ok = equipmentID(c, raw); !ok {
			return
		}
	}
	states, err := h.Service.Diagnostics(c.Request.Context(), place, after)
	if err != nil {
		abortWith(c, err)
		return
	}
	out := dto.EquipmentJobList{Items: make([]dto.EquipmentJob, 0, len(states))}
	if len(states) > 50 {
		out.NextCursor = &states[49].ID
		states = states[:50]
	}
	for _, state := range states {
		out.Items = append(out.Items, diagnostic(state))
	}
	c.JSON(http.StatusOK, out)
}

func credential(c *gin.Context) (id.ID, string, bool) {
	_, value, _ := strings.Cut(c.GetHeader("Authorization"), " ")
	raw, secret, ok := strings.Cut(value, ".")
	uid, err := id.Parse(raw)
	if !ok || err != nil || id.IsNil(uid) || len(secret) != 43 {
		abortWith(c, apperror.NewUnauthorized("Удостоверение агента недействительно"))
		return id.Nil(), "", false
	}
	return uid, secret, true
}

func (h Equipment) Pair(c *gin.Context) {
	uid, code, ok := credential(c)
	var req dto.EquipmentPairRequest
	if !ok || !equipmentBody(c, &req) {
		return
	}
	p, err := h.Service.Pair(c.Request.Context(), uid, code, req.SecretDigest)
	equipmentReply(c, http.StatusCreated, enrollment(p.ID, p.AgentID, p.Status), err)
}

func (h Equipment) Status(c *gin.Context) {
	uid, secret, ok := credential(c)
	if !ok {
		return
	}
	p, err := h.Service.Status(c.Request.Context(), uid, secret)
	equipmentReply(c, http.StatusOK, enrollment(p.ID, p.AgentID, p.Status), err)
}

func (h Equipment) Session(c *gin.Context) {
	uid, secret, ok := credential(c)
	var req dto.EquipmentSessionRequest
	if !ok || !equipmentBody(c, &req) {
		return
	}
	session, token, err := h.Service.Session(c.Request.Context(), uid, secret, req.ProtocolVersion)
	equipmentReply(c, http.StatusOK, dto.EquipmentSession{Token: token, WorkplaceID: session.WorkplaceID, Generation: session.Generation, ExpiresAt: session.ExpiresAt}, err)
}

func (h Equipment) Rotate(c *gin.Context) {
	var req dto.EquipmentRotation
	if !equipmentBody(c, &req) {
		return
	}
	_, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
	equipmentReply(c, http.StatusNoContent, nil, h.Service.Rotate(c.Request.Context(), token, req.CurrentSecret, req.NextSecretDigest))
}

func (h Equipment) Wait(c *gin.Context) {
	var req dto.EquipmentWaitRequest
	if !equipmentBody(c, &req) {
		return
	}
	_, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
	err := h.Service.Wait(c.Request.Context(), c.GetHeader("X-Tenant-ID"), token, req.AgentVersion)
	switch err {
	case equipmentapp.ErrWork:
		c.Status(http.StatusOK)
		return
	case equipmentapp.ErrStopping:
		c.Status(http.StatusServiceUnavailable)
		return
	}
	equipmentReply(c, http.StatusNoContent, nil, err)
}

func (h Equipment) Inventory(c *gin.Context) {
	var req dto.EquipmentInventory
	if !equipmentBody(c, &req) {
		return
	}
	_, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
	equipmentReply(c, http.StatusNoContent, nil, h.Service.Inventory(c.Request.Context(), token, req))
}

func (h Equipment) Devices(c *gin.Context) {
	place, ok := equipmentID(c, c.Param("id"))
	if !ok {
		return
	}
	devices, err := h.Service.Devices(c.Request.Context(), place)
	out := make([]dto.EquipmentDevice, 0, len(devices))
	for _, d := range devices {
		out = append(out, dto.EquipmentDevice{ID: d.ID, PhysicalKey: d.PhysicalKey, Adapter: d.Adapter, Version: d.SettingsVersion, Capabilities: d.Capabilities, State: string(d.State)})
	}
	equipmentReply(c, http.StatusOK, out, err)
}

func (h Equipment) DecideDevice(approve bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, ok := equipmentID(c, c.Param("id"))
		var req dto.EquipmentDeviceDecision
		if !ok || !equipmentBody(c, &req) {
			return
		}
		equipmentReply(c, http.StatusNoContent, nil, h.Service.DecideDevice(c.Request.Context(), req.WorkplaceID, uid, req.Version, approve))
	}
}

func (h Equipment) Check(c *gin.Context) {
	device, ok := equipmentID(c, c.Param("id"))
	var req dto.EquipmentProbeRequest
	if !ok || !equipmentBody(c, &req) {
		return
	}
	if len(c.Request.Header.Values("Idempotency-Key")) != 1 {
		abortWith(c, apperror.NewValidation("Нужен один Idempotency-Key"))
		return
	}
	var job id.ID
	var err error
	if req.Marking != nil {
		job, err = h.Service.CheckMarking(c.Request.Context(), req.WorkplaceID, device, req.BindingVersion, req.SettingsVersion, c.GetHeader("Idempotency-Key"), *req.Marking)
	} else {
		job, err = h.Service.Check(c.Request.Context(), req.WorkplaceID, device, req.BindingVersion, req.SettingsVersion, c.GetHeader("Idempotency-Key"))
	}
	equipmentReply(c, http.StatusAccepted, dto.EquipmentAccepted{JobID: job}, err)
}

func (h Equipment) Cancel(c *gin.Context) {
	job, ok := equipmentID(c, c.Param("id"))
	var req dto.EquipmentCancel
	if !ok || !equipmentBody(c, &req) {
		return
	}
	equipmentReply(c, http.StatusNoContent, nil, h.Service.Cancel(c.Request.Context(), job, req.Version))
}

func agentToken(c *gin.Context) string {
	_, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
	return token
}

func (h Equipment) Claim(c *gin.Context) {
	var req dto.EquipmentClaimRequest
	if !equipmentBody(c, &req) {
		return
	}
	d, err := h.Service.Claim(c.Request.Context(), agentToken(c), req.Busy)
	if d == nil {
		equipmentReply(c, http.StatusNoContent, nil, err)
		return
	}
	equipmentReply(c, http.StatusOK, d, err)
}

func matchAttempt(c *gin.Context, l dto.EquipmentLease) bool {
	if id.IsNil(l.AttemptID) || c.Param("id") != l.AttemptID.String() {
		abortWith(c, apperror.NewValidation("Проверьте номер попытки"))
		return false
	}
	return true
}
func (h Equipment) Start(c *gin.Context) {
	var l dto.EquipmentLease
	if !equipmentBody(c, &l) || !matchAttempt(c, l) {
		return
	}
	out, err := h.Service.Start(c.Request.Context(), agentToken(c), l)
	equipmentReply(c, http.StatusOK, out, err)
}
func (h Equipment) Renew(c *gin.Context) {
	var l dto.EquipmentLease
	if !equipmentBody(c, &l) || !matchAttempt(c, l) {
		return
	}
	out, err := h.Service.Renew(c.Request.Context(), agentToken(c), l)
	equipmentReply(c, http.StatusOK, out, err)
}
func (h Equipment) Complete(c *gin.Context) {
	var in dto.EquipmentCompletion
	if !equipmentBody(c, &in) || !matchAttempt(c, in.Lease) {
		return
	}
	equipmentReply(c, http.StatusNoContent, nil, h.Service.Complete(c.Request.Context(), agentToken(c), in))
}
