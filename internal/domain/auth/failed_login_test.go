package auth

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

// A wrong password whose failed attempt cannot be stored must not answer
// "invalid credentials": the guess would be free. Once storage recovers, the
// same request is counted exactly once per attempt and locks the account.
func TestWrongPasswordFailsClosedUntilTheAttemptIsStored(t *testing.T) {
	tests := []struct {
		name string
		give func(context.Context, *Service, *User) error
	}{
		{
			name: "login",
			give: func(ctx context.Context, svc *Service, user *User) error {
				_, err := svc.Login(ctx, Credentials{Email: user.Email, Password: "wrong-password"}, SessionInfo{IPAddress: "127.0.0.1"})
				return err
			},
		},
		{
			name: "step-up",
			give: func(ctx context.Context, svc *Service, user *User) error {
				ctx = appctx.WithUser(ctx, &appctx.UserContext{
					UserID:    user.ID.String(),
					SessionID: id.New().String(),
					TenantID:  "tenant-a",
				})
				_, err := svc.StepUp(ctx, "wrong-password", "000000", "auth.roles.update", SessionInfo{IPAddress: "127.0.0.1"})
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			passwordHash, err := bcrypt.GenerateFromPassword([]byte("correct-password"), bcrypt.MinCost)
			if err != nil {
				t.Fatalf("hash password: %v", err)
			}
			user := NewUser("user@example.com", string(passwordHash))
			user.EmailVerified = true
			repo := newFakeUserRepo(user)
			mfaRepo := newFakeMFARepo()
			svc := newMFATestService(repo, mfaRepo, &fakeAuthStateRepo{})
			enrollTestTOTP(t, svc, mfaRepo, user.ID, testTOTPSecret)
			ctx := tenant.WithTenant(context.Background(), &tenant.Tenant{ID: "tenant-a"})

			repo.failedLoginErr = errors.New("connection reset")
			err = tt.give(ctx, svc, user)
			if code := requireAppError(t, err).Code; code != apperror.CodeInternal {
				t.Fatalf("unstored failed attempt must fail closed with %s, got %s", apperror.CodeInternal, code)
			}
			if user.FailedLoginAttempts != 0 {
				t.Fatalf("a failed write must not count, got %d attempts", user.FailedLoginAttempts)
			}

			repo.failedLoginErr = nil
			maxAttempts := svc.config.MaxLoginAttempts
			for attempt := 1; attempt <= maxAttempts; attempt++ {
				err = tt.give(ctx, svc, user)
				if code := requireAppError(t, err).Code; code != apperror.CodeUnauthorized {
					t.Fatalf("attempt %d: expected %s, got %s", attempt, apperror.CodeUnauthorized, code)
				}
				if user.FailedLoginAttempts != attempt {
					t.Fatalf("attempt %d: expected counter %d, got %d", attempt, attempt, user.FailedLoginAttempts)
				}
			}
			if !user.IsLocked() {
				t.Fatalf("account must lock after %d stored failures", maxAttempts)
			}
		})
	}
}
