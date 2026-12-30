package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"

	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

var (
	ErrChanged   = errors.New("устройство или версия адаптера изменились")
	ErrRefused   = errors.New("устройство отклонило вызов")
	ErrLostReply = errors.New("ответ потерян после вызова")
)

// Local identifiers and ports never appear on the wire. HardwareID must
// be stable across ports and unique across device classes and adapters.
type Identity struct {
	HardwareID, Adapter string
	Version             int
}

func (d Identity) Discovery() p.Discovery {
	key := sha256.Sum256([]byte("metapus/device/v1/" + d.HardwareID))
	return p.Discovery{PhysicalKey: hex.EncodeToString(key[:]), Adapter: d.Adapter, Version: d.Version}
}

type MarkingAdapter interface {
	CheckMarking(context.Context, string, Identity, p.MarkingRequest) (p.MarkingEvidence, error)
}
type Adapter interface {
	Discover(context.Context) ([]string, error)
	Identify(ctx context.Context, port string) (Identity, error)
	Check(ctx context.Context, port string, expected Identity) (p.Status, error)
	Execute(ctx context.Context, port string, expected Identity, label p.Label) (p.PrintReceipt, error)
}

type Target struct {
	adapter  Adapter
	port     string
	identity Identity
}

func (t Target) Discovery() p.Discovery { return t.identity.Discovery() }

func Discover(ctx context.Context, adapters []Adapter) ([]Target, error) {
	var targets []Target
	seen := make(map[string]bool)
	for _, adapter := range adapters {
		ports, err := adapter.Discover(ctx)
		if err != nil {
			return nil, err
		}
		for _, port := range ports {
			identity, err := adapter.Identify(ctx, port)
			if err != nil {
				return nil, err
			}
			if identity.HardwareID == "" || seen[identity.HardwareID] || len(targets) >= p.MaxDevices {
				return nil, ErrChanged
			}
			seen[identity.HardwareID] = true
			if p.Capabilities(identity.Adapter, identity.Version) == nil {
				continue
			}
			targets = append(targets, Target{adapter, port, identity})
		}
	}
	slices.SortFunc(targets, func(a, b Target) int { return strings.Compare(a.Discovery().PhysicalKey, b.Discovery().PhysicalKey) })
	return targets, nil
}

// A queue is keyed by hardware, not the OS port or logical job. Only
// the head competes for a global permit, so a busy printer cannot starve
// another device. Cancelled waiters are removed from the queue.
type Dispatcher struct {
	mu      sync.Mutex
	queues  map[string][]chan struct{}
	running chan struct{}
}

func NewDispatcher(limit int) *Dispatcher {
	return &Dispatcher{queues: make(map[string][]chan struct{}), running: make(chan struct{}, max(1, limit))}
}

func (d *Dispatcher) leave(key string, ready chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.queues[key]
	i := slices.Index(q, ready)
	q = slices.Delete(q, i, i+1)
	if len(q) == 0 {
		delete(d.queues, key)
		return
	}
	d.queues[key] = q
	if i == 0 {
		close(q[0])
	}
}

func (d *Dispatcher) run(ctx context.Context, t Target, invoke func() error) error {
	key := t.Discovery().PhysicalKey
	ready := make(chan struct{})
	d.mu.Lock()
	d.queues[key] = append(d.queues[key], ready)
	if len(d.queues[key]) == 1 {
		close(ready)
	}
	d.mu.Unlock()
	defer d.leave(key, ready)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-ready:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case d.running <- struct{}{}:
	}
	defer func() { <-d.running }()
	actual, err := t.adapter.Identify(ctx, t.port)
	if err != nil {
		return err
	}
	if actual != t.identity || p.Capabilities(actual.Adapter, actual.Version) == nil {
		return ErrChanged
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return invoke()
}

func (d *Dispatcher) Check(ctx context.Context, t Target) (p.Status, error) {
	var status p.Status
	err := d.run(ctx, t, func() error {
		var err error
		status, err = t.adapter.Check(ctx, t.port, t.identity)
		if err == nil && status.PhysicalID != t.Discovery().PhysicalKey {
			return ErrChanged
		}
		return err
	})
	return status, err
}

func (d *Dispatcher) Print(ctx context.Context, t Target, label p.Label) (p.PrintReceipt, error) {
	var receipt p.PrintReceipt
	if !slices.Contains(p.Capabilities(t.identity.Adapter, t.identity.Version), "label.print@1") {
		return receipt, ErrRefused
	}
	err := d.run(ctx, t, func() error {
		var err error
		receipt, err = t.adapter.Execute(ctx, t.port, t.identity, label)
		return err
	})
	return receipt, err
}
