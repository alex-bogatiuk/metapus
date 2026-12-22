package jsoncodec

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// Large successful list responses are safe to encode at this boundary. The
// request can select rows and columns, but free-text searches and filter values
// are deliberately excluded from compression.
const listGzipThreshold = 4 * 1024

var listGzipWriters = sync.Pool{New: func() any {
	w, err := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	if err != nil {
		panic(err)
	}
	return w
}}

func WriteList(c *gin.Context, value any) {
	c.Render(http.StatusOK, listJSON{request: c.Request, value: value})
}

type listJSON struct {
	request *http.Request
	value   any
}

func (r listJSON) WriteContentType(w http.ResponseWriter) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
}

func (r listJSON) Render(w http.ResponseWriter) error {
	data, err := Marshal(r.value)
	if err != nil {
		return err
	}
	r.WriteContentType(w)
	header := w.Header()
	// Vary even on small / identity responses so intermediary cache entries
	// cannot mix different representations of the same list.
	if !headerContainsToken(header.Values("Vary"), "Accept-Encoding") && !headerContainsToken(header.Values("Vary"), "*") {
		header.Add("Vary", "Accept-Encoding")
	}
	if len(data) >= listGzipThreshold && mayCompressList(r.request, header) {
		var compressed bytes.Buffer
		writer := listGzipWriters.Get().(*gzip.Writer)
		writer.Reset(&compressed)
		_, writeErr := writer.Write(data)
		closeErr := writer.Close()
		writer.Reset(io.Discard)
		listGzipWriters.Put(writer)
		if writeErr == nil && closeErr == nil && compressed.Len() < len(data) {
			data = compressed.Bytes()
			header.Set("Content-Encoding", "gzip")
			header.Del("Content-Length")
		}
	}
	_, err = w.Write(data)
	return err
}

func mayCompressList(r *http.Request, header http.Header) bool {
	if r.Method != http.MethodGet || r.Header.Get("Range") != "" || r.Header.Get("Upgrade") != "" ||
		header.Get("Content-Encoding") != "" || header.Get("Content-Range") != "" || header.Get("Content-Disposition") != "" ||
		headerContainsToken(r.Header.Values("Cache-Control"), "no-transform") || headerContainsToken(header.Values("Cache-Control"), "no-transform") {
		return false
	}
	params := r.URL.Query()
	for key := range params {
		switch key {
		case "limit", "skipCount", "fields", "orderBy", "after", "before", "around", "includeDeleted", "parentId", "isFolder":
		default:
			return false
		}
	}
	return acceptsGzip(r.Header.Values("Accept-Encoding"))
}

func headerContainsToken(values []string, name string) bool {
	for _, line := range values {
		for _, token := range strings.Split(line, ",") {
			if strings.EqualFold(strings.TrimSpace(token), name) {
				return true
			}
		}
	}
	return false
}

func acceptsGzip(values []string) bool {
	explicit, wildcard := -1.0, -1.0
	for _, line := range values {
		for _, coding := range strings.Split(line, ",") {
			parts := strings.Split(coding, ";")
			name := strings.ToLower(strings.TrimSpace(parts[0]))
			if name != "gzip" && name != "*" {
				continue
			}
			quality := 1.0
			for _, parameter := range parts[1:] {
				key, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
				if ok && strings.EqualFold(strings.TrimSpace(key), "q") {
					q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
					if err != nil || !(q >= 0 && q <= 1) {
						quality = 0
					} else {
						quality = q
					}
				}
			}
			if name == "gzip" {
				explicit = quality
			} else {
				wildcard = quality
			}
		}
	}
	if explicit >= 0 {
		return explicit > 0
	}
	return wildcard > 0
}
