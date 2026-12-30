package agent

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

type memoryStore map[string]string

func (v memoryStore) Load(k string) (string, error) {
	if b, ok := v[k]; ok {
		return b, nil
	}
	return "", ErrUnpaired
}
func (v memoryStore) Save(k, s string) error { v[k] = s; return nil }

func TestClientOriginAndRedirect(t *testing.T) {
	tid := id.New()
	for _, url := range []string{"http://localhost", "https://", "https://host:65536", "https://host/other", "https://user:secret@host", "https://host?key=value", "https://host#fragment", "https://host/%2f"} {
		_, err := NewClient(url, tid, nil)
		require.ErrorIs(t, err, ErrAddress)
	}
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			calls.Add(1)
			return
		}
		http.Redirect(w, r, "/redirect", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, tid, nil)
	require.NoError(t, err)
	defer client.Close()
	secret := freshKey()
	_, err = client.session(t.Context(), id.New(), secret)
	require.ErrorIs(t, err, ErrTLS)
	require.NotContains(t, err.Error(), secret)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	trusted, err := NewClient(server.URL, tid, roots)
	require.NoError(t, err)
	defer trusted.Close()
	_, err = trusted.session(t.Context(), id.New(), secret)
	require.ErrorIs(t, err, ErrProtocol)
	require.Zero(t, calls.Load())
	require.NotContains(t, err.Error(), secret)
	other, err := NewClient(server.URL, id.New(), roots)
	require.NoError(t, err)
	defer other.Close()
	require.NotEqual(t, trusted.Account(), other.Account())
}

func TestRecoverRotation(t *testing.T) {
	for _, committed := range []bool{false, true} {
		initial := binding{Pairing: id.New(), Agent: id.New(), Current: freshKey(), Next: freshKey()}
		valid := initial.Current
		if committed {
			valid = initial.Next
		}
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Installation "+initial.Agent.String()+"."+valid {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			wire, _ := json.Marshal(p.EquipmentSession{WorkplaceID: id.New(), ExpiresAt: time.Now().UTC().Add(time.Hour), Generation: 2, Token: "new-session"})
			_, _ = w.Write(wire)
		}))
		roots := x509.NewCertPool()
		roots.AddCert(server.Certificate())
		client, err := NewClient(server.URL, id.New(), roots)
		require.NoError(t, err)
		v := memoryStore{}
		require.NoError(t, client.save(v, initial))
		_, _, err = client.connect(t.Context(), v)
		require.NoError(t, err)
		saved, err := client.load(v)
		require.NoError(t, err)
		require.True(t, saved.Current == valid && saved.Next == "")
		client.Close()
		server.Close()
	}
}

func TestRateLimitAndCancel(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	require.Equal(t, 7*time.Second, retryAfter("7", now))
	require.Equal(t, time.Minute, retryAfter(now.Add(time.Minute).Format(http.TimeFormat), now))
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "300")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	client, err := NewClient(srv.URL, id.New(), roots)
	require.NoError(t, err)
	defer client.Close()
	vault := memoryStore{}
	require.NoError(t, client.save(vault, binding{Pairing: id.New(), Agent: id.New(), Current: freshKey()}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner := Runtime{API: client, Secrets: vault, Report: func(string) { cancel() }}
	require.ErrorIs(t, runner.Run(ctx), context.Canceled)
	require.Equal(t, int32(1), requests.Load())
	err = client.wait(t.Context(), "secret")
	var later retryLater
	require.True(t, errors.As(err, &later))
	require.Equal(t, 5*time.Minute, later.delay)
}
