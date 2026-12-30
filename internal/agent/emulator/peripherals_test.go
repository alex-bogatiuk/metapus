package emulator

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// Synthetic device memory lives outside the caller. No fiscal formats,
// payment credentials or manufacturer protocols are generated here.
type register struct {
	memory string
	serial string
	shift  int
}

type snapshot struct {
	serial string
	shift  int
	last   int
}

type receipt struct {
	Reference id.ID    `json:"reference"`
	Lines     []string `json:"lines"`
	Mark      string   `json:"mark"`
}

func (d register) snapshot(t *testing.T) snapshot {
	t.Helper()
	entries, err := os.ReadDir(d.memory)
	require.NoError(t, err)
	return snapshot{d.serial, d.shift, len(entries)}
}

func (d register) path(number int) string {
	return filepath.Join(d.memory, fmt.Sprintf("document-%d.json", number))
}

func (d register) record(t *testing.T, r receipt) int {
	t.Helper()
	data, err := json.Marshal(r)
	require.NoError(t, err)
	n := d.snapshot(t).last + 1
	f, err := os.OpenFile(d.path(n), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = f.Write(data)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	return n
}

// A number alone cannot link a receipt to a command. Even identical lines
// could have been entered on the device by another operator.
func (d register) lookup(t *testing.T, before snapshot, want receipt, stopped bool) (string, int) {
	t.Helper()
	after := d.snapshot(t)
	if !stopped || after.serial != before.serial || after.shift != before.shift || after.last < before.last || id.IsNil(want.Reference) {
		return "review", 0
	}
	if after.last == before.last {
		return "absent", 0
	}
	match := 0
	for n := before.last + 1; n <= after.last; n++ {
		data, err := os.ReadFile(d.path(n))
		var got receipt
		if err != nil || json.UnmarshalStrict(data, &got) != nil {
			return "review", 0
		}
		if got.Reference != want.Reference {
			continue
		}
		if match != 0 || !equalReceipt(got, want) {
			return "review", 0
		}
		match = n
	}
	if match == 0 {
		return "review", 0
	}
	return "confirmed", match
}

func equalReceipt(a, b receipt) bool {
	return a.Reference == b.Reference && a.Mark == b.Mark && slices.Equal(a.Lines, b.Lines)
}

func TestRegisterRecovery(t *testing.T) {
	d := register{memory: t.TempDir(), serial: "TEST-01", shift: 4}
	want := receipt{Reference: id.New(), Lines: []string{"sample A", "sample B"}}
	outside := want
	outside.Reference = id.Nil()
	d.record(t, outside)
	before := d.snapshot(t)
	check := func(d register, stopped bool, wantState string, wantNumber int) {
		t.Helper()
		state, n := d.lookup(t, before, want, stopped)
		require.Equal(t, wantState, state)
		require.Equal(t, wantNumber, n)
	}
	check(d, false, "review", 0)
	check(d, true, "absent", 0)
	d.record(t, outside)
	check(d, true, "review", 0)
	d.record(t, want) // reference returned by the device is lost
	fresh := register{memory: d.memory, serial: "TEST-01", shift: 4}
	check(fresh, true, "confirmed", 3)
	check(fresh, true, "confirmed", 3)
	require.Equal(t, 3, fresh.snapshot(t).last)
	fresh.serial = "TEST-02"
	check(fresh, true, "review", 0)
	fresh.serial = d.serial
	fresh.shift++
	check(fresh, true, "review", 0)
	d.record(t, want)
	check(d, true, "review", 0)
	before = d.snapshot(t)
	d.record(t, receipt{Reference: want.Reference, Lines: []string{"sample B"}})
	check(d, true, "review", 0)
	require.NoError(t, os.WriteFile(d.path(before.last+1), []byte("{"), 0600))
	check(d, true, "review", 0)
}

type terminal struct {
	processing bool
	charges    int
}

func (d *terminal) finish() {
	if d.processing {
		d.charges++
		d.processing = false
	}
}

func (d *terminal) abort() {
	if d.processing {
		d.processing = false
	}
}

func TestTerminalAbort(t *testing.T) {
	for _, tt := range []struct {
		name      string
		paidFirst bool
		charges   int
	}{
		{"abort confirmed", false, 0}, {"approval before abort", true, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := terminal{processing: true}
			if tt.paidFirst {
				d.finish()
			}
			d.abort()
			d.finish() // delayed completion
			require.False(t, d.processing)
			require.Equal(t, tt.charges, d.charges)
		})
	}
}

// Compare exact bytes, including GS, against a synthetic allow-list. These
// are injected decisions and do not implement a marking provider's rules.
func TestMarkedReceipt(t *testing.T) {
	mark, err := os.ReadFile("testdata/scan.bin")
	require.NoError(t, err)
	require.Contains(t, mark, byte(0x1d))
	for _, tt := range []struct {
		name          string
		online, local []byte
		allowed       bool
	}{
		{"remote approval", mark, nil, true},
		{"local approval", nil, mark, true},
		{"remote refusal overrides local", []byte("different"), mark, false},
		{"missing GS", nil, bytes.ReplaceAll(mark, []byte{0x1d}, nil), false},
		{"no evidence", nil, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := register{memory: t.TempDir(), serial: "TEST-03", shift: 1}
			before := d.snapshot(t)
			request := receipt{Reference: id.New(), Lines: []string{"test oil"}, Mark: string(mark)}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				allowed := tt.online
				if req.URL.Path == "/local" {
					allowed = tt.local
				}
				if allowed == nil {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				data, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 512))
				if err != nil || !bytes.Equal(allowed, data) {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer srv.Close()
			check := func(path string) int {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, bytes.NewBufferString(request.Mark))
				require.NoError(t, err)
				started := time.Now()
				res, err := srv.Client().Do(req)
				require.NoError(t, err)
				require.NoError(t, res.Body.Close())
				t.Logf("loopback %s: %d in %s", path, res.StatusCode, time.Since(started))
				return res.StatusCode
			}
			status := check("/online")
			if status == http.StatusServiceUnavailable {
				status = check("/local")
			}
			ok := status == http.StatusNoContent
			if ok {
				d.record(t, request)
			}
			state, _ := d.lookup(t, before, request, true)
			if tt.allowed {
				require.Equal(t, "confirmed", state)
			} else {
				require.Equal(t, "absent", state)
			}
		})
	}
}
