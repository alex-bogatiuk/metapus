package delivery

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/urlsafe"
)

const _testToken = "xoxb-test-secret"

func readJSON(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
	return body
}

func localPinnedClient(server *httptest.Server) pinnedClientFactory {
	return func(resolved *urlsafe.ResolvedURL, timeout time.Duration) *http.Client {
		client := newPinnedAutomationWebhookClient(resolved, timeout)
		client.Transport.(*http.Transport).TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
		return client
	}
}

func localResolver(server *httptest.Server) urlResolver {
	return func(ctx context.Context, address, field string) (*urlsafe.ResolvedURL, error) {
		if strings.HasPrefix(address, server.URL+"/") || address == server.URL {
			u, err := url.Parse(address)
			return &urlsafe.ResolvedURL{Parsed: u, Host: u.Hostname(), ResolvedIP: u.Hostname()}, err
		}
		return urlsafe.ResolvePublicURLContext(ctx, address, field)
	}
}

func slackForServer(server *httptest.Server) *SlackAdapter {
	a := NewSlackAdapter()
	a.baseURL = server.URL
	client := *server.Client()
	client.CheckRedirect = rejectRedirect
	a.client = &client
	a.resolveURL = localResolver(server)
	a.clientFactory = localPinnedClient(server)
	return a
}

func TestSlackPostsMessage(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/chat.postMessage", r.URL.Path)
		require.Equal(t, "Bearer "+_testToken, r.Header.Get("Authorization"))
		require.Equal(t, map[string]any{"channel": "C0123", "text": "A &amp; B &lt;!channel&gt;"}, readJSON(t, r))
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	require.NoError(t, slackForServer(server).Deliver(t.Context(), map[string]any{"channel_id": "C0123"}, nil, []byte(_testToken), automation.Message{Text: "A & B <!channel>", HTML: "<html>"}, nil))
}

func TestSlackReportsAPIErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"API error", 200, `{"ok":false,"error":"not_in_channel"}`, "not_in_channel"},
		{"malformed", 200, "not JSON " + _testToken, "invalid JSON"},
		{"server error", 500, _testToken, "HTTP 500"},
		{"echoed secret", 200, `{"ok":false,"error":"` + _testToken + `"}`, "[redacted]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			err := slackForServer(server).Deliver(t.Context(), map[string]any{"channel_id": "C0123"}, nil, []byte(_testToken), automation.Message{Text: "test"}, nil)
			require.ErrorContains(t, err, "chat.postMessage")
			require.ErrorContains(t, err, tt.want)
			require.NotContains(t, err.Error(), _testToken)
		})
	}
}

func TestSlackUploadsFiles(t *testing.T) {
	files := []automation.Attachment{{FileName: "one.xlsx", Data: []byte("first")}, {FileName: "two.xlsx", Data: []byte("second")}}
	tests := []struct {
		name    string
		failure string
		want    []string
	}{
		{"success", "", []string{"get", "upload", "get", "upload", "complete"}},
		{"get error", "get", []string{"get"}},
		{"complete error", "complete", []string{"get", "upload", "get", "upload", "complete"}},
		{"redirect upload", "redirect", []string{"get", "upload"}},
		{"second upload failure", "upload", []string{"get", "upload", "get", "upload"}},
		{"HTTP URL", "http", []string{"get"}},
		{"private URL", "private", []string{"get"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			fileIndex := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/files.getUploadURLExternal":
					calls = append(calls, "get")
					require.Equal(t, "Bearer "+_testToken, r.Header.Get("Authorization"))
					require.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))
					require.NoError(t, r.ParseForm())
					require.Equal(t, files[fileIndex].FileName, r.Form.Get("filename"))
					require.Equal(t, fmt.Sprint(len(files[fileIndex].Data)), r.Form.Get("length"))
					if tt.failure == "get" {
						_, _ = io.WriteString(w, `{"ok":false,"error":"failed"}`)
						return
					}
					address := "https://" + r.Host + "/upload"
					if tt.failure == "http" {
						address = "http://" + r.Host + "/upload"
					}
					if tt.failure == "private" {
						address = "https://10.0.0.1/upload"
					}
					_, _ = fmt.Fprintf(w, `{"ok":true,"upload_url":%q,"file_id":"F%d"}`, address, fileIndex)
				case "/upload":
					calls = append(calls, "upload")
					require.Empty(t, r.Header.Get("Authorization"))
					data, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.Equal(t, files[fileIndex].Data, data)
					if tt.failure == "redirect" {
						http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
						return
					}
					fileIndex++
					if tt.failure == "upload" && fileIndex == 2 {
						w.WriteHeader(500)
					}
				case "/files.completeUploadExternal":
					calls = append(calls, "complete")
					require.Equal(t, "Bearer "+_testToken, r.Header.Get("Authorization"))
					require.Equal(t, map[string]any{
						"channel_id": "C0123", "initial_comment": "A &amp; B &lt;!channel&gt;",
						"files": []any{map[string]any{"id": "F0", "title": files[0].FileName}, map[string]any{"id": "F1", "title": files[1].FileName}},
					}, readJSON(t, r))
					if tt.failure == "complete" {
						_, _ = io.WriteString(w, `{"ok":false,"error":"failed"}`)
						return
					}
					_, _ = io.WriteString(w, `{"ok":true}`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer server.Close()
			err := slackForServer(server).Deliver(t.Context(), map[string]any{"channel_id": "C0123"}, nil, []byte(_testToken), automation.Message{Text: "A & B <!channel>"}, files)
			if tt.failure == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Equal(t, tt.want, calls)
		})
	}
}
