package delivery

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/urlsafe"
)

const (
	_messageTimeout = 10 * time.Second
	_fileTimeout    = 60 * time.Second
)

// safeTransportError keeps the original cause available to errors.Is without
// formatting error values that may contain a request URL or header value.
type safeTransportError struct {
	message string
	cause   error
}

func (e *safeTransportError) Error() string { return e.message }
func (e *safeTransportError) Unwrap() error { return e.cause }

func transportError(err error) error {
	cause := err
	operation := "HTTP request"
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		operation = urlErr.Op
		err = urlErr.Err
	}
	reason := "transport failure"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		reason = "context deadline exceeded"
	case errors.Is(err, context.Canceled):
		reason = "context canceled"
	case strings.Contains(err.Error(), "invalid control character"):
		reason = "invalid control character in URL"
	case strings.Contains(err.Error(), "invalid header"):
		reason = "invalid HTTP header"
	default:
		var netErr *net.OpError
		var dnsErr *net.DNSError
		var syscallErr syscall.Errno
		var certErr *tls.CertificateVerificationError
		var hostnameErr x509.HostnameError
		switch {
		case errors.As(err, &dnsErr):
			reason = "DNS resolution failed"
		case errors.As(err, &certErr), errors.As(err, &hostnameErr):
			reason = "TLS certificate verification failed"
		case errors.As(err, &syscallErr):
			reason = syscallErr.Error()
		case errors.As(err, &netErr):
			reason = netErr.Op + ": network failure"
		case errors.Is(err, io.EOF):
			reason = "unexpected end of connection"
		}
	}
	return &safeTransportError{message: operation + ": " + reason, cause: cause}
}

type httpResponse struct {
	status int
	body   []byte
	header http.Header
}

// retryBudget belongs to a single Deliver, including every file upload.
type retryBudget struct {
	waited time.Duration
	now    func() time.Time
	wait   func(context.Context, time.Duration) error
}

func newRetryBudget() *retryBudget {
	return &retryBudget{now: time.Now, wait: waitForRetry}
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func (b *retryBudget) delay(response httpResponse, provider string) (time.Duration, bool) {
	if value := response.header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
			if seconds >= 0 && seconds <= 10 {
				return time.Duration(seconds) * time.Second, true
			}
			return 0, false
		}
		if date, err := http.ParseTime(value); err == nil {
			return max(0, date.Sub(b.now())), true
		}
	}
	switch provider {
	case "rocketchat":
		if millis, err := strconv.ParseInt(response.header.Get("X-RateLimit-Reset"), 10, 64); err == nil && millis > 0 {
			return max(0, time.UnixMilli(millis).Sub(b.now())), true
		}
	case "telegram":
		var body struct {
			Parameters struct {
				RetryAfter int64 `json:"retry_after"`
			} `json:"parameters"`
		}
		if json.Unmarshal(response.body, &body) == nil && body.Parameters.RetryAfter > 0 && body.Parameters.RetryAfter <= 10 {
			return time.Duration(body.Parameters.RetryAfter) * time.Second, true
		}
	}
	return 0, false
}

func (b *retryBudget) post(ctx context.Context, client *http.Client, provider, address string, headers http.Header, body []byte) (httpResponse, error) {
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
		if err != nil {
			return httpResponse{}, transportError(err)
		}
		req.Header = headers.Clone()
		resp, err := client.Do(req)
		if err != nil {
			return httpResponse{}, transportError(err)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err != nil {
			return httpResponse{}, transportError(err)
		}
		result := httpResponse{status: resp.StatusCode, body: data, header: resp.Header}
		if result.status != http.StatusTooManyRequests || attempt == 3 {
			return result, nil
		}
		delay, known := b.delay(result, provider)
		if !known || delay > 10*time.Second || b.waited+delay > 20*time.Second {
			return result, nil
		}
		if err := b.wait(ctx, delay); err != nil {
			return httpResponse{}, err
		}
		b.waited += delay
	}
}

func successful(status int) bool { return status >= 200 && status < 300 }

func responseText(value, secret string, limit int) string {
	if secret != "" {
		value = strings.ReplaceAll(value, secret, "[redacted]")
	}
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

type urlResolver func(context.Context, string, string) (*urlsafe.ResolvedURL, error)
type pinnedClientFactory func(*urlsafe.ResolvedURL, time.Duration) *http.Client

func automationResolver(hosts map[string]struct{}) urlResolver {
	return func(ctx context.Context, address, field string) (*urlsafe.ResolvedURL, error) {
		return urlsafe.ResolveAutomationURLContext(ctx, address, field, hosts)
	}
}

func newPinnedAutomationWebhookClient(resolved *urlsafe.ResolvedURL, timeout time.Duration) *http.Client {
	port := resolved.Parsed.Port()
	if port == "" {
		port = "443"
	}
	pinnedAddr := net.JoinHostPort(resolved.ResolvedIP, port)
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: rejectRedirect,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, pinnedAddr)
			},
			TLSClientConfig:       &tls.Config{ServerName: resolved.Host, MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2:     true,
			DisableKeepAlives:     true,
			TLSHandshakeTimeout:   5 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
	}
}

func rejectRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

func jsonHeaders() http.Header {
	return http.Header{"Content-Type": {"application/json"}}
}

func postJSON(ctx context.Context, budget *retryBudget, client *http.Client, provider, address string, headers http.Header, value any) (httpResponse, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return httpResponse{}, fmt.Errorf("marshal message: %w", err)
	}
	return budget.post(ctx, client, provider, address, headers, body)
}
