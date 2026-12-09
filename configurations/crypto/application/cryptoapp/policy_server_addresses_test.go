package cryptoapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

type addressList []WithdrawalAddress

func (l addressList) WithdrawalAddressesAfter(_ context.Context, after WithdrawalAddressCursor, limit int) ([]WithdrawalAddress, error) {
	var out []WithdrawalAddress
	for _, a := range l {
		if a.CreatedAt.After(after.CreatedAt) || (a.CreatedAt.Equal(after.CreatedAt) && a.ID.String() > after.ID.String()) {
			out = append(out, a)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

type addressRecorder struct {
	PolicyServer
	got      []PolicyServerAddress
	frozenAt int
}

func (r *addressRecorder) ProposeAddress(_ context.Context, address PolicyServerAddress) error {
	if r.frozenAt > 0 && len(r.got) == r.frozenAt {
		return ErrPolicyServerFrozen
	}
	r.got = append(r.got, address)
	return nil
}

// Every address reaches the policy server once per start, in order; after
// a freeze the sync resumes from the address that failed.
func TestPolicyServerAddressSyncResumesAfterFailure(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var list addressList
	for i := range policyServerAddressBatch + 5 {
		list = append(list, WithdrawalAddress{ID: id.New(), MerchantID: id.New(), NetworkCode: "TRON-NILE",
			Address: "T" + id.New().String(), CreatedAt: start.Add(time.Duration(i) * time.Second)})
	}
	server := &addressRecorder{frozenAt: 3}
	sync, err := NewPolicyServerAddressSync(list, server, "tenant")
	require.NoError(t, err)

	sent, err := sync.Sync(t.Context())
	require.True(t, errors.Is(err, ErrPolicyServerFrozen), "%v", err)
	require.Equal(t, 3, sent)

	server.frozenAt = 0
	sent, err = sync.Sync(t.Context())
	require.NoError(t, err)
	require.Equal(t, len(list)-3, sent, "resumes at the failed address and crosses batch boundaries")
	require.Len(t, server.got, len(list))
	require.Equal(t, list[3].Address, server.got[3].Address)
	require.Equal(t, "tenant", server.got[0].TenantID)

	sent, err = sync.Sync(t.Context())
	require.NoError(t, err)
	require.Zero(t, sent, "nothing new, nothing sent")
}
