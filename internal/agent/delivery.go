package agent

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

var (
	errSignal   = errors.New("оборудование ожидает проверки")
	errEmpty    = errors.New("очередь пуста")
	errDeclined = errors.New("сервер отклонил попытку")
)

const parallelChecks = 2

type finished struct {
	device id.ID
	err    error
}

// On an idle timeout re-establish only /wait. Opening a tenant pool for
// /claim is necessary on session startup, a signal or a released slot.
func (r Runtime) serve(parent context.Context, session p.EquipmentSession) error {
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	dispatcher := NewDispatcher(parallelChecks)
	busy := make([]id.ID, 0, parallelChecks)
	done := make(chan finished, parallelChecks)
	var sent []p.Discovery
	var waiting <-chan error
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	poll := true
	for time.Until(session.ExpiresAt) > 30*time.Second {
		devices, err := r.scan(ctx)
		if err != nil {
			return err
		}
		if sent == nil || !slices.Equal(sent, devices) {
			if err = r.API.inventory(ctx, session.Token, devices); err != nil {
				return err
			}
			sent = devices
			r.report("Список устройств передан")
			poll = true
		}
		for poll && len(busy) < parallelChecks {
			var d p.EquipmentDelivery
			err = r.API.post(ctx, "claim", "Agent "+session.Token, p.EquipmentClaimRequest{Busy: busy}, &d, http.StatusOK)
			if errors.Is(err, errEmpty) || errors.Is(err, errDeclined) {
				break
			}
			if err != nil {
				return err
			}
			raw, err := json.Marshal(d.Claim)
			if err != nil {
				return ErrProtocol
			}
			claim, err := p.DecodeClaim(raw, time.Now())
			if err != nil || (claim.Operation != p.DeviceStatus && claim.Operation != p.MarkingCheck) || d.SettingsVersion < 1 || slices.Contains(busy, claim.DeviceID) {
				return ErrProtocol
			}
			busy = append(busy, claim.DeviceID)
			wg.Go(func() { done <- finished{claim.DeviceID, r.execute(ctx, dispatcher, session.Token, d)} })
		}
		poll = false
		if waiting == nil {
			ch := make(chan error, 1)
			waiting = ch
			wg.Go(func() { ch <- r.API.wait(ctx, session.Token) })
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case err = <-waiting:
			waiting = nil
			if errors.Is(err, errSignal) {
				poll = true
			} else if err != nil {
				return err
			}
		case result := <-done:
			busy = slices.DeleteFunc(busy, func(device id.ID) bool { return device == result.device })
			if result.err != nil && !errors.Is(result.err, errDeclined) && !errors.Is(result.err, ErrChanged) {
				return result.err
			}
			poll = true
		}
	}
	return nil
}

func (r Runtime) execute(ctx context.Context, dispatcher *Dispatcher, token string, d p.EquipmentDelivery) error {
	targets, err := Discover(ctx, r.Adapters)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if target.Discovery().PhysicalKey != d.PhysicalKey {
			continue
		}
		return dispatcher.run(ctx, target, func() error {
			return r.startProbe(ctx, target, token, d)
		})
	}
	return ErrChanged
}

// A start is sent exactly once. A missing reply gives no permission to
// call the driver. Recovery is a new bounded read after lease expiry.
func (r Runtime) startProbe(ctx context.Context, target Target, token string, d p.EquipmentDelivery) error {
	l := d.Lease()
	path := "attempts/" + l.AttemptID.String() + "/"
	auth := "Agent " + token
	var decision p.EquipmentStart
	before := time.Now()
	if !before.Before(d.Claim.LeaseUntil) {
		return errDeclined
	}
	if err := r.API.post(ctx, path+"start", auth, l, &decision, http.StatusOK); err != nil {
		return err
	}
	if !decision.Execute || decision.Attempt != l.Attempt || decision.ServerTime.IsZero() || time.Since(before) >= decision.StartBefore.Sub(decision.ServerTime) || !time.Now().Before(d.Claim.LeaseUntil) {
		return errDeclined
	}

	_, duration, err := p.Limits(d.Claim.Operation)
	if err != nil {
		return err
	}
	call, stop := context.WithTimeout(ctx, duration)
	defer stop()
	renewDone := make(chan struct{})
	go func() {
		defer close(renewDone)
		ticker := time.NewTicker(p.StatusRenew)
		defer ticker.Stop()
		for {
			select {
			case <-call.Done():
				return
			case <-ticker.C:
				var renewal p.Renewal
				if err := r.API.post(call, path+"renew", auth, l, &renewal, http.StatusOK); err != nil || renewal.Attempt != l.Attempt || renewal.CancelRequested == nil || *renewal.CancelRequested {
					stop()
					return
				}
			}
		}
	}()
	var status p.Status
	var evidence p.MarkingEvidence
	var callErr error
	if d.Claim.Operation == p.MarkingCheck {
		request, parseErr := d.Claim.Marking()
		driver, ok := target.adapter.(MarkingAdapter)
		if !ok || parseErr != nil || !slices.Contains(p.Capabilities(target.identity.Adapter, target.identity.Version), "marking.check@1") {
			callErr = ErrChanged
		} else {
			evidence, callErr = driver.CheckMarking(call, target.port, target.identity, request)
		}
	} else {
		status, callErr = target.adapter.Check(call, target.port, target.identity)
	}
	timedOut := errors.Is(call.Err(), context.DeadlineExceeded)
	stop()
	<-renewDone
	result := p.Result{Attempt: l.Attempt, Outcome: p.Failed, Code: p.Unavailable}
	if timedOut {
		result.Code = p.Timeout
	} else if callErr == nil && d.Claim.Operation == p.MarkingCheck {
		result.Outcome, result.Code = p.Succeeded, p.MarkingChecked
		result.Result, err = json.Marshal(evidence)
		if err != nil {
			return ErrProtocol
		}
	} else if callErr == nil && status.PhysicalID == l.PhysicalKey {
		result.Outcome, result.Code = p.Succeeded, p.StatusRead
		result.Result, err = json.Marshal(status)
		if err != nil {
			return ErrProtocol
		}
	}
	body, err := json.Marshal(result)
	if err != nil {
		return ErrProtocol
	}
	checked, err := p.DecodeResult(body, d.Claim, p.Prior{PhysicalID: l.PhysicalKey})
	if err != nil {
		return ErrProtocol
	}
	return r.API.post(ctx, path+"result", auth, p.EquipmentCompletion{Lease: l, Reply: checked}, nil, http.StatusNoContent)
}
