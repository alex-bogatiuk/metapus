// The original E01 protocol probes stay test-only.
package emulator

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

func sample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../equipmentprotocol/testdata/v1/" + name + ".json")
	require.NoError(t, err)
	return data
}

func clock() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }

// The spool survives the simulated agent restart. Each call creates a
// separate entry, so the test cannot hide duplicate execution by job ID.
type printer struct {
	dir       string
	serial    string
	lostReply bool
	busy      bool
}

func (d printer) execute(t *testing.T, c p.Claim) p.Result {
	t.Helper()
	r := p.Result{Attempt: c.Attempt}
	var err error
	switch c.Operation {
	case p.DeviceStatus:
		state := "ready"
		if d.busy {
			state = "busy"
		}
		r.Outcome, r.Code = p.Succeeded, p.StatusRead
		r.Result, err = json.Marshal(p.Status{PhysicalID: d.serial, State: state})
	case p.LabelPrint:
		if d.busy {
			r.Outcome, r.Code = p.Failed, p.Rejected
			return r
		}
		label, e := c.Label()
		require.NoError(t, e)
		spool := d.entries(t) + 1
		name := fmt.Sprintf("spool-%d", spool)
		require.NoError(t, os.WriteFile(filepath.Join(d.dir, name), []byte(label.Caption+"\n"+c.JobID.String()), 0600))
		if d.lostReply {
			r.Outcome, r.Code = p.Uncertain, p.LostReply
			return r
		}
		r.Outcome, r.Code = p.Succeeded, p.SpoolAccepted
		r.Result, err = json.Marshal(p.PrintReceipt{SpoolID: name})
	default:
		t.Fatal("unexpected operation")
	}
	require.NoError(t, err)
	return r
}

func (d printer) entries(t *testing.T) int {
	t.Helper()
	files, err := os.ReadDir(d.dir)
	require.NoError(t, err)
	return len(files)
}

// Only the message boundary is under test here. Pairing, leases and durable
// storage are E02–E07. The server has an independent copy of the issued claim.
func TestExchange(t *testing.T) {
	for _, tt := range []struct {
		name, job, reply string
		wantCalls        int
	}{
		{"read", "status", "status-result", 0},
		{"print", "label", "label-result", 1},
		{"lost after enqueue", "label", "lost-reply", 1},
		{"lost start response", "label", "not-started", 0},
		{"cancel races success", "label", "label-result", 1},
		{"incomplete confirmation", "label", "incomplete", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := printer{dir: t.TempDir(), serial: "EMU-01", lostReply: tt.reply == "lost-reply"}
			raw := sample(t, tt.job+"-claim")
			var issued p.Claim
			require.NoError(t, json.UnmarshalStrict(raw, &issued))
			fp, err := issued.ComputeFingerprint()
			require.NoError(t, err)
			require.Equal(t, issued.Fingerprint, fp)
			prior := p.Prior{PhysicalID: d.serial, CanProveNoCall: tt.reply == "not-started",
				Journal: p.Journal{ID: id.MustParse("01942063-1250-7daa-8be3-f41e3e3b0031"), Sequence: 17}}
			var mu sync.Mutex
			var accepted []byte
			mux := http.NewServeMux()
			mux.HandleFunc("POST /claim", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(raw) })
			mux.HandleFunc("POST /result", func(w http.ResponseWriter, req *http.Request) {
				body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, p.MaxMessageBytes))
				if err != nil {
					w.WriteHeader(413)
					return
				}
				r, err := p.DecodeResult(body, issued, prior)
				if err != nil {
					w.WriteHeader(400)
					return
				}
				data, err := json.Marshal(r)
				if err != nil {
					w.WriteHeader(500)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if accepted != nil && !bytes.Equal(accepted, data) {
					w.WriteHeader(409)
					return
				}
				accepted = data
				w.WriteHeader(204)
			})
			srv := httptest.NewTLSServer(mux)
			defer srv.Close()
			post := func(path string, data []byte, want int) []byte {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, bytes.NewReader(data))
				require.NoError(t, err)
				resp, err := srv.Client().Do(req)
				require.NoError(t, err)
				defer func() { require.NoError(t, resp.Body.Close()) }()
				require.Equal(t, want, resp.StatusCode)
				b, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				return b
			}
			c, err := p.DecodeClaim(post("/claim", nil, 200), clock())
			require.NoError(t, err)
			var reply []byte
			if tt.reply == "not-started" {
				proof := prior.Journal
				proof.Sequence++
				journal, e := json.Marshal(proof)
				require.NoError(t, e)
				reply, err = json.Marshal(p.Result{Attempt: c.Attempt, Outcome: p.NotStarted, Code: p.StartLost, Journal: journal})
			} else {
				result := d.execute(t, c)
				if tt.name == "cancel races success" {
					cancel, e := p.DecodeRenewal(sample(t, "cancel"), c.Attempt)
					require.NoError(t, e)
					require.True(t, *cancel.CancelRequested)
					// The spool already accepted the label. Report its actual outcome.
				}
				if tt.reply == "incomplete" {
					result.Result = json.RawMessage("{}")
				}
				reply, err = json.Marshal(result)
			}
			require.NoError(t, err)
			require.JSONEq(t, string(sample(t, tt.reply)), string(reply))
			post("/result", reply, 204)
			post("/result", sample(t, tt.reply), 204)
			if tt.reply == "label-result" {
				post("/result", sample(t, "lost-reply"), 409)
			}
			mu.Lock()
			saved := bytes.Clone(accepted)
			mu.Unlock()
			var got p.Result
			require.NoError(t, json.UnmarshalStrict(saved, &got))
			if tt.reply == "incomplete" {
				require.Equal(t, p.Uncertain, got.Outcome)
				require.Equal(t, p.Incomplete, got.Code)
			}
			require.Equal(t, tt.wantCalls, d.entries(t))
			if tt.wantCalls > 0 {
				data, e := os.ReadFile(filepath.Join(d.dir, "spool-1"))
				require.NoError(t, e)
				require.Equal(t, "Проба №1\n"+c.JobID.String(), string(data))
			}
		})
	}
}

func TestAgentRejectsBeforeCall(t *testing.T) {
	d := printer{dir: t.TempDir(), serial: "EMU-01"}
	for _, name := range []string{"wrong-version", "changed-caption"} {
		_, err := p.DecodeClaim(sample(t, name), clock())
		require.Error(t, err)
	}
	c, err := p.DecodeClaim(sample(t, "label-claim"), clock())
	require.NoError(t, err)
	d.busy = true
	refused, err := json.Marshal(d.execute(t, c))
	require.NoError(t, err)
	result, err := p.DecodeResult(refused, c, p.Prior{})
	require.NoError(t, err)
	require.Equal(t, p.Failed, result.Outcome)
	require.Zero(t, d.entries(t))
}

// A vendor call that ignores cancellation keeps the device occupied until
// the call actually exits. An expired context cannot imply "not started".
func TestHungCall(t *testing.T) {
	_, limit, err := p.Limits(p.LabelPrint)
	require.NoError(t, err)
	require.Equal(t, 15*time.Second, limit)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), limit)
		defer cancel()
		var device sync.Mutex
		release, done := make(chan struct{}), make(chan struct{})
		defer close(release)
		go func() {
			device.Lock()
			defer device.Unlock()
			defer close(done)
			select {
			case <-release:
			case <-t.Context().Done():
			}
		}()
		synctest.Wait()
		<-ctx.Done()
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
		require.False(t, device.TryLock())
		c, err := p.DecodeClaim(sample(t, "label-claim"), clock())
		require.NoError(t, err)
		data, err := json.Marshal(p.Result{Attempt: c.Attempt, Outcome: p.Uncertain, Code: p.Timeout})
		require.NoError(t, err)
		r, err := p.DecodeResult(data, c, p.Prior{})
		require.NoError(t, err)
		require.Equal(t, p.Uncertain, r.Outcome)
		select {
		case <-done:
			t.Fatal("hung driver reported completion")
		default:
		}
	})
}
