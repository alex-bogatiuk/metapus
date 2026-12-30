package equipment

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStateNext(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		from   Status
		action Action
		effect Effect
		want   Status
	}{
		{Queued, TargetChanged, Read, Cancelled}, {Claimed, TargetChanged, Read, Cancelled},
		{Queued, Claim, Read, Claimed}, {Queued, Start, Read, ""}, {Queued, Cancel, Read, Cancelled},
		{Claimed, Start, Read, Running}, {Claimed, LeaseExpired, Irreversible, Queued}, {Claimed, Cancel, Read, Cancelled},
		{Running, Start, Read, ""}, {Running, Complete, Read, Succeeded}, {Running, Refused, Repeatable, Failed},
		{Running, Cancel, Irreversible, Running}, {Running, MissingReply, Read, Queued},
		{Running, LeaseExpired, Repeatable, Uncertain}, {Running, LeaseExpired, Irreversible, Uncertain},
		{Running, VerifiedNoCall, Irreversible, Queued}, {Uncertain, Confirmed, Irreversible, Succeeded},
		{Uncertain, Disproved, Repeatable, Failed}, {Uncertain, Claim, Repeatable, ""},
		{Uncertain, VerifiedNoCall, Irreversible, Queued}, {Uncertain, Complete, Repeatable, ""},
	} {
		s := State{Status: tt.from, Job: Job{Effect: tt.effect, StartBefore: now.Add(time.Minute)}}
		next, err := s.Next(tt.action, now)
		require.Equal(t, tt.want, next, "%s/%s", tt.from, tt.action)
		require.Equal(t, tt.want == "", err != nil)
	}
	for _, status := range []Status{Succeeded, Failed, Cancelled, Expired} {
		for _, act := range []Action{Claim, Start, Cancel, LeaseExpired, Deadline, Complete, Refused, MissingReply, VerifiedNoCall, Confirmed, Disproved} {
			_, err := (State{Status: status}).Next(act, now)
			require.Error(t, err)
		}
	}
}

func TestDeadlinesAndOwnership(t *testing.T) {
	now := time.Now()
	s := State{Job: Job{Effect: Read, StartBefore: now}, Status: Claimed}
	_, err := s.Next(Start, now)
	require.Error(t, err)
	for _, a := range []Action{LeaseExpired, Deadline} {
		next, err := s.Next(a, now)
		require.NoError(t, err)
		require.Equal(t, Expired, next)
	}
	s.StartBefore = now.Add(time.Minute)
	s.Attempts = 3
	next, err := s.Next(LeaseExpired, now)
	require.NoError(t, err)
	require.Equal(t, Failed, next)
	s.Status = Running
	s.StartBefore = now.Add(time.Minute)
	s.Attempts = 3
	next, err = s.Next(MissingReply, now)
	require.NoError(t, err)
	require.Equal(t, Failed, next)
	s.Attempts = 1
	s.CancelRequested = true
	next, err = s.Next(VerifiedNoCall, now)
	require.NoError(t, err)
	require.Equal(t, Failed, next)
	next, err = s.Next(Complete, now)
	require.NoError(t, err)
	require.Equal(t, Succeeded, next)
	require.True(t, s.BlocksDevice())
	s.Status = Uncertain
	s.Effect = Repeatable
	require.False(t, s.BlocksDevice())
	s.Effect = Irreversible
	require.True(t, s.BlocksDevice())
	c := Contact{LastSeen: now}
	require.True(t, c.Online(now.Add(44*time.Second)))
	require.False(t, c.Online(now.Add(45*time.Second)))
	require.False(t, (Contact{}).Online(now))
}
