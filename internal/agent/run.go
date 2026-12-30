package agent

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

// CheckSpace reserves room for local state before starting work.
func CheckSpace(dir string) error {
	free, err := availableBytes(dir)
	if err != nil || free < 1<<20 {
		return errors.New("проверьте доступность и свободное место на диске агента")
	}
	return nil
}

type Runtime struct {
	StateDir string
	API      *Client
	Secrets  Secrets
	Adapters []Adapter
	// Report only lifecycle events. No request bodies or server text.
	Report func(string)
}

func (r Runtime) report(message string) {
	if r.Report != nil {
		r.Report(message)
	}
}

func (r Runtime) scan(ctx context.Context) ([]p.Discovery, error) {
	if r.StateDir != "" {
		if err := CheckSpace(r.StateDir); err != nil {
			return nil, err
		}
	}
	targets, err := Discover(ctx, r.Adapters)
	if err != nil {
		return nil, err
	}
	devices := make([]p.Discovery, len(targets))
	for i, target := range targets {
		devices[i] = target.Discovery()
	}
	return devices, nil
}

// Run keeps a successful session in memory only. Reconnects always start
// with authentication and a fresh snapshot, never a repeated driver call.
func (r Runtime) Run(ctx context.Context) error {
	delay := time.Second
	for ctx.Err() == nil {
		_, session, err := r.API.connect(ctx, r.Secrets)
		if err == nil {
			start := time.Now()
			err = r.serve(ctx, session)
			if time.Since(start) >= 20*time.Second {
				delay = time.Second
			}
			if err == nil {
				continue
			}
			if errors.Is(err, ErrUnauthorized) {
				err = ErrNetwork
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var limited retryLater
		if !errors.As(err, &limited) && !errors.Is(err, ErrNetwork) && !errors.Is(err, ErrPending) {
			return err
		}
		r.report("Ожидание повторного подключения")
		pause := max(limited.delay, delay/2+rand.N(delay/2))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		delay = min(30*time.Second, 2*delay)
	}
	return ctx.Err()
}
