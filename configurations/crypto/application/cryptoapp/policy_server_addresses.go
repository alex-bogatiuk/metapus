package cryptoapp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// WithdrawalAddress is a merchant withdrawal address as the application
// stores it.
type WithdrawalAddress struct {
	ID          id.ID
	MerchantID  id.ID
	NetworkCode string
	Address     string
	CreatedAt   time.Time
}

// WithdrawalAddressCursor orders addresses by creation time and ID.
type WithdrawalAddressCursor struct {
	CreatedAt time.Time
	ID        id.ID
}

// WithdrawalAddressSource lists live withdrawal addresses after a cursor.
type WithdrawalAddressSource interface {
	WithdrawalAddressesAfter(ctx context.Context, after WithdrawalAddressCursor, limit int) ([]WithdrawalAddress, error)
}

const policyServerAddressBatch = 200

// PolicyServerAddressSync reports every merchant withdrawal address to the
// policy server, oldest first. The first pass after a start sends them all:
// the policy server ignores addresses it knows, and during the operator's
// import window it loads the existing ones without the freeze (P001 S7,
// «миграция адресов»). It is not safe for concurrent use.
type PolicyServerAddressSync struct {
	source   WithdrawalAddressSource
	server   PolicyServer
	tenantID string
	cursor   WithdrawalAddressCursor
}

func NewPolicyServerAddressSync(source WithdrawalAddressSource, server PolicyServer, tenantID string) (*PolicyServerAddressSync, error) {
	if source == nil || server == nil || tenantID == "" {
		return nil, fmt.Errorf("policy server address sync needs a source, a client and a tenant")
	}
	return &PolicyServerAddressSync{source: source, server: server, tenantID: tenantID}, nil
}

// Sync sends the addresses after the cursor and returns how many the policy
// server accepted. It stops at the first failure and resumes there next
// time; a freeze is reported as ErrPolicyServerFrozen.
func (s *PolicyServerAddressSync) Sync(ctx context.Context) (int, error) {
	sent := 0
	for {
		batch, err := s.source.WithdrawalAddressesAfter(ctx, s.cursor, policyServerAddressBatch)
		if err != nil {
			return sent, err
		}
		for _, address := range batch {
			err := s.server.ProposeAddress(ctx, PolicyServerAddress{TenantID: s.tenantID, MerchantID: address.MerchantID.String(),
				Network: address.NetworkCode, Address: address.Address})
			if err != nil {
				if errors.Is(err, ErrPolicyServerFrozen) {
					return sent, fmt.Errorf("withdrawal address %s: %w", address.ID, err)
				}
				return sent, fmt.Errorf("report withdrawal address %s: %w", address.ID, err)
			}
			s.cursor = WithdrawalAddressCursor{CreatedAt: address.CreatedAt, ID: address.ID}
			sent++
		}
		if len(batch) < policyServerAddressBatch {
			return sent, nil
		}
	}
}
