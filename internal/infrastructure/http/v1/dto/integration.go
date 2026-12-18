package dto

import (
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	"time"
)

type IntegrationAccountFields struct {
	Code                 string                    `json:"code"`
	Name                 string                    `json:"name" binding:"required"`
	Provider             integrations.Provider     `json:"provider" binding:"required"`
	ExternalAccountRef   string                    `json:"externalAccountRef"`
	IsActive             bool                      `json:"isActive"`
	ResetDay             int                       `json:"resetDay"`
	ResetTimezone        string                    `json:"resetTimezone"`
	CredentialsExpiresAt *time.Time                `json:"credentialsExpiresAt"`
	Credentials          *integrations.Credentials `json:"credentials,omitempty"`
}
type CreateIntegrationAccountRequest struct{ IntegrationAccountFields }
type UpdateIntegrationAccountRequest struct {
	IntegrationAccountFields
	Version int `json:"version" binding:"required"`
}

func (f IntegrationAccountFields) Apply(a *integrations.Account) {
	a.Code = f.Code
	a.Name = f.Name
	a.Provider = f.Provider
	a.ExternalAccountRef = f.ExternalAccountRef
	a.IsActive = f.IsActive
	a.ResetDay = f.ResetDay
	a.ResetTimezone = f.ResetTimezone
	a.PendingCredentials = f.Credentials
	a.CredentialsExpiresAt = f.CredentialsExpiresAt
}
func (f *CreateIntegrationAccountRequest) ToEntity() *integrations.Account {
	a := integrations.NewAccount(f.Code, f.Name)
	f.Apply(a)
	return a
}
func (f *UpdateIntegrationAccountRequest) ApplyTo(a *integrations.Account) {
	f.Apply(a)
	a.Version = f.Version
}

// IntegrationAccountResponse lists the account's fields: a flat catalog has
// no parentId or isFolder, so it does not embed the model.
type IntegrationAccountResponse struct {
	ID                    id.ID                 `json:"id"`
	Version               int                   `json:"version"`
	DeletionMark          bool                  `json:"deletionMark"`
	Code                  string                `json:"code"`
	Name                  string                `json:"name"`
	Attributes            entity.Attributes     `json:"attributes,omitempty"`
	Provider              integrations.Provider `json:"provider"`
	ExternalAccountRef    string                `json:"externalAccountRef"`
	IsActive              bool                  `json:"isActive"`
	ResetDay              int                   `json:"resetDay"`
	ResetTimezone         string                `json:"resetTimezone"`
	CredentialsVersion    int                   `json:"credentialsVersion"`
	CredentialsUpdatedAt  *time.Time            `json:"credentialsUpdatedAt,omitempty"`
	CredentialsExpiresAt  *time.Time            `json:"credentialsExpiresAt"`
	ManualPeriodStartedAt *time.Time            `json:"manualPeriodStartedAt"`
	ManualPeriodVersion   int64                 `json:"manualPeriodVersion"`
	HasCredentials        bool                  `json:"hasCredentials"`
}

func FromIntegrationAccount(a *integrations.Account) *IntegrationAccountResponse {
	return &IntegrationAccountResponse{
		ID: a.ID, Version: a.Version, DeletionMark: a.DeletionMark, Code: a.Code, Name: a.Name, Attributes: a.Attributes,
		Provider: a.Provider, ExternalAccountRef: a.ExternalAccountRef, IsActive: a.IsActive, ResetDay: a.ResetDay, ResetTimezone: a.ResetTimezone,
		CredentialsVersion: a.CredentialsVersion, CredentialsUpdatedAt: a.CredentialsUpdatedAt, CredentialsExpiresAt: a.CredentialsExpiresAt,
		ManualPeriodStartedAt: a.ManualPeriodStartedAt, ManualPeriodVersion: a.ManualPeriodVersion, HasCredentials: len(a.CredentialsEnc) > 0,
	}
}

type IntegrationPoolFields struct {
	Code       string                `json:"code"`
	Name       string                `json:"name" binding:"required"`
	Provider   integrations.Provider `json:"provider" binding:"required"`
	IsActive   bool                  `json:"isActive"`
	AccountIDs []id.ID               `json:"accountIds"`
}
type CreateIntegrationPoolRequest struct{ IntegrationPoolFields }
type UpdateIntegrationPoolRequest struct {
	IntegrationPoolFields
	Version int `json:"version" binding:"required"`
}

func (f IntegrationPoolFields) Apply(p *integrations.Pool) {
	p.Code = f.Code
	p.Name = f.Name
	p.Provider = f.Provider
	p.IsActive = f.IsActive
	p.AccountIDs = append([]id.ID{}, f.AccountIDs...)
}
func (f *CreateIntegrationPoolRequest) ToEntity() *integrations.Pool {
	p := integrations.NewPool(f.Code, f.Name)
	f.Apply(p)
	return p
}
func (f *UpdateIntegrationPoolRequest) ApplyTo(p *integrations.Pool) {
	f.Apply(p)
	p.Version = f.Version
}

// IntegrationPoolResponse lists the pool's fields: a flat catalog has no
// parentId or isFolder, so it does not embed the model.
type IntegrationPoolResponse struct {
	ID           id.ID                 `json:"id"`
	Version      int                   `json:"version"`
	DeletionMark bool                  `json:"deletionMark"`
	Code         string                `json:"code"`
	Name         string                `json:"name"`
	Attributes   entity.Attributes     `json:"attributes,omitempty"`
	Provider     integrations.Provider `json:"provider"`
	IsActive     bool                  `json:"isActive"`
	AccountIDs   []id.ID               `json:"accountIds"`
}

func FromIntegrationPool(p *integrations.Pool) *IntegrationPoolResponse {
	return &IntegrationPoolResponse{
		ID: p.ID, Version: p.Version, DeletionMark: p.DeletionMark, Code: p.Code, Name: p.Name, Attributes: p.Attributes,
		Provider: p.Provider, IsActive: p.IsActive, AccountIDs: p.AccountIDs,
	}
}
