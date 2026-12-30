package equipmentprotocol_test

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

func sample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/v1/" + name + ".json")
	require.NoError(t, err)
	return data
}

func claim(t *testing.T, name string) p.Claim {
	t.Helper()
	c, err := p.DecodeClaim(sample(t, name+"-claim"), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	return c
}

func TestClaim(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ name, want string }{
		{"wrong-version", apperror.CodeValidation}, {"changed-caption", apperror.CodeConflict},
	} {
		_, err := p.DecodeClaim(sample(t, tt.name), now)
		var app *apperror.AppError
		require.ErrorAs(t, err, &app)
		require.Equal(t, tt.want, app.Code)
	}
	raw := sample(t, "status-claim")
	_, err := p.DecodeClaim(raw, now.Add(30*time.Second))
	require.Error(t, err)
	for _, tt := range []struct{ from, to string }{
		{`"schemaVersion": 1`, `"schemaVersion": 2`},
		{`"protocolVersion": 1`, `"protocolVersion": 1, "protocolVersion": 1`},
		{`"read"`, `"repeatable"`},
		{`"device.status"`, `"shell"`},
		{`"jobId"`, `"JobId"`},
		{"{}", "null"}, {"{}", `{"url":"file"}`},
		{`"bindingVersion": 3`, `"bindingVersion": 4`},
		{`"bindingVersion": 3`, `"bindingVersion": null`},
		{`"leaseToken"`, `"script"`},
	} {
		changed := bytes.Replace(raw, []byte(tt.from), []byte(tt.to), 1)
		require.NotEqual(t, raw, changed)
		_, err = p.DecodeClaim(changed, now)
		require.Error(t, err, tt.to)
	}
	_, err = p.DecodeClaim(append(raw, bytes.Repeat([]byte(" "), p.MaxMessageBytes)...), now)
	require.Error(t, err)
	c := claim(t, "label")
	c.AttemptID = id.New()
	c.Payload = json.RawMessage(`{"caption":"Проба №1","template":"test"}`)
	fp, err := c.ComputeFingerprint()
	require.NoError(t, err)
	require.Equal(t, c.Fingerprint, fp)
	for _, caption := range []string{"", "  ", "bad\nline", "\x1bX", "https://example.test", strings.Repeat("а", 49)} {
		c.Payload, err = json.Marshal(p.Label{Template: "test", Caption: caption})
		require.NoError(t, err)
		_, err = c.ComputeFingerprint()
		require.Error(t, err)
	}
	c.Payload = json.RawMessage(`{"template":"test","caption":"a","copies":2}`)
	_, err = c.ComputeFingerprint()
	require.Error(t, err)
}

func TestResult(t *testing.T) {
	label, status := claim(t, "label"), claim(t, "status")
	prior := p.Prior{PhysicalID: "EMU-01", CanProveNoCall: true, Journal: p.Journal{ID: id.MustParse("01942063-1250-7daa-8be3-f41e3e3b0031"), Sequence: 17}}
	for _, tt := range []struct {
		name string
		c    p.Claim
		want string
	}{
		{"status-result", status, p.Succeeded}, {"label-result", label, p.Succeeded},
		{"not-started", label, p.NotStarted}, {"incomplete", label, p.Uncertain}, {"lost-reply", label, p.Uncertain},
	} {
		result, err := p.DecodeResult(sample(t, tt.name), tt.c, prior)
		require.NoError(t, err)
		require.Equal(t, tt.want, result.Outcome)
	}
	for _, bad := range []p.Prior{
		{}, {Journal: prior.Journal}, {CanProveNoCall: true, Journal: p.Journal{ID: id.New(), Sequence: 17}},
		{CanProveNoCall: true, Journal: p.Journal{ID: prior.Journal.ID, Sequence: 18}},
	} {
		_, err := p.DecodeResult(sample(t, "not-started"), label, bad)
		require.Error(t, err)
	}
	_, err := p.DecodeResult(sample(t, "status-result"), status, p.Prior{PhysicalID: "replacement"})
	require.Error(t, err)
	_, err = p.DecodeResult(sample(t, "label-result"), status, prior)
	require.Error(t, err)
	for _, tt := range []struct{ from, to string }{
		{"spool_accepted", "unknown"}, {"succeeded", "not_started"}, {"succeeded", "failed"},
		{label.Fingerprint, status.Fingerprint}, {label.AttemptID.String(), id.New().String()},
	} {
		data := bytes.Replace(sample(t, "label-result"), []byte(tt.from), []byte(tt.to), 1)
		_, err = p.DecodeResult(data, label, prior)
		require.Error(t, err)
	}
	raw := sample(t, "cancel")
	for _, value := range []string{"true", "false", "null"} {
		msg, err := p.DecodeRenewal(bytes.Replace(raw, []byte("true"), []byte(value), 1), label.Attempt)
		if value == "null" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, value == "true", *msg.CancelRequested)
	}
	_, err = p.DecodeRenewal(raw, status.Attempt)
	require.Error(t, err)
}

func TestOperationLimits(t *testing.T) {
	for _, tt := range []struct {
		op          string
		start, call time.Duration
	}{
		{p.DeviceStatus, 30 * time.Second, 5 * time.Second},
		{p.LabelPrint, 2 * time.Minute, 15 * time.Second},
	} {
		start, call, err := p.Limits(tt.op)
		require.NoError(t, err)
		require.Equal(t, tt.start, start)
		require.Equal(t, tt.call, call)
	}
	_, _, err := p.Limits("unknown")
	require.Error(t, err)
	c := claim(t, "status")
	c.LeaseToken = strings.Repeat("x", 31) + "!"
	data, err := json.Marshal(c)
	require.NoError(t, err)
	_, err = p.DecodeClaim(data, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	require.Error(t, err)
}

func TestOutcomeMatrix(t *testing.T) {
	status, label := claim(t, "status"), claim(t, "label")
	for _, tt := range []struct {
		claim               p.Claim
		outcome, code, body string
		accepted            bool
	}{
		{status, p.Failed, p.Timeout, "", true},
		{status, p.Failed, p.Unavailable, "", true},
		{status, p.Failed, p.Rejected, "", false},
		{status, p.Uncertain, p.Timeout, "", false},
		{status, p.Succeeded, p.StatusRead, `{"state":"ready"}`, false},
		{label, p.Failed, p.Timeout, "", false},
		{label, p.Failed, p.Rejected, "", true},
		{label, p.Uncertain, p.Timeout, "", true},
		{label, p.Uncertain, p.Rejected, "", false},
		{label, p.NotStarted, p.StartLost, "", false},
		{label, p.Succeeded, p.SpoolAccepted, `{"spoolId":"id","command":"unexpected"}`, false},
		{label, "cancelled", p.Cancelled, "", false},
	} {
		r := p.Result{Attempt: tt.claim.Attempt, Outcome: tt.outcome, Code: tt.code}
		if tt.body != "" {
			r.Result = json.RawMessage(tt.body)
		}
		data, err := json.Marshal(r)
		require.NoError(t, err)
		_, err = p.DecodeResult(data, tt.claim, p.Prior{})
		require.Equal(t, tt.accepted, err == nil, "%s %s %s", tt.claim.Operation, tt.outcome, tt.code)
	}
	_, err := p.DecodeResult([]byte("{"), label, p.Prior{})
	require.Error(t, err)
}
