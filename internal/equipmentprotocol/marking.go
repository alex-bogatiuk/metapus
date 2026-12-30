package equipmentprotocol

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

const (
	MarkingCheck   = "marking.check"
	MarkingChecked = "marking_checked"
)

// MarkingRequest binds one byte-exact scan and quantity to an immutable
// checkout revision. It is not a request to register a fiscal document.
type MarkingRequest struct {
	Checkout       id.ID  `json:"checkout"`
	Revision       string `json:"revision"`
	Code           string `json:"code"`
	QuantityScaled int64  `json:"quantityScaled"`
	Unit           string `json:"unit"`
}

func (c Claim) Marking() (MarkingRequest, error) {
	var m MarkingRequest
	if c.Operation != MarkingCheck || decode(c.Payload, &m) != nil || id.IsNil(m.Checkout) || !validReference(m.Revision) || len(m.Code) < 1 || len(m.Code) > 256 || m.QuantityScaled <= 0 || !validReference(m.Unit) {
		return MarkingRequest{}, invalid()
	}
	for i := range len(m.Code) {
		if (m.Code[i] < 33 || m.Code[i] > 126) && m.Code[i] != 29 {
			return MarkingRequest{}, invalid()
		}
	}
	return m, nil
}

// Only the bench has a verified wire contract. Its result cannot be
// interpreted as an authorization for a fiscal provider.
type MarkingEvidence struct {
	PhysicalID string    `json:"physicalId"`
	Source     string    `json:"source"`
	Reference  string    `json:"reference"`
	CheckedAt  time.Time `json:"checkedAt"`
	Decision   string    `json:"decision"`
}

func (m MarkingEvidence) valid(physical string) bool {
	return validReference(m.PhysicalID) && m.PhysicalID == physical && validReference(m.Reference) && !m.CheckedAt.IsZero() && m.CheckedAt.Location() == time.UTC && (m.Source == "emulator.online" || m.Source == "emulator.local") && (m.Decision == "allow" || m.Decision == "deny")
}

// Fresh limits bench diagnostics to one short-lived observation. It is
// deliberately independent of any fiscal provider's retention policy.
func (m MarkingEvidence) Fresh(created, now time.Time) bool {
	return m.valid(m.PhysicalID) && !m.CheckedAt.Before(created) && !m.CheckedAt.After(now) && now.Sub(m.CheckedAt) <= time.Minute
}
