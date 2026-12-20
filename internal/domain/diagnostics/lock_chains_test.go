package diagnostics

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildLockChains(t *testing.T) {
	t.Parallel()
	process := func(pid int32, blockers ...int32) DBProcess { return DBProcess{PID: pid, BlockingPIDs: blockers} }
	node := func(pid int32, blocked ...LockChainNode) LockChainNode {
		return LockChainNode{PID: pid, Blocked: append([]LockChainNode{}, blocked...)}
	}
	tests := []struct {
		name string
		give []DBProcess
		want []LockChainNode
	}{
		{"nobody waits", []DBProcess{process(1), process(2)}, []LockChainNode{}},
		{"a chain", []DBProcess{process(3, 2), process(1), process(2, 1)}, []LockChainNode{node(1, node(2, node(3)))}},
		{"a queue behind one holder", []DBProcess{process(1), process(2, 1), process(3, 1, 2), process(4, 1, 2, 3)}, []LockChainNode{node(1, node(2), node(3), node(4))}},
		{"two holders", []DBProcess{process(1), process(2), process(3, 1, 2), process(4, 2)}, []LockChainNode{node(1, node(3)), node(2, node(4))}},
		{"nearest to any root", []DBProcess{process(1), process(2), process(3, 1), process(4, 2, 3)}, []LockChainNode{node(1, node(3)), node(2, node(4))}},
		{"a blocker that is not listed", []DBProcess{process(1, 5)}, []LockChainNode{}},
		{"behind a deadlock", []DBProcess{process(1, 5), process(5, 6), process(6, 5)}, []LockChainNode{node(5, node(1), node(6))}},
		{"a deadlock beside a chain", []DBProcess{process(1, 2), process(2, 1), process(5), process(6, 5)}, []LockChainNode{node(5, node(6)), node(1, node(2))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, BuildLockChains(tt.give))
		})
	}

	queue := []DBProcess{process(1)}
	for pid := int32(2); pid <= 200; pid++ {
		var ahead []int32
		for blocker := int32(1); blocker < pid; blocker++ {
			ahead = append(ahead, blocker)
		}
		queue = append(queue, process(pid, ahead...))
	}
	chain := BuildLockChains(queue)
	require.Len(t, chain, 1)
	require.Len(t, chain[0].Blocked, 199, "a long queue stays one row per process")
}
