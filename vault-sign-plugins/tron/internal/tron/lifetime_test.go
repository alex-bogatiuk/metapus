package tron

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Attack: a compromised signer pre-signs artifacts for later use, either
// issued in the future or with a lifetime beyond the maximum.
func TestArtifactsIssuedInFutureOrOverMaxLifetimeAreRejected(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	keys := newTestSigningKeys(t)
	source, destination := mustGenerateWallet(t), mustGenerateWallet(t)

	signWith := func(auth SigningAuthorization, mutate ...func(*artifactTimes)) error {
		unsigned := makeNativeUnsignedTx(t, source.Address, destination.Address, 1_000_000, now.Add(5*time.Minute))
		bindUnsignedFingerprint(t, &auth, unsigned)
		bundle := attachTestApprovalBundle(t, &auth, keys, now, mutate...)
		_, _, err := SignAuthorizedTransaction(source.PrivateKey, keys.authPub, signTestAuthorization(t, auth, keys.authPriv), bundle,
			keys.approvalPublicKeys(), unsigned, now, auth.VaultKeyID, auth.TenantID)
		return err
	}
	base := makeTestAuthorization(source.Address, destination.Address, 1_000_000, now.Add(10*time.Minute))
	require.NoError(t, signWith(base))

	future := base
	future.IssuedAt = now.Add(time.Minute)
	require.ErrorContains(t, signWith(future), "authorization is issued in the future")
	long := base
	long.IssuedAt = now.Add(-time.Minute)
	require.ErrorContains(t, signWith(long), "authorization lifetime exceeds")
	missing := base
	missing.IssuedAt = time.Time{}
	require.ErrorContains(t, signWith(missing), "authorization has no issue time")

	for _, test := range []struct {
		name   string
		mutate func(*artifactTimes)
		error  string
	}{
		{"intent issued in future", func(a *artifactTimes) { a.Intent[0] = now.Add(31 * time.Second) }, "money movement intent is issued in the future"},
		{"intent over 120h", func(a *artifactTimes) { a.Intent[0] = a.Intent[1].Add(-121 * time.Hour) }, "money movement intent lifetime exceeds"},
		{"intent without issue time", func(a *artifactTimes) { a.Intent[0] = time.Time{} }, "money movement intent has no issue time"},
		{"risk assessment over 30m", func(a *artifactTimes) { a.Risk[0] = now.Add(-16 * time.Minute) }, "risk assessment lifetime exceeds"},
		{"decision issued in future", func(a *artifactTimes) { a.Decision[0] = now.Add(time.Minute) }, "policy decision is issued in the future"},
		{"risk approval over 15m", func(a *artifactTimes) { a.Approval[0] = now.Add(-time.Minute) }, "risk approval lifetime exceeds"},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, signWith(base, test.mutate), test.error)
		})
	}
}

func TestLifetimeAllowsClockSkewOnly(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, checkLifetime("x", now.Add(ArtifactClockSkew), now.Add(ArtifactClockSkew+time.Minute), now, time.Minute))
	require.Error(t, checkLifetime("x", now.Add(ArtifactClockSkew+time.Second), now.Add(time.Hour), now, time.Hour))
	require.Error(t, checkLifetime("x", now, now.Add(time.Minute+time.Nanosecond), now, time.Minute))
}
