// Package settings provides the domain model for tenant-level system settings.
// Settings are stored as a single row in sys_settings.
// Organization-specific settings (requisites, accounting policy) live in cat_organizations.
package settings

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// Settings represents the tenant-wide system configuration.
// Only system-level settings remain here; org-specific data is in cat_organizations.
type Settings struct {
	// General
	General     GeneralSettings     `json:"general"`
	Performance PerformanceSettings `json:"performance"`

	// PeriodLock is the date up to which documents may not change.
	PeriodLock PeriodLockSettings `json:"periodLock"`

	// Module-scoped
	ExchangeRates ExchangeRatesSettings `json:"exchangeRates"`

	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ── General ──────────────────────────────────────────────────────────────

// GeneralSettings holds tenant-wide general configuration.
type GeneralSettings struct {
	// Timezone is an IANA timezone identifier, e.g. "Asia/Shanghai", "Europe/Moscow".
	// It names the calendar day in reports, list filters, print forms and the
	// period lock, and the period of a report sent by an automation.
	Timezone string `json:"timezone"`
}

// DefaultGeneral returns sensible defaults for general settings.
func DefaultGeneral() GeneralSettings {
	return GeneralSettings{
		Timezone: "UTC",
	}
}

// Validate refuses a timezone that is not an IANA name: its readers would
// silently fall back to UTC. "Local" is the server's own zone, not a tenant's.
func (g GeneralSettings) Validate() error {
	if g.Timezone != "" && g.Timezone != "Local" {
		if _, err := time.LoadLocation(g.Timezone); err == nil {
			return nil
		}
	}
	return apperror.NewValidation("Выберите часовой пояс из списка").WithDetail("timezone", g.Timezone)
}

// ── Performance ─────────────────────────────────────────────────────────

// PerformanceSettings holds processing and parallelism parameters.
type PerformanceSettings struct {
	// BatchConcurrency controls how many documents are processed in parallel
	// during batch operations (post, unpost, deletion mark).
	// Valid range: 1 .. MaxConnsPerTenant/2. Default: 5.
	BatchConcurrency int `json:"batchConcurrency"`
}

// DefaultPerformance returns sensible defaults for performance settings.
func DefaultPerformance() PerformanceSettings {
	return PerformanceSettings{
		BatchConcurrency: 5,
	}
}

// ClampBatchConcurrency ensures the value is within [1, maxPoolHalf].
func ClampBatchConcurrency(value, maxConnsPerTenant int) int {
	maxPoolHalf := max(maxConnsPerTenant/2, 1)
	if value < 1 {
		return 1
	}
	if value > maxPoolHalf {
		return maxPoolHalf
	}
	return value
}

// ExchangeRatesSettings selects one provider; USD and freshness are fixed in v1.
type ExchangeRatesSettings struct {
	SourceID *id.ID `json:"sourceId"`
}
