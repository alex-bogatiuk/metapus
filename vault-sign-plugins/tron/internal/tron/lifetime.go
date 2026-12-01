package tron

import (
	"fmt"
	"time"
)

// Maximum lifetimes of signed artifacts (P001 I2). A compromised signer
// cannot pre-sign an artifact for later use: it must be issued no later than
// now plus the clock skew, and live no longer than its maximum lifetime.
const (
	ArtifactClockSkew    = 30 * time.Second
	MaxAuthorizationTTL  = 10 * time.Minute
	MaxIntentTTL         = 120 * time.Hour
	MaxRiskAssessmentTTL = 30 * time.Minute
	MaxPolicyDecisionTTL = 30 * time.Minute
	MaxAdminApprovalTTL  = 30 * time.Minute
	MaxRiskApprovalTTL   = 15 * time.Minute
)

func checkLifetime(name string, issuedAt, expiresAt, now time.Time, maxTTL time.Duration) error {
	if issuedAt.IsZero() {
		return fmt.Errorf("%s has no issue time", name)
	}
	if issuedAt.After(now.Add(ArtifactClockSkew)) {
		return fmt.Errorf("%s is issued in the future", name)
	}
	if expiresAt.Sub(issuedAt) > maxTTL {
		return fmt.Errorf("%s lifetime exceeds %s", name, maxTTL)
	}
	return nil
}
