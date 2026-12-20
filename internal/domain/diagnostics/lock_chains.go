package diagnostics

import "slices"

// BuildLockChains arranges the processes that wait for a lock under the ones
// that hold it up. PostgreSQL names every process ahead in the queue as a
// blocker, so a process hangs under the nearest one to a root and appears
// once: listing it under each blocker doubles the tree with every waiter. A
// blocker that is not among the processes is left out.
func BuildLockChains(processes []DBProcess) []LockChainNode {
	blockers, waiters := map[int32][]int32{}, map[int32][]int32{}
	for _, p := range processes {
		blockers[p.PID] = nil
	}
	for _, p := range processes {
		for _, blocker := range p.BlockingPIDs {
			if _, listed := blockers[blocker]; listed {
				blockers[p.PID] = append(blockers[p.PID], blocker)
				waiters[blocker] = append(waiters[blocker], p.PID)
			}
		}
	}
	var roots, waiting []int32
	for pid, by := range blockers {
		if len(by) > 0 {
			waiting = append(waiting, pid)
		} else if len(waiters[pid]) > 0 {
			roots = append(roots, pid)
		}
	}
	slices.Sort(roots)
	slices.Sort(waiting)

	seen, under := map[int32]bool{}, map[int32][]int32{}
	hang := func(tops ...int32) {
		for _, pid := range tops {
			seen[pid] = true
		}
		for queue := tops; len(queue) > 0; queue = queue[1:] {
			for _, pid := range waiters[queue[0]] {
				if !seen[pid] {
					seen[pid] = true
					under[queue[0]] = append(under[queue[0]], pid)
					queue = append(queue, pid)
				}
			}
		}
	}
	hang(slices.Clone(roots)...)
	// The processes no root leads to are behind a deadlock PostgreSQL has not
	// broken yet. Going from blocker to blocker ends in its ring, which takes
	// the place of a root.
	for _, pid := range waiting {
		if seen[pid] {
			continue
		}
		passed := map[int32]bool{}
		for !passed[pid] {
			passed[pid] = true
			pid = blockers[pid][0]
		}
		roots = append(roots, pid)
		hang(pid)
	}
	return chains(roots, under)
}

func chains(pids []int32, under map[int32][]int32) []LockChainNode {
	nodes := make([]LockChainNode, len(pids))
	for i, pid := range pids {
		nodes[i] = LockChainNode{PID: pid, Blocked: chains(under[pid], under)}
	}
	return nodes
}
