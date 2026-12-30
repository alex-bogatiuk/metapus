// Package emulator implements an opt-in bench with a virtual printer and
// register. Each accepted print creates its own independent spool entry.
package emulator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

const (
	PrinterPort  = "virtual-printer"
	RegisterPort = "virtual-register"
)

type Mode struct {
	MarkingDecision               string
	StatusState                   string
	LocalModule                   bool
	Delay                         time.Duration
	Refuse, Disconnect, LostReply bool
}

type Bench struct {
	mu    sync.Mutex
	ports map[string]agent.Identity
	mode  Mode
	dir   string
}

func New(dir, installation string, mode Mode) *Bench {
	return &Bench{dir: dir, mode: mode, ports: map[string]agent.Identity{
		PrinterPort:  {HardwareID: installation + "-printer", Adapter: p.EmulatedPrinter, Version: 1},
		RegisterPort: {HardwareID: installation + "-register", Adapter: p.EmulatedRegister, Version: 1},
	}}
}

func (b *Bench) Replace(port string, next agent.Identity) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ports[port] = next
}

func (b *Bench) SetMode(mode Mode) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.mode = mode
}

func (b *Bench) SetPorts(ports map[string]agent.Identity) {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := make(map[string]agent.Identity, len(ports))
	for k, v := range ports {
		next[k] = v
	}
	b.ports = next
}

func (b *Bench) Discover(context.Context) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ports := make([]string, 0, len(b.ports))
	for port := range b.ports {
		ports = append(ports, port)
	}
	return ports, nil
}

func (b *Bench) Identify(_ context.Context, port string) (agent.Identity, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.ports[port]
	if !ok {
		return d, agent.ErrChanged
	}
	return d, nil
}

func (b *Bench) currentMode() Mode {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.mode
}

func (b *Bench) before(ctx context.Context) error {
	mode := b.currentMode()
	if mode.Delay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(mode.Delay):
		}
	}
	if mode.Disconnect {
		return agent.ErrNetwork
	}
	if mode.Refuse {
		return agent.ErrRefused
	}
	return ctx.Err()
}

func (b *Bench) Check(ctx context.Context, port string, expected agent.Identity) (p.Status, error) {
	if err := b.before(ctx); err != nil {
		return p.Status{}, err
	}
	actual, err := b.Identify(ctx, port)
	if err != nil || actual != expected {
		return p.Status{}, agent.ErrChanged
	}
	state := b.currentMode().StatusState
	if state == "" {
		state = "ready"
	}
	return p.Status{PhysicalID: actual.Discovery().PhysicalKey, State: state}, nil
}

func (b *Bench) Entries() (int, error) {
	entries, err := os.ReadDir(b.dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "spool-") {
			n++
		}
	}
	return n, nil
}

func (b *Bench) Execute(ctx context.Context, port string, expected agent.Identity, _ p.Label) (p.PrintReceipt, error) {
	if err := b.before(ctx); err != nil {
		return p.PrintReceipt{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if expected.Adapter != p.EmulatedPrinter || expected.Version != 1 || b.ports[port] != expected {
		return p.PrintReceipt{}, agent.ErrChanged
	}
	if err := os.MkdirAll(b.dir, 0700); err != nil {
		return p.PrintReceipt{}, err
	}
	if err := agent.CheckSpace(b.dir); err != nil {
		return p.PrintReceipt{}, err
	}
	count, err := b.Entries()
	if err != nil {
		return p.PrintReceipt{}, err
	}
	name := fmt.Sprintf("spool-%d", count+1)
	f, err := os.OpenFile(filepath.Join(b.dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return p.PrintReceipt{}, err
	}
	syncErr := f.Sync()
	if err = f.Close(); err != nil || syncErr != nil || b.mode.LostReply {
		return p.PrintReceipt{}, agent.ErrLostReply
	}
	return p.PrintReceipt{SpoolID: name}, nil
}

// CheckMarking is opt-in. Even a ready register has no default permission.
func (b *Bench) CheckMarking(ctx context.Context, port string, expected agent.Identity, _ p.MarkingRequest) (p.MarkingEvidence, error) {
	status, err := b.Check(ctx, port, expected)
	if err != nil {
		return p.MarkingEvidence{}, err
	}
	mode := b.currentMode()
	if port != RegisterPort || mode.MarkingDecision != "allow" && mode.MarkingDecision != "deny" {
		return p.MarkingEvidence{}, agent.ErrRefused
	}
	if mode.LostReply {
		return p.MarkingEvidence{}, agent.ErrLostReply
	}
	source := "emulator.online"
	if mode.LocalModule {
		source = "emulator.local"
	}
	return p.MarkingEvidence{PhysicalID: status.PhysicalID, Reference: id.New().String(), Source: source, CheckedAt: time.Now().UTC(), Decision: mode.MarkingDecision}, nil
}
