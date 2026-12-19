package delivery

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/urlsafe"
)

func rocketForServer(server *httptest.Server) *RocketChatAdapter {
	a := NewRocketChatAdapter(nil)
	a.resolveURL = localResolver(server)
	a.clientFactory = localPinnedClient(server)
	return a
}

func TestRocketChatPostsMessage(t *testing.T) {
	tests := []struct {
		name   string
		suffix string
		status int
		body   string
		want   string
	}{
		{"success", "", 200, `{"success":true}`, ""},
		{"trailing slash", "/", 201, `{"success":true}`, ""},
		{"API failure", "", 200, `{"success":false,"errorType":"error-room"}`, "error-room"},
		{"bad request", "", 400, `{"success":false,"error":"` + _testToken + strings.Repeat("x", 400) + `"}`, "[redacted]"},
		{"server error", "", 500, `{"success":true}`, "HTTP 500"},
		{"invalid JSON", "", 200, _testToken, "invalid JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/chat/api/v1/chat.postMessage", r.URL.Path)
				require.Equal(t, _testToken, r.Header.Get("X-Auth-Token"))
				require.Equal(t, "user", r.Header.Get("X-User-Id"))
				require.Equal(t, map[string]any{"roomId": "room", "text": "text"}, readJSON(t, r))
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			err := rocketForServer(server).Deliver(t.Context(), map[string]any{"room_id": "room"}, map[string]any{"base_url": server.URL + "/chat" + tt.suffix, "user_id": "user"}, []byte(_testToken), automation.Message{Text: "text", HTML: "<html>"}, nil)
			if tt.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "chat.postMessage")
				require.ErrorContains(t, err, tt.want)
				require.NotContains(t, err.Error(), _testToken)
				require.LessOrEqual(t, len([]rune(strings.TrimPrefix(err.Error(), "rocketchat chat.postMessage: HTTP 400: "))), 300)
			}
		})
	}
}

func TestRocketChatUploadsFile(t *testing.T) {
	files := []automation.Attachment{
		{FileName: "one.xlsx", MimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Data: []byte("first")},
		{FileName: "two.csv", MimeType: "text/csv", Data: []byte("second")},
	}
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "second upload fails"}[fail], func(t *testing.T) {
			var calls []string
			uploads := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, _testToken, r.Header.Get("X-Auth-Token"))
				require.Equal(t, "user", r.Header.Get("X-User-Id"))
				path := r.URL.EscapedPath()
				calls = append(calls, path)
				switch path {
				case "/api/v1/rooms.media/room%2Fid":
					reader, err := r.MultipartReader()
					require.NoError(t, err)
					part, err := reader.NextPart()
					require.NoError(t, err)
					require.Equal(t, "file", part.FormName())
					require.Equal(t, files[uploads].FileName, part.FileName())
					require.Equal(t, files[uploads].MimeType, part.Header.Get("Content-Type"))
					data, err := io.ReadAll(part)
					require.NoError(t, err)
					require.Equal(t, files[uploads].Data, data)
					uploads++
					if fail && uploads == 2 {
						_, _ = io.WriteString(w, `{"success":false,"error":"upload failed"}`)
						return
					}
					if uploads == 1 {
						_, _ = io.WriteString(w, `{"success":true,"file":{"_id":"file/1"}}`)
					} else {
						_, _ = io.WriteString(w, `{"success":true,"file":{"_id":"file/2"}}`)
					}
				case "/api/v1/rooms.mediaConfirm/room%2Fid/file%2F1":
					require.Equal(t, 2, uploads)
					require.Equal(t, map[string]any{"msg": "text"}, readJSON(t, r))
					_, _ = io.WriteString(w, `{"success":true}`)
				case "/api/v1/rooms.mediaConfirm/room%2Fid/file%2F2":
					require.Equal(t, map[string]any{}, readJSON(t, r))
					_, _ = io.WriteString(w, `{"success":true}`)
				default:
					t.Errorf("unexpected path %s", path)
				}
			}))
			defer server.Close()
			err := rocketForServer(server).Deliver(t.Context(), map[string]any{"room_id": "room/id"}, map[string]any{"base_url": server.URL, "user_id": "user"}, []byte(_testToken), automation.Message{Text: "text"}, files)
			want := []string{"/api/v1/rooms.media/room%2Fid", "/api/v1/rooms.media/room%2Fid"}
			if fail {
				require.ErrorContains(t, err, "upload failed")
			} else {
				require.NoError(t, err)
				want = append(want, "/api/v1/rooms.mediaConfirm/room%2Fid/file%2F1", "/api/v1/rooms.mediaConfirm/room%2Fid/file%2F2")
			}
			require.Equal(t, want, calls)
		})
	}
}

func TestRocketChatDoesNotFollowRedirects(t *testing.T) {
	calls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, "https://other.invalid/steal", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	a := rocketForServer(server)
	err := a.Deliver(t.Context(), map[string]any{"room_id": "room"}, map[string]any{"base_url": server.URL, "user_id": "user"}, []byte(_testToken), automation.Message{Text: "text"}, nil)
	require.ErrorContains(t, err, "HTTP 307")
	require.Equal(t, 1, calls)
	a = NewRocketChatAdapter(nil)
	a.clientFactory = func(_ *urlsafe.ResolvedURL, _ time.Duration) *http.Client {
		t.Fatal("unsafe URL reached client")
		return nil
	}
	for _, address := range []string{"http://example.com", "https://localhost", "https://10.0.0.1"} {
		require.Error(t, a.Deliver(t.Context(), map[string]any{"room_id": "room"}, map[string]any{"base_url": address, "user_id": "user"}, []byte(_testToken), automation.Message{Text: "text"}, nil))
	}
}
