// Package agentsession signs short-lived machine sessions with a separate
// purpose-derived key. No user JWT can act as a machine credential.
package agentsession

import (
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
)

const audience = "metapus-equipment-agent-v1"

type Signer struct{ key []byte }

func New(root string) *Signer {
	if root == "" {
		return &Signer{}
	}
	key, err := hkdf.Key(sha256.New, []byte(root), nil, audience, 32)
	if err != nil {
		panic(err)
	}
	return &Signer{key: key}
}

type claims struct {
	jwt.RegisteredClaims
	Tenant     string `json:"tenant"`
	Workplace  id.ID  `json:"workplace"`
	Generation int64  `json:"generation"`
}

var errInvalid = errors.New("invalid equipment session")

func (s *Signer) Sign(session e.Session) (string, error) {
	if s == nil || len(s.key) == 0 {
		return "", errInvalid
	}
	c := claims{RegisteredClaims: jwt.RegisteredClaims{Issuer: audience, Subject: session.AgentID.String(), Audience: jwt.ClaimStrings{audience},
		ID: id.New().String(), ExpiresAt: jwt.NewNumericDate(session.ExpiresAt)}, Tenant: session.Tenant, Workplace: session.WorkplaceID, Generation: session.Generation}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.key)
}

func (s *Signer) Verify(token, tenant string, now time.Time) (e.Session, error) {
	if s == nil || len(s.key) == 0 || tenant == "" || len(token) > 2048 {
		return e.Session{}, errInvalid
	}
	var c claims
	parsed, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(audience), jwt.WithAudience(audience), jwt.WithExpirationRequired(), jwt.WithTimeFunc(func() time.Time { return now }))
	if err != nil || !parsed.Valid || c.Tenant != tenant || c.Generation < 1 || id.IsNil(c.Workplace) {
		return e.Session{}, errInvalid
	}
	agent, err := id.Parse(c.Subject)
	if err != nil || id.IsNil(agent) {
		return e.Session{}, errInvalid
	}
	return e.Session{Tenant: tenant, AgentID: agent, WorkplaceID: c.Workplace, Generation: c.Generation, ExpiresAt: c.ExpiresAt.UTC()}, nil
}
