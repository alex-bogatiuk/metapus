// Package messaging exposes platform email delivery over configured automation
// email accounts (sys_automation_accounts) to configurations.
package messaging

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/messaging"
)

type (
	// EmailAccount is a safe summary of a platform email automation account.
	EmailAccount = core.EmailAccount
	// SendOutcome classifies physical delivery certainty.
	SendOutcome = core.SendOutcome
	// SendResult describes the safe result of an outbound email attempt.
	SendResult = core.SendResult
)

const (
	OutcomeSent               = core.OutcomeSent
	OutcomeFailedBeforeSend   = core.OutcomeFailedBeforeSend
	OutcomeUnknown            = core.OutcomeUnknown
	OutcomeAccountUnavailable = core.OutcomeAccountUnavailable
)

// ListEmailAccounts returns all non-deleted email automation accounts of the tenant.
func ListEmailAccounts(ctx context.Context) ([]EmailAccount, error) {
	return core.ListEmailAccounts(ctx)
}

// GetEmailAccount returns one non-deleted email automation account.
func GetEmailAccount(ctx context.Context, accountID id.ID) (*EmailAccount, error) {
	return core.GetEmailAccount(ctx, accountID)
}

// SendEmail sends a plain-text UTF-8 email using a platform email account
// strictly outside any open database transaction.
func SendEmail(ctx context.Context, accountID id.ID, to, subject, body string) (SendResult, error) {
	return core.SendEmail(ctx, accountID, to, subject, body)
}
