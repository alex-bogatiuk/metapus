//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type sheetParams struct {
	File id.ID `json:"file" meta:"label:Файл,type:file" binding:"required"`
	Fail bool  `json:"fail" meta:"label:Ошибка"`
}

func sheetProcessing() processing.Definition[sheetParams] {
	preview := func(ctx context.Context, p sheetParams) (processing.Result, error) {
		sample, err := importing.SampleTemporary(ctx, p.File, 1)
		if err != nil {
			return processing.Result{}, err
		}
		return processing.Output(sample.Name, sample)
	}
	return processing.Definition[sheetParams]{Key: "read_sheet", Label: "Чтение таблицы", Subsystem: "Тест", Commands: []processing.Command[sheetParams]{
		{Key: "read", Label: "Прочитать", Preview: preview, Background: func(ctx context.Context, run operation.Run[sheetParams]) (processing.Result, error) {
			_, sheet, err := importing.OpenTemporary(ctx, run.Options.File)
			if err != nil {
				return processing.Result{}, err
			}
			defer func() { _ = sheet.Close() }()
			for {
				_, cells, err := sheet.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					return processing.Result{}, err
				}
				run.Advance(func(p *operation.Progress) { p.Rows++; p.Phase = cells[0] })
			}
			raw, err := io.ReadAll(run.File)
			if err != nil {
				return processing.Result{}, err
			}
			if run.Options.Fail {
				return processing.Result{}, &operation.RowErrors{Rows: []operation.RowError{{Line: 2, Message: "не подошла"}}}
			}
			return processing.Result{Message: string(raw)}, nil
		}},
	}}
}

// A form uploads a file for its parameter; the preview and the background run
// read it, and it stays with its author for the next command.
func TestProcessingReadsAFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := configuration.Compose(none.New(), func(reg *v1.FactoryRegistry) {
		reg.RegisterProcessing(sheetProcessing())
		reg.RegisterProcessing(processing.Definition[struct{}]{Key: "no_file", Label: "Без файла", Subsystem: "Тест", Commands: []processing.Command[struct{}]{
			{Key: "show", Label: "Показать", Preview: func(context.Context, struct{}) (processing.Result, error) { return processing.Result{}, nil }},
		}})
	})
	tenant := testsupport.NewSecurityTenants(t, migration.WithPermissions(reg.Permissions()))[0]
	author := appctx.UserContext{UserID: id.New().String(), IsAdmin: true}
	_, err := tenant.Pool.Exec(t.Context(), `INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES ($1,'sheet@example.test','fixture',true,'Имя','Фамилия')`, author.UserID)
	require.NoError(t, err)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	v1.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)
	queue := v1.ProcessingQueues(reg, func(ctx context.Context) (context.Context, error) { return ctx, nil })["processing.read_sheet.read"]

	callAs := func(user appctx.UserContext, method, path string, body any, status int) []byte {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(tenant.Context(user), method, "/processings/"+path, strings.NewReader(string(raw)))
		req.Header.Set("Idempotency-Key", id.New().String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	call := func(method, path string, body any, status int) []byte {
		t.Helper()
		return callAs(author, method, path, body, status)
	}
	content := "Артикул;Цена\nA-1;100\nA-2;200\n"
	sum := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(sum[:])
	upload := func(name string) string {
		t.Helper()
		var file dto.FileUploadResponse
		require.NoError(t, json.Unmarshal(call("POST", "read_sheet/files", dto.CreateFileRequest{FileName: name, Size: int64(len(content)), SHA256: hash}, 201), &file))
		require.Equal(t, 1, file.Chunks)
		return file.ID.String()
	}
	send := func(file string) {
		t.Helper()
		call("PUT", "read_sheet/files/"+file+"/chunks/0", dto.PutFileChunkRequest{Content: base64.StdEncoding.EncodeToString([]byte(content)), SHA256: hash}, 204)
	}

	file := upload("прайс.csv")
	params := map[string]any{"file": file, "fail": false}
	require.Contains(t, string(call("POST", "read_sheet/commands/read/preview", params, 400)), "не все части")
	send(file)
	require.Contains(t, string(call("POST", "read_sheet/commands/read/preview", params, 200)), `"Headers":["Артикул","Цена"],"Rows":[["A-1","100"]]`)

	stranger := appctx.UserContext{UserID: id.New().String(), IsAdmin: true}
	require.Contains(t, string(callAs(stranger, "POST", "read_sheet/commands/read/preview", params, 400)), "Файл больше недоступен")
	callAs(stranger, "POST", "read_sheet/commands/read/run", params, 404)
	callAs(appctx.UserContext{UserID: id.New().String()}, "POST", "read_sheet/files", dto.CreateFileRequest{FileName: "a.csv", Size: 1, SHA256: hash}, 403)
	call("POST", "no_file/files", dto.CreateFileRequest{FileName: "a.csv", Size: 1, SHA256: hash}, 404)

	run := func(params map[string]any) (job processing.Job) {
		t.Helper()
		var reply processing.Response
		require.NoError(t, json.Unmarshal(call("POST", "read_sheet/commands/read/run", params, 202), &reply))
		call("POST", "read_sheet/commands/read/run", params, 404) // the first run holds the file
		worked, err := queue.RunOne(tenant.Context(appctx.UserContext{}))
		require.NoError(t, err)
		require.True(t, worked)
		require.NoError(t, json.Unmarshal(call("GET", "read_sheet/commands/read/jobs/"+reply.JobID.String(), nil, 200), &job))
		return job
	}
	failed := run(map[string]any{"file": file, "fail": true})
	require.Equal(t, operation.Failed, failed.Status)
	done := run(params)
	require.Equal(t, operation.Completed, done.Status, done.ErrorMessage)
	require.Equal(t, content, done.Result.Message, "Run.File is the same file")
	require.EqualValues(t, 2, done.Progress.Rows)
	call("POST", "read_sheet/commands/read/preview", params, 200) // the file is free again

	document := upload("прайс.pdf")
	send(document)
	require.Contains(t, string(call("POST", "read_sheet/commands/read/preview", map[string]any{"file": document, "fail": false}, 400)), "XLSX, CSV или TXT")
	call("POST", "read_sheet/commands/read/preview", map[string]any{"file": "", "fail": false}, 400)
}

func TestProcessingFileDeclaration(t *testing.T) {
	t.Parallel()
	register := func(d processing.Declaration) func() {
		return func() {
			configuration.Compose(none.New(), func(reg *v1.FactoryRegistry) { reg.RegisterProcessing(d) })
		}
	}
	batched := sheetProcessing()
	batched.Commands[0].Mode = operation.Batched
	require.PanicsWithValue(t, "processing reads a file only in the atomic mode: read_sheet", register(batched))
	type two struct {
		A id.ID `json:"a" meta:"type:file"`
		B id.ID `json:"b" meta:"type:file"`
	}
	show := []processing.Command[two]{{Key: "show", Label: "Показать", Preview: func(context.Context, two) (processing.Result, error) { return processing.Result{}, nil }}}
	require.Panics(t, register(processing.Definition[two]{Key: "two", Label: "Два", Subsystem: "Тест", Commands: show}))
}
