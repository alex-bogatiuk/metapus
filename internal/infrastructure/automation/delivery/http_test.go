package delivery

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/urlsafe"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransportErrorsHideSecrets(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("unexpected request with invalid token")
	}))
	defer server.Close()
	tests := []struct {
		name         string
		build        func(*http.Client) automation.Adapter
		dest, config map[string]any
		files        []automation.Attachment
	}{
		{"telegram message", func(c *http.Client) automation.Adapter {
			a := NewTelegramAdapter()
			a.baseURL = server.URL
			a.client = c
			return a
		}, map[string]any{"chat_id": 1}, nil, nil},
		{"telegram file", func(c *http.Client) automation.Adapter {
			a := NewTelegramAdapter()
			a.baseURL = server.URL
			a.fileClient = c
			return a
		}, map[string]any{"chat_id": 1}, nil, []automation.Attachment{{FileName: "file", Data: []byte("data")}}},
		{"webhook", func(c *http.Client) automation.Adapter {
			a := NewWebhookAdapter(nil)
			a.resolveURL = localResolver(server)
			a.clientFactory = func(*urlsafe.ResolvedURL, time.Duration) *http.Client { return c }
			return a
		}, map[string]any{"url": server.URL}, nil, nil},
		{"slack", func(c *http.Client) automation.Adapter { a := slackForServer(server); a.client = c; return a }, map[string]any{"channel_id": "C123"}, nil, nil},
		{"rocketchat", func(c *http.Client) automation.Adapter {
			a := rocketForServer(server)
			a.clientFactory = func(*urlsafe.ResolvedURL, time.Duration) *http.Client { return c }
			return a
		}, map[string]any{"room_id": "room"}, map[string]any{"base_url": server.URL, "user_id": "user"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, cause := range []error{
				&net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 123}, Err: syscall.ECONNREFUSED},
				context.DeadlineExceeded,
			} {
				client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, cause })}
				err := tt.build(client).Deliver(t.Context(), tt.dest, tt.config, []byte(_testToken), automation.Message{Text: "test"}, tt.files)
				require.ErrorIs(t, err, cause)
				require.NotContains(t, err.Error(), _testToken)
				require.NotContains(t, err.Error(), server.URL)
				require.NotContains(t, err.Error(), "127.0.0.1")
				if cause == context.DeadlineExceeded {
					require.ErrorContains(t, err, "deadline exceeded")
				} else {
					require.ErrorContains(t, err, "connection refused")
				}
			}
			err := tt.build(server.Client()).Deliver(t.Context(), tt.dest, tt.config, []byte(_testToken+"\n"), automation.Message{Text: "test"}, tt.files)
			require.ErrorContains(t, err, "invalid")
			require.NotContains(t, err.Error(), _testToken)
			require.NotContains(t, err.Error(), server.URL)
		})
	}
}

func TestRateLimitWaitIsBounded(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name, provider, header, value, body string
		file                                bool
		wantWait                            time.Duration
	}{
		{"seconds", "slack", "Retry-After", "2", "", false, 2 * time.Second},
		{"webhook seconds", "webhook", "Retry-After", "2", "", false, 2 * time.Second},
		{"date", "slack", "Retry-After", now.Add(3 * time.Second).Format(http.TimeFormat), "", false, 3 * time.Second},
		{"rocket reset", "rocketchat", "X-RateLimit-Reset", strconv.FormatInt(now.Add(4*time.Second).UnixMilli(), 10), "", false, 4 * time.Second},
		{"telegram message", "telegram", "", "", `{"parameters":{"retry_after":5}}`, false, 5 * time.Second},
		{"telegram document", "telegram", "", "", `{"parameters":{"retry_after":6}}`, true, 6 * time.Second},
		{"too long", "slack", "Retry-After", "11", "", false, 0},
		{"too long date", "slack", "Retry-After", now.Add(11 * time.Second).Format(http.TimeFormat), "", false, 0},
		{"too long rocket reset", "rocketchat", "X-RateLimit-Reset", strconv.FormatInt(now.Add(11*time.Second).UnixMilli(), 10), "", false, 0},
		{"unknown", "slack", "", "", "", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var waits []time.Duration
			budget := newRetryBudget()
			budget.now = func() time.Time { return now }
			budget.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
			calls := 0
			var initial []byte
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				data, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.NotEmpty(t, data)
				require.NotContains(t, string(data), "<html>unused</html>")
				if calls == 1 {
					initial = data
					if tt.header != "" {
						w.Header().Set(tt.header, tt.value)
					}
					w.WriteHeader(429)
					_, _ = io.WriteString(w, tt.body)
					return
				}
				require.Equal(t, initial, data)
				_, _ = io.WriteString(w, `{"ok":true,"success":true}`)
			}))
			defer server.Close()
			msg := automation.Message{Text: "test", Subject: "Report", HTML: "<html>unused</html>"}
			var err error
			switch tt.provider {
			case "slack":
				a := slackForServer(server)
				a.newBudget = func() *retryBudget { return budget }
				err = a.Deliver(t.Context(), map[string]any{"channel_id": "C123"}, nil, []byte(_testToken), msg, nil)
			case "webhook":
				a := NewWebhookAdapter(nil)
				a.resolveURL = localResolver(server)
				a.clientFactory = localPinnedClient(server)
				a.newBudget = func() *retryBudget { return budget }
				err = a.Deliver(t.Context(), map[string]any{"url": server.URL}, nil, []byte(_testToken), msg, nil)
			case "rocketchat":
				a := rocketForServer(server)
				a.newBudget = func() *retryBudget { return budget }
				err = a.Deliver(t.Context(), map[string]any{"room_id": "room"}, map[string]any{"base_url": server.URL, "user_id": "user"}, []byte(_testToken), msg, nil)
			case "telegram":
				a := NewTelegramAdapter()
				a.baseURL = server.URL
				a.client = server.Client()
				a.fileClient = server.Client()
				a.newBudget = func() *retryBudget { return budget }
				var files []automation.Attachment
				if tt.file {
					files = []automation.Attachment{{FileName: "file", Data: []byte("data")}}
				}
				err = a.Deliver(t.Context(), map[string]any{"chat_id": 1}, nil, []byte(_testToken), msg, files)
			}
			if tt.wantWait == 0 {
				require.Error(t, err)
				require.Empty(t, waits)
				require.Equal(t, 1, calls)
			} else {
				require.NoError(t, err)
				require.Equal(t, []time.Duration{tt.wantWait}, waits)
				require.Equal(t, 2, calls)
			}
		})
	}
	t.Run("cumulative budget and attempt limit", func(t *testing.T) {
		budget := newRetryBudget()
		var waits []time.Duration
		budget.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
		calls := 0
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Equal(t, []byte("data"), body)
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"10"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
		result, err := budget.post(t.Context(), client, "slack", "https://example.com", jsonHeaders(), []byte("data"))
		require.NoError(t, err)
		require.Equal(t, 429, result.status)
		require.Equal(t, 3, calls)
		require.Equal(t, []time.Duration{10 * time.Second, 10 * time.Second}, waits)
		result, err = budget.post(t.Context(), client, "slack", "https://example.com", jsonHeaders(), []byte("data"))
		require.NoError(t, err)
		require.Equal(t, 429, result.status)
		require.Equal(t, 4, calls)
		require.Len(t, waits, 2)
	})
	t.Run("cumulative budget across documents", func(t *testing.T) {
		budget := newRetryBudget()
		var waits []time.Duration
		budget.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
		calls := 0
		a := NewTelegramAdapter()
		a.newBudget = func() *retryBudget { return budget }
		a.fileClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.NotEmpty(t, body)
			switch calls {
			case 1, 2:
				require.Contains(t, string(body), "first.xlsx")
				return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"parameters":{"retry_after":10}}`))}, nil
			case 3:
				require.Contains(t, string(body), "first.xlsx")
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
			default:
				require.Contains(t, string(body), "second.xlsx")
				return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"parameters":{"retry_after":1}}`))}, nil
			}
		})}
		err := a.Deliver(t.Context(), map[string]any{"chat_id": 1}, nil, []byte(_testToken), automation.Message{Text: "test"}, []automation.Attachment{
			{FileName: "first.xlsx", Data: []byte("first")},
			{FileName: "second.xlsx", Data: []byte("second")},
		})
		require.ErrorContains(t, err, "429")
		require.Equal(t, 4, calls)
		require.Equal(t, []time.Duration{10 * time.Second, 10 * time.Second}, waits)
	})
	t.Run("cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		budget := newRetryBudget()
		budget.wait = func(ctx context.Context, d time.Duration) error { cancel(); return waitForRetry(ctx, d) }
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"10"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
		_, err := budget.post(ctx, client, "slack", "https://example.com", jsonHeaders(), []byte("data"))
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestEmailRecipients(t *testing.T) {
	for _, to := range []any{"a@x.com, b@x.com", []any{"a@x.com", "b@x.com"}, []string{"a@x.com", "b@x.com"}} {
		for _, port := range []any{"465", "0465", 465, float64(465)} {
			t.Run(fmt.Sprintf("%T/%T", to, port), func(t *testing.T) {
				a := NewEmailAdapter()
				a.send = func(_ context.Context, host, smtpPort, from, password string, recipients []string, _ string) error {
					require.Equal(t, "465", smtpPort)
					require.Equal(t, []string{"a@x.com", "b@x.com"}, recipients)
					return nil
				}
				require.NoError(t, a.Deliver(t.Context(), map[string]any{"to": to}, map[string]any{"smtp_host": "smtp.example.com", "from": "no@x.com", "smtp_port": port}, nil, automation.Message{Text: "text"}, nil))
			})
		}
	}
}

func TestEmailSendsHTMLReport(t *testing.T) {
	for _, tt := range []struct {
		name   string
		msg    automation.Message
		config string
		want   []string
		absent string
		files  []automation.Attachment
	}{
		{"report", automation.Message{Subject: "Report", Text: "plain", HTML: "<html>body</html>"}, "", []string{"Subject: Report", "Content-Type: text/html;", "<html>body</html>"}, "plain", nil},
		{"report attachment", automation.Message{Subject: "Report", Text: "plain", HTML: "<html>body</html>"}, "text/plain", []string{"Subject: Report", "Content-Type: text/html;", "<html>body</html>", "Content-Type: multipart/mixed;", "filename=report.xlsx"}, "plain", []automation.Attachment{{FileName: "report.xlsx", Data: []byte("report")}}},
		{"plain", automation.Message{Text: "Title\nBody"}, "", []string{"Subject: Title", "Content-Type: text/plain;", "Body"}, "<html>", nil},
		{"configured", automation.Message{Text: "Title\n<b>Body</b>"}, "text/html", []string{"Subject: Title", "Content-Type: text/html;", "<b>Body</b>"}, "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := NewEmailAdapter()
			a.send = func(_ context.Context, _, _, _, _ string, _ []string, body string) error {
				for _, want := range tt.want {
					require.Contains(t, body, want)
				}
				if tt.absent != "" {
					require.NotContains(t, body, tt.absent)
				}
				return nil
			}
			require.NoError(t, a.Deliver(t.Context(), map[string]any{"to": "a@x.com"}, map[string]any{"smtp_host": "smtp.example.com", "from": "no@x.com", "content_type": tt.config}, nil, tt.msg, tt.files))
		})
	}
}

func TestTelegramDocumentChatID(t *testing.T) {
	tests := []struct {
		name string
		give any
		want string
	}{
		{"float64", float64(-1001234567890), "-1001234567890"},
		{"int", int(-123456789), "-123456789"},
		{"int64", int64(-1001234567890), "-1001234567890"},
		{"JSON number", json.Number("-1001234567890"), "-1001234567890"},
		{"string ID", "-1001234567890", "-1001234567890"},
		{"string chat name", "@chat_name", "@chat_name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/bot"+_testToken+"/sendDocument", r.URL.Path)
				require.NoError(t, r.ParseMultipartForm(1<<20))
				require.Equal(t, tt.want, r.FormValue("chat_id"))
				file, header, err := r.FormFile("document")
				require.NoError(t, err)
				defer func() { _ = file.Close() }()
				require.Equal(t, "report.xlsx", header.Filename)
				data, err := io.ReadAll(file)
				require.NoError(t, err)
				require.Equal(t, []byte("report"), data)
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer server.Close()
			adapter := NewTelegramAdapter()
			adapter.baseURL = server.URL
			adapter.fileClient = server.Client()
			require.NoError(t, adapter.Deliver(t.Context(), map[string]any{"chat_id": tt.give}, nil, []byte(_testToken), automation.Message{Text: "report"}, []automation.Attachment{{FileName: "report.xlsx", Data: []byte("report")}}))
		})
	}
}
