// Package agent implements the standalone equipment client. It has no
// tenant database, web server, configuration or ERP bootstrap dependency.
package agent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

const Version = "0.2.0"

var (
	ErrAddress      = errors.New("укажите доверенный HTTPS-адрес без пути, параметров и учётных данных")
	ErrProtocol     = errors.New("несовместимый ответ сервера оборудования")
	ErrUnauthorized = errors.New("сервер отклонил удостоверение агента")
	ErrNetwork      = errors.New("сервер оборудования недоступен")
	ErrTLS          = errors.New("не удалось проверить сертификат сервера")
)

type retryLater struct{ delay time.Duration }

func (retryLater) Error() string {
	return "сервер временно ограничил запросы"
}

type Client struct {
	origin string
	tenant id.ID
	http   *http.Client
}

var dnsLabel = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")

func validHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// NewClient pins one origin for the lifetime of the binding. Nil roots
// select the OS trust store. No credentials follow a redirect or proxy.
func NewClient(origin string, tenant id.ID, roots *x509.CertPool) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || !validHost(u.Hostname()) || u.Opaque != "" ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || strings.ContainsAny(origin, "?#\\") || strings.HasSuffix(u.Host, ":") || id.IsNil(tenant) {
		return nil, ErrAddress
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, ErrAddress
		}
	}
	tr := &http.Transport{ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second}
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	tr.TLSHandshakeTimeout = 8 * time.Second
	return &Client{origin: "https://" + strings.ToLower(u.Host), tenant: tenant, http: &http.Client{
		Transport: tr, Timeout: 35 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) post(ctx context.Context, path, authorization string, body, out any, status int) error {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil || len(data) > p.MaxMessageBytes {
			return ErrProtocol
		}
	}
	if path != "wait" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+"/api/v1/equipment-agent/"+path, bytes.NewReader(data))
	if err != nil {
		return ErrAddress
	}
	req.Header.Set("X-Tenant-ID", c.tenant.String())
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Metapus-Agent/"+Version)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return ErrTLS
		}
		return ErrNetwork
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != status {
		switch {
		case path == "wait" && resp.StatusCode == http.StatusOK:
			return errSignal
		case path == "claim" && resp.StatusCode == http.StatusNoContent:
			return errEmpty
		case (path == "claim" || strings.HasPrefix(path, "attempts/")) && (resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound):
			return errDeclined
		case resp.StatusCode == 401:
			return ErrUnauthorized
		case resp.StatusCode == 429 || resp.StatusCode == 503:
			return retryLater{retryAfter(resp.Header.Get("Retry-After"), time.Now())}
		case resp.StatusCode >= 500 || resp.StatusCode == 408:
			return ErrNetwork
		default:
			return ErrProtocol
		}
	}
	if out == nil {
		return nil
	}
	reply, err := io.ReadAll(io.LimitReader(resp.Body, p.MaxMessageBytes+1))
	if err != nil {
		return ErrNetwork
	}
	if len(reply) > p.MaxMessageBytes || json.UnmarshalStrict(reply, out) != nil {
		return ErrProtocol
	}
	return nil
}

func retryAfter(raw string, now time.Time) time.Duration {
	if n, err := strconv.ParseUint(raw, 10, 31); err == nil {
		return time.Duration(n) * time.Second
	}
	if date, err := http.ParseTime(raw); err == nil {
		return max(0, date.Sub(now))
	}
	return 0
}

func (c *Client) inventory(ctx context.Context, token string, devices []p.Discovery) error {
	return c.post(ctx, "inventory", "Agent "+token, p.Inventory{ProtocolVersion: p.ProtocolVersion, Devices: devices}, nil, 204)
}

func (c *Client) wait(ctx context.Context, token string) error {
	return c.post(ctx, "wait", "Agent "+token, p.WaitRequest{AgentVersion: Version}, nil, 204)
}
