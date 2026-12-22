package jsoncodec

import (
	"bytes"
	"compress/gzip"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestListCompression(t *testing.T) {
	payload := map[string]string{"value": strings.Repeat("data", 2048)}
	tests := []struct {
		name, path, accept, method string
		small, gzip                bool
	}{
		{"gzip", "/list?limit=100", "gzip", "GET", false, true},
		{"identity", "/list", "identity", "GET", false, false},
		{"quality zero", "/list", "*;q=1, gzip;q=0", "GET", false, false},
		{"wildcard", "/list", "br, *;q=.5", "GET", false, true},
		{"invalid quality", "/list", "gzip;q=NaN", "GET", false, false},
		{"small", "/list", "gzip", "GET", true, false},
		{"filter", "/list?filter=x", "gzip", "GET", false, false},
		{"search", "/list?search=x", "gzip", "GET", false, false},
		{"post", "/list", "gzip", "POST", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(tt.method, tt.path, nil)
			c.Request.Header.Set("Accept-Encoding", tt.accept)
			c.Header("Vary", "Origin")
			var value any = payload
			if tt.small {
				value = map[string]string{"value": "data"}
			}
			WriteList(c, value)
			want, err := Marshal(value)
			require.NoError(t, err)
			require.Equal(t, 200, rec.Code)
			require.Contains(t, rec.Header().Values("Vary"), "Origin")
			require.Contains(t, rec.Header().Values("Vary"), "Accept-Encoding")
			body := rec.Body.Bytes()
			if tt.gzip {
				require.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
				zr, err := gzip.NewReader(bytes.NewReader(body))
				require.NoError(t, err)
				body, err = io.ReadAll(zr)
				require.NoError(t, err)
				require.NoError(t, zr.Close())
			} else {
				require.Empty(t, rec.Header().Get("Content-Encoding"))
			}
			require.JSONEq(t, string(want), string(body))
		})
	}
}

func TestListCompressionExcludedResponses(t *testing.T) {
	for _, name := range []string{"Range", "Upgrade", "Cache-Control", "Content-Encoding", "Content-Disposition"} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/list", nil)
			c.Request.Header.Set("Accept-Encoding", "gzip")
			switch name {
			case "Range":
				c.Request.Header.Set(name, "bytes=0-100")
			case "Upgrade":
				c.Request.Header.Set(name, "websocket")
			case "Cache-Control":
				c.Header(name, "private, no-transform")
			case "Content-Encoding":
				c.Header(name, "br")
			case "Content-Disposition":
				c.Header(name, "attachment")
			}
			WriteList(c, map[string]string{"value": strings.Repeat("data", 2048)})
			require.NotEqual(t, "gzip", rec.Header().Get("Content-Encoding"))
		})
	}
	// Errors and bodyless/streaming responses use their ordinary renderers.
	router := gin.New()
	router.GET("/error", func(c *gin.Context) { c.JSON(400, map[string]string{"message": strings.Repeat("data", 2048)}) })
	router.GET("/empty", func(c *gin.Context) { c.Status(204) })
	router.GET("/unchanged", func(c *gin.Context) { c.Status(304) })
	router.GET("/events", func(c *gin.Context) { c.Data(200, "text/event-stream", []byte("data: "+strings.Repeat("x", 8192))) })
	for _, path := range []string{"/error", "/empty", "/unchanged", "/events"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Empty(t, rec.Header().Get("Content-Encoding"))
		if path == "/empty" || path == "/unchanged" {
			require.Empty(t, rec.Body.String())
		}
	}
}

func BenchmarkListEncoding(b *testing.B) {
	gin.SetMode(gin.TestMode)
	var page jsontext.Value
	if path := os.Getenv("METAPUS_LIST_PROFILE_PAGE"); path != "" {
		data, err := os.ReadFile(path)
		require.NoError(b, err)
		page = jsontext.Value(data)
	}
	for _, size := range []int{1024, 4096, 16384, 116000} {
		value := jsontext.Value(fmt.Sprintf(`{"items":[{"name":%q}]}`, strings.Repeat("Номенклатура A-123 ", size/30)))
		if size == 116000 && page != nil {
			value = page
		}
		for _, accept := range []string{"identity", "gzip"} {
			b.Run(fmt.Sprintf("%d/%s", size, accept), func(b *testing.B) {
				router := gin.New()
				router.GET("/list", func(c *gin.Context) { WriteList(c, value) })
				req := httptest.NewRequest(http.MethodGet, "/list?limit=100", nil)
				req.Header.Set("Accept-Encoding", accept)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				wire := rec.Body.Len()
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					router.ServeHTTP(httptest.NewRecorder(), req)
				}
				b.ReportMetric(float64(wire), "wire-B")
			})
		}
	}
}

// Export the actual Gin list response pair for the proxy check.
func TestListWireFixture(t *testing.T) {
	dir := os.Getenv("METAPUS_LIST_WIRE_DIR")
	if dir == "" {
		t.Skip("opt-in wire fixture")
	}
	page, err := os.ReadFile(os.Getenv("METAPUS_LIST_PROFILE_PAGE"))
	require.NoError(t, err)
	router := gin.New()
	router.GET("/api/v1/list", func(c *gin.Context) { WriteList(c, jsontext.Value(page)) })
	for _, encoding := range []string{"identity", "gzip"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/list", nil)
		req.Header.Set("Accept-Encoding", encoding)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code)
		require.NoError(t, os.WriteFile(dir+"/"+encoding, rec.Body.Bytes(), 0600))
		t.Logf("%s bytes=%d headers=%v", encoding, rec.Body.Len(), rec.Header())
	}
}
