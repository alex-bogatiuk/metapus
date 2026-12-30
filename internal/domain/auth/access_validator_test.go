package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestAuthStateCacheInvalidationScopes(t *testing.T) {
	for _, scope := range []string{"session", "user", "policy"} {
		t.Run(scope, func(t *testing.T) {
			c := NewAuthStateCache(time.Minute, 10)
			user, other, session, secondSession := id.New(), id.New(), id.New(), id.New()
			type key struct {
				tenant        string
				user, session id.ID
			}
			keys := []key{{"a", user, session}, {"a", user, secondSession}, {"a", other, id.New()}, {"b", user, session}}
			calls := make(map[key]int)
			get := func(k key) {
				_, err := c.Get(context.Background(), k.tenant, k.user, k.session, func(context.Context) (*AuthSessionState, error) {
					calls[k]++
					return &AuthSessionState{UserID: k.user, SessionID: k.session}, nil
				})
				require.NoError(t, err)
			}
			for _, k := range keys {
				get(k)
			}
			switch scope {
			case "session":
				c.InvalidateSession("a", session)
			case "user":
				c.InvalidateUser("a", user)
			case "policy":
				c.InvalidatePolicy("a")
			}
			for _, k := range keys {
				get(k)
			}
			require.Equal(t, 2, calls[keys[0]])
			require.Equal(t, 1, calls[keys[3]], "other tenant must stay cached")
			if scope == "session" {
				require.Equal(t, 1, calls[keys[1]])
			} else {
				require.Equal(t, 2, calls[keys[1]])
			}
			if scope == "policy" {
				require.Equal(t, 2, calls[keys[2]])
			} else {
				require.Equal(t, 1, calls[keys[2]])
			}
		})
	}
}

type verifiedClaimsStub struct{ claims Claims }

func (s verifiedClaimsStub) ParseClaims(string) (*Claims, error) { return &s.claims, nil }

type unavailableSessionStore struct {
	AuthStateRepository
	err error
}

func (s unavailableSessionStore) GetSessionState(context.Context, id.ID, id.ID) (*AuthSessionState, error) {
	return nil, s.err
}

type permissionLoaderStub struct {
	perms []string
	err   error
	calls int
}

func (s *permissionLoaderStub) LoadPermissions(context.Context, id.ID) ([]string, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.perms, nil
}

func TestAuthStateCachePermissionsInvalidationScopes(t *testing.T) {
	for _, scope := range []string{"session", "user", "policy"} {
		t.Run(scope, func(t *testing.T) {
			c := NewAuthStateCache(time.Minute, 10)
			user, other, session := id.New(), id.New(), id.New()
			type key struct {
				tenant string
				user   id.ID
			}
			keys := []key{{"a", user}, {"a", other}, {"b", user}}
			calls := make(map[key]int)
			get := func(k key) {
				perms, err := c.GetPermissions(context.Background(), k.tenant, k.user, 1, 1, func(context.Context) ([]string, error) {
					calls[k]++
					return []string{"catalog:item:read"}, nil
				})
				require.NoError(t, err)
				require.Equal(t, []string{"catalog:item:read"}, perms)
			}
			for _, k := range keys {
				get(k)
			}
			switch scope {
			case "session":
				c.InvalidateSession("a", session)
			case "user":
				c.InvalidateUser("a", user)
			case "policy":
				c.InvalidatePolicy("a")
			}
			for _, k := range keys {
				get(k)
			}
			require.Equal(t, 1, calls[keys[2]], "other tenant must stay cached")
			switch scope {
			case "session":
				require.Equal(t, 1, calls[keys[0]], "session refresh must keep user permissions cached")
				require.Equal(t, 1, calls[keys[1]])
			case "user":
				require.Equal(t, 2, calls[keys[0]])
				require.Equal(t, 1, calls[keys[1]])
			case "policy":
				require.Equal(t, 2, calls[keys[0]])
				require.Equal(t, 2, calls[keys[1]])
			}
		})
	}
}

func TestSessionLookupFailureKeepsTechnicalCategory(t *testing.T) {
	claims := verifiedClaimsStub{Claims{UserID: id.New().String(), SessionID: id.New().String(), TenantID: "tenant-a"}}
	perms := &permissionLoaderStub{perms: []string{"catalog:item:read"}}
	for _, tt := range []struct {
		err  error
		code string
	}{
		{errors.New("connection lost"), apperror.CodeInternal},
		{apperror.NewNotFound("session", "id"), apperror.CodeUnauthorized},
		{apperror.NewUnauthorized("invalid authority"), apperror.CodeUnauthorized},
	} {
		validator := NewAccessTokenValidator(claims, unavailableSessionStore{err: tt.err}, perms, nil)
		_, err := validator.ValidateToken(t.Context(), "verified-token")
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, tt.code, appErr.Code)
	}
	require.Zero(t, perms.calls)
}

func TestAuthStateCacheRejectsMismatchedIdentity(t *testing.T) {
	c := NewAuthStateCache(time.Minute, 10)
	user, session := id.New(), id.New()
	_, err := c.Get(context.Background(), "tenant", user, session, func(context.Context) (*AuthSessionState, error) {
		return &AuthSessionState{UserID: id.New(), SessionID: session}, nil
	})
	require.Error(t, err)
}

type activeSessionStore struct {
	AuthStateRepository
	state AuthSessionState
}

func (s activeSessionStore) GetSessionState(context.Context, id.ID, id.ID) (*AuthSessionState, error) {
	state := s.state
	return &state, nil
}

func TestValidateTokenRequiresCurrentClaimsFormat(t *testing.T) {
	userID, sessionID := id.New(), id.New()
	store := activeSessionStore{state: AuthSessionState{
		UserID: userID, SessionID: sessionID, UserAuthVersion: 3, PolicyVersion: 5,
		UserActive: true, ExpiresAt: time.Now().Add(time.Hour),
	}}
	base := Claims{UserID: userID.String(), SessionID: sessionID.String(), TenantID: "tenant-a", UserAuthVersion: 3, PolicyVersion: 5}

	for _, legacyVersion := range []int{0, ClaimsFormatVersion - 1} {
		legacy := base
		legacy.FormatVersion = legacyVersion
		perms := &permissionLoaderStub{perms: []string{"catalog:item:read"}}
		_, err := NewAccessTokenValidator(verifiedClaimsStub{legacy}, store, perms, nil).ValidateToken(t.Context(), "legacy-token")
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, apperror.CodeTokenStale, appErr.Code)
		require.Zero(t, perms.calls, "stale format must fail before loading permissions")
	}

	current := base
	current.FormatVersion = ClaimsFormatVersion
	current.AccessScopes = appctx.AccessScopes{"merchant": {"m-1": 2}}
	perms := &permissionLoaderStub{perms: []string{"catalog:item:read", "document:goods_receipt:post"}}
	user, err := NewAccessTokenValidator(verifiedClaimsStub{current}, store, perms, nil).ValidateToken(t.Context(), "current-token")
	require.NoError(t, err)
	require.Equal(t, current.AccessScopes, user.AccessScopes)
	require.Equal(t, perms.perms, user.Permissions)
}

func TestValidateTokenHydratesCachedPermissionsAndFailsClosed(t *testing.T) {
	userID, sessionA, sessionB := id.New(), id.New(), id.New()
	cache := NewAuthStateCache(time.Minute, 10)
	perms := &permissionLoaderStub{perms: []string{"catalog:item:read", "document:customer_order:read"}}

	validate := func(sessionID id.ID) (*appctx.UserContext, error) {
		store := activeSessionStore{state: AuthSessionState{
			UserID: userID, SessionID: sessionID, UserAuthVersion: 3, PolicyVersion: 5,
			UserActive: true, ExpiresAt: time.Now().Add(time.Hour),
		}}
		claims := verifiedClaimsStub{Claims{
			UserID: userID.String(), SessionID: sessionID.String(), TenantID: "tenant-a",
			UserAuthVersion: 3, PolicyVersion: 5, FormatVersion: ClaimsFormatVersion,
		}}
		return NewAccessTokenValidator(claims, store, perms, cache).ValidateToken(t.Context(), "token")
	}

	first, err := validate(sessionA)
	require.NoError(t, err)
	require.Equal(t, []string{"catalog:item:read", "document:customer_order:read"}, first.Permissions)
	require.Equal(t, 1, perms.calls)

	// Mutating the returned slice must not corrupt the cached permissions.
	first.Permissions[0] = "tampered:perm"

	// A second session for the same user reuses the cached permissions for (uv, pv).
	second, err := validate(sessionB)
	require.NoError(t, err)
	require.Equal(t, []string{"catalog:item:read", "document:customer_order:read"}, second.Permissions)
	require.Equal(t, 1, perms.calls)

	// Storage errors must fail closed and never be cached.
	cache.InvalidateUser("tenant-a", userID)
	perms.err = errors.New("db unavailable")
	_, err = validate(sessionA)
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodeInternal, appErr.Code)

	perms.err = nil
	recovered, err := validate(sessionA)
	require.NoError(t, err)
	require.Equal(t, []string{"catalog:item:read", "document:customer_order:read"}, recovered.Permissions)
}

func TestValidateTokenRequiresPermissionLoader(t *testing.T) {
	claims := verifiedClaimsStub{Claims{UserID: id.New().String(), SessionID: id.New().String(), TenantID: "tenant-a"}}
	_, err := NewAccessTokenValidator(claims, activeSessionStore{}, nil, nil).ValidateToken(t.Context(), "token")
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok)
	require.Equal(t, apperror.CodeInternal, appErr.Code)
}
