package handlers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

type batchTestDocument struct{}

// panickingDocuments posts every document but one, on which it panics.
type panickingDocuments struct {
	domain.DocumentService[batchTestDocument]
	panicOn id.ID
}

func (s panickingDocuments) Post(_ context.Context, docID id.ID) error {
	if docID == s.panicOn {
		panic("posting exploded")
	}
	return nil
}

func TestBatchActionPanicBecomesTheDocumentsError(t *testing.T) {
	ids := []id.ID{id.New(), id.New(), id.New()}
	h := &BaseDocumentHandler[batchTestDocument, struct{}, struct{}]{
		service: panickingDocuments{panicOn: ids[1]},
	}

	errs := make(map[id.ID]error)
	for r := range h.executeBatchConcurrent(context.Background(), ids, "post", 2) {
		errs[r.id] = r.err
	}

	require.Len(t, errs, len(ids))
	require.NoError(t, errs[ids[0]])
	require.NoError(t, errs[ids[2]])
	var appErr *apperror.AppError
	require.ErrorAs(t, errs[ids[1]], &appErr)
	// The client sees a generic internal error, not the panic's text.
	require.NotContains(t, apperror.Public(errs[ids[1]]).Message, "exploded")
}

type negotiatingDocuments struct {
	domain.DocumentService[batchTestDocument]
	ids []id.ID
}

func (s negotiatingDocuments) ListIDs(context.Context, domain.ListFilter, int) ([]id.ID, error) {
	return append([]id.ID(nil), s.ids...), nil
}

func (s negotiatingDocuments) Post(_ context.Context, docID id.ID) error {
	if docID == s.ids[1] {
		return apperror.NewValidation("document cannot be posted")
	}
	return nil
}

func TestBatchActionByFilterNegotiatesByAccept(t *testing.T) {
	service := negotiatingDocuments{ids: []id.ID{id.New(), id.New(), id.New()}}
	handler := &BaseDocumentHandler[batchTestDocument, struct{}, struct{}]{BaseHandler: NewBaseHandler(), service: service}
	router := gin.New()
	router.POST("/docs/batch-action-by-filter", handler.BatchActionByFilter)
	router.POST("/docs/batch-action", handler.BatchAction)

	tests := []struct {
		name string
		give string
		want string
	}{
		{name: "absent", want: "application/json"},
		{name: "JSON", give: "application/json", want: "application/json"},
		{name: "multiple media types", give: "text/event-stream, application/json", want: "application/json"},
		{name: "SSE", give: "text/event-stream", want: "text/event-stream"},
	}
	var baseline dto.BatchActionResponse
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/docs/batch-action-by-filter", strings.NewReader(`{"action":"post","filter":[]}`))
			if tt.give != "" {
				req.Header.Set("Accept", tt.give)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			contentType, _, _ := strings.Cut(response.Header().Get("Content-Type"), ";")
			require.Equal(t, tt.want, contentType)

			if tt.want == "application/json" {
				var result dto.BatchActionResponse
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
				require.Equal(t, 3, result.Total)
				require.Equal(t, 2, result.Success)
				require.Equal(t, 1, result.Failed)
				require.Len(t, result.Results, len(service.ids))
				for i, entry := range result.Results {
					require.Equal(t, service.ids[i].String(), entry.ID)
					require.Equal(t, i != 1, entry.Success)
				}
				baseline = result
				return
			}

			var events []sseEvent
			for line := range strings.SplitSeq(response.Body.String(), "\n") {
				raw, ok := strings.CutPrefix(line, "data: ")
				if !ok {
					continue
				}
				var event sseEvent
				require.NoError(t, json.Unmarshal([]byte(raw), &event))
				events = append(events, event)
			}
			require.NotEmpty(t, events)
			require.Equal(t, sseEvent{
				Type: "completed", Processed: baseline.Total, Total: baseline.Total,
				Success: baseline.Success, Failed: baseline.Failed,
			}, events[len(events)-1])
		})
	}
	t.Run("selected IDs always return JSON", func(t *testing.T) {
		docIDs := make([]string, 0, len(service.ids))
		for _, docID := range service.ids {
			docIDs = append(docIDs, docID.String())
		}
		body, err := json.Marshal(dto.BatchActionRequest{IDs: docIDs, Action: "post"})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/docs/batch-action", bytes.NewReader(body))
		req.Header.Set("Accept", "text/event-stream")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		contentType, _, _ := strings.Cut(response.Header().Get("Content-Type"), ";")
		require.Equal(t, "application/json", contentType)

		var got dto.BatchActionResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &got))
		require.Equal(t, baseline, got)
	})

}

func TestBatchByFilterExclusions(t *testing.T) {
	service := negotiatingDocuments{ids: []id.ID{id.New(), id.New(), id.New()}}
	handler := &BaseDocumentHandler[batchTestDocument, struct{}, struct{}]{BaseHandler: NewBaseHandler(), service: service}
	router := gin.New()
	router.POST("/batch", handler.BatchActionByFilter)
	body := `{"action":"post","filter":[],"excludeIds":["` + service.ids[1].String() + `"]}`
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/batch", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result dto.BatchActionResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Equal(t, 2, result.Total)
	require.Equal(t, 2, result.Success)
	require.NotContains(t, rec.Body.String(), service.ids[1].String())
}
