// Package equipmentsignal relays hints between API replicas. Notifications
// carry no commands, session data or rights and can safely be lost.
package equipmentsignal

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

const channel = "metapus_equipment"

type hint struct {
	Tenant string `json:"tenant"`
	Place  id.ID  `json:"workplace"`
	Reason string `json:"reason"`
}

type Publisher struct{ Meta *pgxpool.Pool }

func (p Publisher) Publish(ctx context.Context, tenant string, place id.ID) {
	data, err := json.Marshal(hint{tenant, place, "poll"})
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, err = p.Meta.Exec(ctx, "SELECT pg_notify($1,$2)", channel, string(data))
	}
	if err != nil {
		logger.Warn(ctx, "equipment signal not published", "error", err)
	}
}

type Relay struct {
	Publisher
	done      <-chan struct{}
	ready     chan struct{}
	once      sync.Once
	mu        sync.Mutex
	listeners map[hint]map[chan struct{}]struct{}
}

func New(ctx context.Context, meta *pgxpool.Pool) *Relay {
	return &Relay{Publisher: Publisher{meta}, done: ctx.Done(), ready: make(chan struct{}), listeners: make(map[hint]map[chan struct{}]struct{})}
}
func (r *Relay) Done() <-chan struct{}  { return r.done }
func (r *Relay) Ready() <-chan struct{} { return r.ready }

func (r *Relay) Subscribe(tenant string, place id.ID) (<-chan struct{}, func()) {
	key := hint{tenant, place, "poll"}
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	if r.listeners[key] == nil {
		r.listeners[key] = make(map[chan struct{}]struct{})
	}
	r.listeners[key][ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.listeners[key], ch)
		if len(r.listeners[key]) == 0 {
			delete(r.listeners, key)
		}
	}
}
func (r *Relay) deliver(key hint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ch := range r.listeners[key] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
func (r *Relay) Run(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		connected, err := r.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		if connected {
			delay = time.Second
		}
		logger.Warn(ctx, "equipment listener disconnected", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(30*time.Second, delay*2)
	}
}
func (r *Relay) listen(ctx context.Context) (bool, error) {
	conn, err := pgx.ConnectConfig(ctx, r.Meta.Config().ConnConfig.Copy())
	if err != nil {
		return false, err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err = conn.Exec(ctx, "LISTEN "+channel); err != nil {
		return false, err
	}
	r.once.Do(func() { close(r.ready) })
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return true, err
		}
		var key hint
		if json.UnmarshalStrict([]byte(n.Payload), &key) == nil {
			r.deliver(key)
		}
	}
}
