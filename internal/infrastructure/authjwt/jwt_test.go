package authjwt

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
)

func TestJWTServiceRejectsDifferentHMACAlgorithm(t *testing.T) {
	t.Parallel()
	const secret = "test-secret-at-least-32-bytes-long"
	service := NewJWTService(DefaultJWTConfig(secret))
	claims := wireClaims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer:    "metapus",
		Subject:   "user-1",
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	}}
	token := jwt.NewWithClaims(jwt.SigningMethodHS384, claims)
	raw, err := token.SignedString([]byte(secret))
	require.NoError(t, err)

	_, err = service.ParseClaims(raw)
	require.ErrorContains(t, err, "unexpected signing method")
}

func TestAccessTokenRoundTripPreservesIdentityAndRevocationClaims(t *testing.T) {
	service := NewJWTService(DefaultJWTConfig("test-secret-at-least-32-bytes-long"))
	scopes := appctx.AccessScopes{"merchant": {"merchant-1": 2}}
	token, expires, err := service.GenerateAccessToken("user-1", "tenant-a", "session-1", "u@example.test", 7, 11, []string{"owner"}, true, scopes)
	require.NoError(t, err)
	require.True(t, expires.After(time.Now()))
	require.Less(t, len(token), 1024, "access token must stay compact without embedded permissions")

	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	require.NotContains(t, string(payload), `"perms"`)

	claims, err := service.ParseClaims(token)
	require.NoError(t, err)
	require.Equal(t, &auth.Claims{UserID: "user-1", TenantID: "tenant-a", SessionID: "session-1", Email: "u@example.test", UserAuthVersion: 7, PolicyVersion: 11, Roles: []string{"owner"}, IsAdmin: true, AccessScopes: scopes, FormatVersion: auth.ClaimsFormatVersion}, claims)
	other := NewJWTService(JWTConfig{Secret: service.config.Secret, Issuer: "different"})
	_, err = other.ParseClaims(token)
	require.Error(t, err)
}
