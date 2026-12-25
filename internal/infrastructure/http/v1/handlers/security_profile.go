package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

// SecurityProfileHandler handles CRUD operations for security profiles.
type SecurityProfileHandler struct {
	BaseHandler
	repo    security_profile.Repository
	service *security_profile.Service
}

// NewSecurityProfileHandler creates a new SecurityProfileHandler: repo reads
// profiles, service changes them.
func NewSecurityProfileHandler(repo security_profile.Repository, service *security_profile.Service) *SecurityProfileHandler {
	return &SecurityProfileHandler{repo: repo, service: service}
}

// List returns all security profiles.
// GET /api/v1/security/profiles
func (h *SecurityProfileHandler) List(c *gin.Context) {
	profiles, err := h.repo.List(c.Request.Context())
	if err != nil {
		h.Error(c, err)
		return
	}

	items := dto.FromSecurityProfiles(profiles)
	c.JSON(http.StatusOK, dto.SecurityProfileListResponse{Items: items})
}

// Get retrieves a single security profile by ID.
// GET /api/v1/security/profiles/:profileId
func (h *SecurityProfileHandler) Get(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	profile, err := h.repo.GetByID(c.Request.Context(), profileID)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.FromSecurityProfile(profile))
}

// Create creates a new security profile.
// POST /api/v1/security/profiles
func (h *SecurityProfileHandler) Create(c *gin.Context) {
	var req dto.CreateSecurityProfileRequest
	if !h.BindJSON(c, &req) {
		return
	}

	created, err := h.service.Create(c.Request.Context(), req.ToDomain())
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusCreated, dto.FromSecurityProfile(created))
}

// Copy creates a security profile with every restriction of another one.
// POST /api/v1/security/profiles/:profileId/copy
func (h *SecurityProfileHandler) Copy(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	var req dto.CopySecurityProfileRequest
	if !h.BindJSON(c, &req) {
		return
	}

	created, err := h.service.Copy(c.Request.Context(), profileID, req.Code, req.Name)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusCreated, dto.FromSecurityProfile(created))
}

// Update modifies an existing security profile.
// PUT /api/v1/security/profiles/:profileId
func (h *SecurityProfileHandler) Update(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	var req dto.UpdateSecurityProfileRequest
	if !h.BindJSON(c, &req) {
		return
	}

	updated, err := h.service.Update(c.Request.Context(), profileID, req.ApplyTo)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.FromSecurityProfile(updated))
}

// Delete removes a security profile.
// DELETE /api/v1/security/profiles/:profileId
func (h *SecurityProfileHandler) Delete(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	if err := h.service.Delete(c.Request.Context(), profileID); err != nil {
		h.Error(c, err)
		return
	}

	h.Success(c, "profile deleted")
}

// ListProfileUsers returns users assigned to a security profile.
// GET /api/v1/security/profiles/:profileId/users
func (h *SecurityProfileHandler) ListProfileUsers(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	repo, ok := h.repo.(interface {
		ListUsersByProfileID(ctx context.Context, profileID id.ID) ([]security_profile.ProfileUser, error)
	})
	if !ok {
		h.Error(c, apperror.NewInternal(nil).WithDetail("reason", "repo does not support ListUsersByProfileID"))
		return
	}

	users, err := repo.ListUsersByProfileID(c.Request.Context(), profileID)
	if err != nil {
		h.Error(c, err)
		return
	}

	items := make([]dto.ProfileUserItem, len(users))
	for i, u := range users {
		items[i] = dto.ProfileUserItem{
			ID:       u.ID.String(),
			Email:    u.Email,
			FullName: u.FullName(),
		}
	}

	c.JSON(http.StatusOK, dto.ProfileUserListResponse{Items: items})
}

// AssignUser assigns a user to a security profile.
// POST /api/v1/security/profiles/:profileId/users
func (h *SecurityProfileHandler) AssignUser(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	var req dto.AssignProfileRequest
	if !h.BindJSON(c, &req) {
		return
	}

	userID, err := id.Parse(req.UserID)
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid userId"))
		return
	}

	if err := h.service.AssignUser(c.Request.Context(), userID, profileID); err != nil {
		h.Error(c, err)
		return
	}

	h.Success(c, "user assigned to profile")
}

// RemoveUser removes a user from a security profile.
// DELETE /api/v1/security/profiles/:profileId/users/:userId
func (h *SecurityProfileHandler) RemoveUser(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	userID, err := id.Parse(c.Param("userId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid userId"))
		return
	}

	if err := h.service.RemoveUser(c.Request.Context(), userID, profileID); err != nil {
		h.Error(c, err)
		return
	}

	h.Success(c, "user removed from profile")
}

// GetAuditHistory returns the recorded changes of a security profile with
// their values.
// GET /api/v1/security/profiles/:profileId/audit
func (h *SecurityProfileHandler) GetAuditHistory(c *gin.Context) {
	profileID, err := id.Parse(c.Param("profileId"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid profileId"))
		return
	}

	limit := max(1, min(h.ParseIntQuery(c, "limit", 50), 200))

	changes, err := h.service.History(c.Request.Context(), profileID, limit)
	if err != nil {
		h.Error(c, err)
		return
	}

	items := make([]dto.AuditEntryResponse, len(changes))
	for i, change := range changes {
		items[i] = dto.AuditEntryResponse{
			ID:        change.ID.String(),
			Action:    string(change.Action),
			UserID:    change.UserID,
			UserEmail: change.UserEmail,
			Changes:   change.Changes,
			CreatedAt: change.CreatedAt,
		}
	}

	c.JSON(http.StatusOK, dto.SecurityAuditListResponse{Items: items})
}
