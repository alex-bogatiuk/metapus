//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	domainregisters "github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

var _supplierDef = entity.Definition{
	Key: "sub_supplier", Name: "SubSupplier", Route: "sub-suppliers", Table: "cat_sub_suppliers", Kind: entity.CatalogKind,
	RLSDimensions: map[string]string{"organization": "organization_id"},
	Hierarchy:     entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems},
}

type registerImportSupplier struct {
	entity.Catalog
	OrganizationID id.ID `db:"organization_id" json:"organizationId" meta:"ref:organization"`
}

func (registerImportSupplier) EntityDefinition() entity.Definition { return _supplierDef }

type importOffer struct {
	information.RecordBase
	Supplier id.ID            `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:sub_supplier" register:"dimension"`
	Article  string           `db:"article" json:"article" meta:"label:Артикул" register:"dimension"`
	Price    types.MinorUnits `db:"price" json:"price" meta:"label:Цена" register:"resource,currency=currency_id"`
	Currency id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:sub_supplier" register:"resource"`
	Quantity types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Flag     bool             `db:"flag" json:"flag" meta:"label:Признак" register:"resource"`
}
type importRate struct {
	information.RecordBase
	Supplier id.ID          `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:sub_supplier" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}
type importTick struct {
	information.RecordBase
	Name     string         `db:"name" json:"name" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}
type importIndex struct {
	information.RecordBase
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}

type registerImportFixture struct {
	t                                         *testing.T
	tenants                                   [2]*testsupport.SecurityTenant
	ctx                                       context.Context
	other                                     context.Context
	admin                                     context.Context
	author, org, otherOrg, supplier, currency id.ID
	profile                                   id.ID
	jobs                                      *operation_repo.Jobs[json.RawMessage, processing.Result]
	queues                                    map[string]*processing.Queue
	newWorker                                 func() *importWorker
	worker                                    *importWorker
	offer                                     *information.Register[importOffer]
	rate                                      *information.Register[importRate]
	tick                                      *information.Register[importTick]
	index                                     *information.Register[importIndex]
	posted                                    *information.Register[importRate]
	plain                                     *information.Register[importRate]
	fk                                        *information.Register[importRate]
	deleter                                   *postgres.MarkedObjectsRepo
	router                                    *gin.Engine
}

func importDefinition(key string, period information.Periodicity, mode information.Mode, enabled bool) information.Definition {
	return information.Definition{Key: key, Label: "Регистр " + key, Table: "reg_" + key, Periodicity: period, Mode: mode, Import: enabled}
}

func newRegisterImportFixture(t *testing.T) *registerImportFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	f := &registerImportFixture{t: t, author: id.New(), org: id.New(), otherOrg: id.New(), profile: id.New()}
	f.offer = information.New[importOffer](importDefinition("sub_offer", information.NonPeriodic, information.Independent, true))
	f.rate = information.New[importRate](importDefinition("sub_rate", information.Day, information.Independent, true))
	f.tick = information.New[importTick](importDefinition("sub_tick", information.Second, information.Independent, true))
	f.index = information.New[importIndex](importDefinition("sub_index", information.Day, information.Independent, true))
	f.posted = information.New[importRate](importDefinition("sub_posted", information.Day, information.Recorder, false))
	f.plain = information.New[importRate](importDefinition("sub_plain", information.Day, information.Independent, false))
	f.fk = information.New[importRate](importDefinition("sub_fk", information.Day, information.Independent, false))
	factories := v1.NewFactoryRegistry()
	factories.RegisterCatalog(v1.Catalog[registerImportSupplier](metadata.Presentation{Singular: "Поставщик", Plural: "Поставщики"}))
	for _, register := range []information.Declared{f.offer, f.rate, f.tick, f.index, f.posted, f.plain, f.fk} {
		factories.RegisterInformation(register)
	}
	v1.ResolvePoints(factories)
	f.tenants = testsupport.NewSecurityTenants(t, migration.WithPermissions(factories.Permissions()))
	author := appctx.UserContext{UserID: f.author.String(), Permissions: []string{
		"processing:load_register:run",
		"register:sub_offer:import", "register:sub_rate:import", "register:sub_tick:import", "register:sub_index:import", "catalog:sub_supplier:read",
	}}
	otherID, adminID, role := id.New(), id.New(), id.New()
	for _, tenant := range f.tenants {
		exec := func(statement string, args ...any) {
			t.Helper()
			_, err := tenant.Pool.Exec(t.Context(), statement, args...)
			require.NoError(t, err)
		}
		exec(`CREATE TABLE cat_sub_suppliers (
			id UUID PRIMARY KEY, code TEXT NOT NULL, name TEXT NOT NULL, organization_id UUID NOT NULL,
			deletion_mark BOOLEAN NOT NULL DEFAULT FALSE, is_folder BOOLEAN NOT NULL DEFAULT FALSE, parent_id UUID,
			version INT NOT NULL DEFAULT 1, attributes JSONB NOT NULL DEFAULT '{}', created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now());`)
		for _, register := range factories.InformationRegisters() {
			ddl := migration.InformationDDL(register.Schema())
			if register == f.fk {
				ddl = strings.Replace(ddl, "supplier_id UUID NOT NULL", "supplier_id UUID NOT NULL REFERENCES cat_sub_suppliers(id)", 1)
			}
			exec(ddl)
		}
		exec(`INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES
			($1,'register-author@example.test','fixture',false,'Имя','Фамилия'),($2,'register-other@example.test','fixture',false,'Имя','Фамилия'),
			($3,'register-admin@example.test','fixture',true,'Имя','Фамилия')`, f.author, otherID, adminID)
		exec("INSERT INTO auth_roles(id,code,name,description) VALUES ($1,'operator','Operator','')", role)
		exec("INSERT INTO auth_role_permissions(role_id,permission_id) SELECT $1,id FROM auth_permissions WHERE code=ANY($2)", role, author.Permissions)
		exec("INSERT INTO auth_user_roles(user_id,role_id) VALUES ($1,$3),($2,$3)", f.author, otherID, role)
		exec("INSERT INTO auth_security_profiles(id,code,name,description) VALUES ($1,'operator_scope','Operator scope','')", f.profile)
		exec("INSERT INTO auth_user_security_profiles(user_id,profile_id) VALUES ($1,$2)", f.author, f.profile)
		exec(`INSERT INTO auth_security_profile_dimensions(profile_id,entity_name,dimension_name,allowed_ids)
			VALUES ($1,'sub_supplier','organization',$2)`, f.profile, []string{f.org.String()})
	}
	f.ctx = f.tenants[0].Context(author)
	other := author
	other.UserID = otherID.String()
	f.other = f.tenants[0].Context(other)
	f.admin = f.tenants[0].Context(appctx.UserContext{UserID: adminID.String(), IsAdmin: true})
	f.supplier = f.addSupplier("SUP", "Поставщик", f.org, false)
	f.currency = f.addSupplier("CUR", "Рубль", f.org, false)
	reg := v1.BuildReadRegistry(factories)
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(engine.Stop)
	reads := postgres.NewAuthorizedReadService(reg, engine)
	f.admin = readaccess.WithService(f.admin, reads)
	f.jobs = importJobs("load")
	f.queues = map[string]*processing.Queue{}
	for code, queue := range v1.ProcessingQueues(factories, func(ctx context.Context) (context.Context, error) { return ctx, nil }) {
		f.queues[code[strings.LastIndex(code, ".")+1:]] = queue
	}
	f.newWorker = func() *importWorker { return newImportWorker(t, factories, reads) }
	f.worker = f.newWorker()
	f.router = gin.New()
	f.router.Use(middleware.ErrorHandler())
	v1.RegisterProcessingRoutes(f.router.Group(""), factories, nil, nil)
	f.deleter = postgres.NewMarkedObjectsRepo(reg, nil, factories.InformationRegisters()...)
	marked := handlers.NewMarkedObjectsHandler(f.deleter)
	f.router.POST("/system/marked-objects/plan", marked.Plan)
	finder := postgres.NewRefFinderRepo(reg, factories.InformationRegisters()...)
	f.router.POST("/system/find-references", handlers.NewRefFinderHandler(finder, finder).FindReferences)
	return f
}

func (f *registerImportFixture) exec(statement string, args ...any) {
	f.t.Helper()
	_, err := f.tenants[0].Pool.Exec(f.t.Context(), statement, args...)
	require.NoError(f.t, err)
}

func (f *registerImportFixture) addSupplier(code, name string, org id.ID, folder bool) id.ID {
	f.t.Helper()
	uid := id.New()
	f.exec("INSERT INTO cat_sub_suppliers(id,code,name,organization_id,is_folder) VALUES ($1,$2,$3,$4,$5)", uid, code, name, org, folder)
	return uid
}

func importHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (f *registerImportFixture) call(ctx context.Context, method, path string, body any, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(f.t, err)
	return f.request(ctx, method, path, string(raw), want)
}

func (f *registerImportFixture) request(ctx context.Context, method, path, body string, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	result := optionRequest(f.router, ctx, method, path, body)
	require.Equal(f.t, want, result.Code, result.Body.String())
	return result
}

const loadPath = "/processings/" + registerimport.Key

func jobPath(command string, uid id.ID) string {
	return loadPath + "/commands/" + command + "/jobs/" + uid.String()
}

func (f *registerImportFixture) create(name string, size int64, hash string) dto.FileUploadResponse {
	f.t.Helper()
	result := f.call(f.ctx, "POST", loadPath+"/files", dto.CreateFileRequest{FileName: name, Size: size, SHA256: hash}, 201)
	var upload dto.FileUploadResponse
	require.NoError(f.t, json.Unmarshal(result.Body.Bytes(), &upload))
	return upload
}

func (f *registerImportFixture) put(uid id.ID, n int, data []byte, hash string, want int) {
	f.t.Helper()
	f.call(f.ctx, "PUT", loadPath+"/files/"+uid.String()+"/chunks/"+strconv.Itoa(n), dto.PutFileChunkRequest{
		Content: base64.StdEncoding.EncodeToString(data), SHA256: hash,
	}, want)
}

func (f *registerImportFixture) upload(name string, data []byte) id.ID {
	f.t.Helper()
	upload := f.create(name, int64(len(data)), importHash(data))
	for n, start := 0, 0; start < len(data); n, start = n+1, start+upload.ChunkSize {
		chunk := data[start:min(len(data), start+upload.ChunkSize)]
		f.put(upload.ID, n, chunk, importHash(chunk), 204)
	}
	return upload.ID
}

// loadOptions are the parameters of a load by name of column.
type loadOptions struct {
	Mapping, Scope map[string]string
	Mode, Period   string
	DryRun         bool
}

func (o loadOptions) command() string {
	if o.DryRun {
		return "check"
	}
	return "load"
}

func (o loadOptions) params(register string, file id.ID) registerimport.Params {
	p := registerimport.Params{Register: register, File: file, Mode: o.Mode, Period: o.Period,
		Columns: []registerimport.FileColumn{}, Scope: []registerimport.ScopeColumn{}}
	for _, header := range slices.Sorted(maps.Keys(o.Mapping)) {
		p.Columns = append(p.Columns, registerimport.FileColumn{Header: header, Column: o.Mapping[header]})
	}
	for _, column := range slices.Sorted(maps.Keys(o.Scope)) {
		p.Scope = append(p.Scope, registerimport.ScopeColumn{Column: column, Value: o.Scope[column]})
	}
	return p
}

// submit runs the command with an idempotency key of its own.
func (f *registerImportFixture) submit(ctx context.Context, key, register string, file id.ID, options loadOptions, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	raw, err := json.Marshal(options.params(register, file))
	require.NoError(f.t, err)
	result := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(ctx, "POST", loadPath+"/commands/"+options.command()+"/run", bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", key)
	f.router.ServeHTTP(result, request)
	require.Equal(f.t, want, result.Code, result.Body.String())
	return result
}

func (f *registerImportFixture) start(register string, file id.ID, options loadOptions) id.ID {
	f.t.Helper()
	return f.jobID(f.submit(f.ctx, id.New().String(), register, file, options, 202))
}

func (f *registerImportFixture) refuse(register string, file id.ID, options loadOptions, status int) string {
	f.t.Helper()
	return f.submit(f.ctx, id.New().String(), register, file, options, status).Body.String()
}

func (f *registerImportFixture) jobID(response *httptest.ResponseRecorder) id.ID {
	f.t.Helper()
	var out processing.Response
	require.NoError(f.t, json.Unmarshal(response.Body.Bytes(), &out))
	require.NotNil(f.t, out.JobID)
	return *out.JobID
}

func (f *registerImportFixture) queue(register, name string, data []byte, options loadOptions) id.ID {
	f.t.Helper()
	return f.start(register, f.upload(name, data), options)
}

func (f *registerImportFixture) run(uid id.ID, status operation.Status) importJob {
	f.t.Helper()
	worked, err := f.worker.RunOne(f.ctx)
	require.NoError(f.t, err)
	require.True(f.t, worked)
	job := f.job(uid)
	require.Equal(f.t, status, job.Status, job.ErrorCode+" "+job.ErrorMessage)
	return job
}

func (f *registerImportFixture) command(uid id.ID) string {
	f.t.Helper()
	var kind string
	require.NoError(f.t, f.tenants[0].Pool.QueryRow(f.ctx, "SELECT kind FROM sys_operations WHERE id=$1", uid).Scan(&kind))
	return kind[strings.LastIndex(kind, ".")+1:]
}

func (f *registerImportFixture) job(uid id.ID) importJob {
	f.t.Helper()
	job, err := importJobs(f.command(uid)).Get(f.ctx, uid, false)
	require.NoError(f.t, err)
	return job
}

func (f *registerImportFixture) result(job importJob) registerimport.Result {
	f.t.Helper()
	var result registerimport.Result
	require.NoError(f.t, json.Unmarshal(job.Result.Data, &result))
	return result
}

// attempts counts how many times the job was claimed.
func (f *registerImportFixture) attempts(uid id.ID) int64 {
	f.t.Helper()
	return f.scalar("SELECT run FROM sys_operations WHERE id=$1", uid)
}

func (f *registerImportFixture) status(uid id.ID) processing.Job {
	f.t.Helper()
	response := f.call(f.ctx, "GET", jobPath(f.command(uid), uid), nil, 200)
	var view processing.Job
	require.NoError(f.t, json.Unmarshal(response.Body.Bytes(), &view))
	return view
}

func (f *registerImportFixture) scalar(statement string, args ...any) int64 {
	f.t.Helper()
	var count int64
	require.NoError(f.t, f.tenants[0].Pool.QueryRow(f.ctx, statement, args...).Scan(&count))
	return count
}

// held tells whether the job still holds its file. A finished one returns it
// to the author, who may start another command with it.
func (f *registerImportFixture) held(uid id.ID) bool {
	f.t.Helper()
	return f.scalar("SELECT count(*) FROM sys_temporary_files WHERE operation_id=$1", uid) > 0
}

func offerMapping() loadOptions {
	return loadOptions{Mode: registerimport.Upsert, Mapping: map[string]string{
		"Поставщик": "supplier_id", "Артикул": "article", "Цена": "price", "Валюта": "currency_id", "Количество": "quantity", "Признак": "flag",
	}}
}

func offerCSV(rows string) []byte {
	return []byte("Поставщик;Артикул;Цена;Валюта;Количество;Признак\n" + rows)
}

func (f *registerImportFixture) offerCount() int64 {
	return f.scalar("SELECT count(*) FROM reg_sub_offer")
}

func (f *registerImportFixture) offerAt(article string) importOffer {
	f.t.Helper()
	var row importOffer
	require.NoError(f.t, f.tenants[0].Pool.QueryRow(f.ctx, `SELECT supplier_id,article,price,currency_id,quantity,flag
		FROM reg_sub_offer WHERE article=$1`, article).Scan(&row.Supplier, &row.Article, &row.Price, &row.Currency, &row.Quantity, &row.Flag))
	return row
}

func (f *registerImportFixture) preview(ctx context.Context, command string, params registerimport.Params, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.call(ctx, "POST", loadPath+"/commands/"+command+"/preview", params, want)
}

func previewData[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var result processing.Result
	var data T
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.NoError(t, json.Unmarshal(result.Data, &data))
	return data
}

func (f *registerImportFixture) without(permissions ...string) context.Context {
	user := *appctx.GetUser(f.ctx)
	user.Permissions = slices.DeleteFunc(slices.Clone(user.Permissions), func(code string) bool { return slices.Contains(permissions, code) })
	return appctx.WithUser(f.ctx, &user)
}

func TestRegisterImportUpload(t *testing.T) {
	t.Run("document_reference", testRegisterImportDocumentReference)
	t.Run("chunks", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		data := append(offerCSV("SUP;one;1;CUR;2;да\n"), bytes.Repeat([]byte{'\n'}, tempfile.ChunkSize)...)
		upload := f.create("offers.csv", int64(len(data)), importHash(data))
		require.Equal(t, 2, upload.Chunks)
		require.Equal(t, tempfile.ChunkSize, upload.ChunkSize)
		first, last := data[:upload.ChunkSize], data[upload.ChunkSize:]
		chunk := dto.PutFileChunkRequest{Content: base64.StdEncoding.EncodeToString(last), SHA256: importHash(last)}
		path := loadPath + "/files/" + upload.ID.String() + "/chunks/"
		f.call(f.without("processing:load_register:run"), "PUT", path+"1", chunk, 403)
		f.call(f.other, "PUT", path+"1", chunk, 404)
		f.submit(f.without("processing:load_register:run"), "run", "sub_offer", upload.ID, offerMapping(), 403)
		f.submit(f.without("register:sub_offer:import"), "import", "sub_offer", upload.ID, offerMapping(), 403)

		f.put(upload.ID, 2, last, importHash(last), 422)
		f.put(upload.ID, 0, last, importHash(last), 422)
		f.put(upload.ID, 0, first, importHash(last), 422)
		f.put(upload.ID, 1, last, importHash(last), 204)
		require.Contains(t, f.refuse("sub_offer", upload.ID, offerMapping(), 400), "Загружены не все части файла")
		f.put(upload.ID, 0, first, importHash(first), 204)
		f.put(upload.ID, 0, first, importHash(first), 204)
		f.submit(f.other, "other", "sub_offer", upload.ID, offerMapping(), 404)
		uid := f.start("sub_offer", upload.ID, offerMapping())
		require.True(t, f.held(uid))
		f.put(upload.ID, 0, first, importHash(first), 404)
		f.refuse("sub_offer", upload.ID, offerMapping(), 404)
		job := f.run(uid, operation.Completed)
		require.Equal(t, "«Регистр sub_offer», offers.csv: записано 1, удалено 0", job.Result.Message)
		require.False(t, f.held(uid))
		require.Equal(t, int64(1), f.offerCount())
		view := f.status(uid)
		require.Equal(t, "offers.csv", view.FileName)
		require.EqualValues(t, len(data), view.FileSize)

		f.call(f.ctx, "POST", loadPath+"/files", dto.CreateFileRequest{
			FileName: "large.csv", Size: tempfile.MaxSize + 1, SHA256: importHash(nil)}, 422)
		f.request(f.ctx, "POST", loadPath+"/files", `{"fileName":"f.csv","extra":1}`, 400)
		f.call(f.without("processing:load_register:run"), "GET", jobPath("load", uid), nil, 403)
		f.call(f.other, "GET", jobPath("load", uid), nil, 404)
		f.call(f.other, "POST", jobPath("load", uid)+"/cancel", nil, 404)
	})
	t.Run("workbook_limit", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		upload := f.create("large.xlsx", importing.MaxWorkbookSize+1, importHash(nil))
		params := registerimport.Params{Register: "sub_offer", File: upload.ID}
		require.Contains(t, f.preview(f.ctx, "columns", params, 400).Body.String(), "сохраните его в CSV")
		upload = f.create("prices.pdf", 1, importHash(nil))
		params.File = upload.ID
		f.preview(f.ctx, "columns", params, 400)
	})
	t.Run("fields_preview", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		registers := previewData[[]registerimport.Register](t, f.preview(f.other, "registers", registerimport.Params{}, 200))
		// Sorted by label; sub_posted, sub_plain and sub_fk are not importable.
		require.Equal(t, []string{"sub_index", "sub_offer", "sub_rate", "sub_tick"},
			[]string{registers[0].Key, registers[1].Key, registers[2].Key, registers[3].Key})
		require.Len(t, registers, 4)
		require.Equal(t, registerimport.Register{Key: "sub_offer", Label: "Регистр sub_offer", Periodicity: information.NonPeriodic, Columns: []registerimport.Field{
			{Column: "supplier_id", Label: "Поставщик", Type: domainregisters.FieldRef, Dimension: true, Required: true, RefKey: "sub_supplier"},
			{Column: "article", Label: "Артикул", Type: domainregisters.FieldText, Dimension: true, Required: true},
			{Column: "price", Label: "Цена", Type: domainregisters.FieldAmount, Currency: "currency_id"},
			{Column: "currency_id", Label: "Валюта", Type: domainregisters.FieldRef, Required: true, RefKey: "sub_supplier"},
			{Column: "quantity", Label: "Количество", Type: domainregisters.FieldQuantity},
			{Column: "flag", Label: "Признак", Type: domainregisters.FieldFlag},
		}}, registers[1])
		require.Equal(t, information.Day, registers[2].Periodicity)
		require.Len(t, previewData[[]registerimport.Register](t, f.preview(f.without("register:sub_offer:import"), "registers", registerimport.Params{}, 200)), 3)
		f.preview(f.without("processing:load_register:run"), "registers", registerimport.Params{}, 403)

		var csv strings.Builder
		expected := make([][]string, 0, 11)
		for n := 1; n <= 11; n++ {
			article, price := "x"+strconv.Itoa(n), strconv.Itoa(n)
			row := []string{"SUP", article, price, "CUR", "1", "да"}
			expected = append(expected, row)
			csv.WriteString(strings.Join(row, ";") + "\n")
		}
		data := offerCSV(csv.String())
		file := f.upload("preview.csv", data)
		params := registerimport.Params{Register: "sub_offer", File: file}
		f.preview(f.other, "columns", params, 400)
		f.preview(f.without("register:sub_offer:import"), "columns", params, 403)
		f.preview(f.ctx, "columns", registerimport.Params{File: file}, 400)
		sample := previewData[registerimport.Sample](t, f.preview(f.ctx, "columns", params, 200))
		require.Equal(t, []string{"Поставщик", "Артикул", "Цена", "Валюта", "Количество", "Признак"}, sample.Headers)
		require.ElementsMatch(t, offerMapping().params("sub_offer", file).Columns, sample.Columns)
		require.Equal(t, expected[:10], sample.Rows)
		f.refuse("sub_offer", id.Nil(), offerMapping(), 400)
		changed := bytes.ReplaceAll(data, []byte(";x1;"), []byte(";y1;"))
		f.put(file, 0, changed, importHash(changed), 204)
		uid := f.start("sub_offer", file, offerMapping())
		require.Equal(t, "FILE_HASH_MISMATCH", f.run(uid, operation.Failed).ErrorCode)
		require.Zero(t, f.offerCount())
	})
}

func TestRegisterImportRun(t *testing.T) {
	t.Run("replace", testRegisterImportReplace)
	t.Run("xlsx_truncated", testRegisterImportTruncatedWorkbook)
	t.Run("xlsx_unzip_limit", testRegisterImportWorkbookUnzipLimit)
	t.Run("xlsx_shared_strings", testRegisterImportCorruptSharedStrings)
	t.Run("period", testRegisterImportPeriod)
	t.Run("dry_run", testRegisterImportDryRun)
	t.Run("upsert", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		f.exec("INSERT INTO reg_sub_offer VALUES ($1,'000000',0,$2,0,false),($1,'other',5,$2,0,false)", f.supplier, f.currency)
		const rows = 200_000
		var text strings.Builder
		for i := range rows {
			fmt.Fprintf(&text, "sup;%06d;%d;cur;1,5;да\n", i, i+1)
		}
		data := offerCSV(text.String())
		require.Greater(t, len(data), tempfile.ChunkSize)
		uid := f.queue("sub_offer", "offers.csv", data, offerMapping())
		// Stop the encoding pass between the first two chunks and publish
		// from the monitor: progress must already count the bytes read.
		ticks := controlImportTicks(f.worker)
		published := make(chan struct{}, 1)
		f.worker.Attempts = importAttemptProbe{Attempts: f.worker.Attempts,
			publish: func(ctx context.Context, job importJob, p operation.Progress) (bool, error) {
				ok, err := f.jobs.Publish(ctx, job, p)
				select {
				case published <- struct{}{}:
				default:
				}
				return ok, err
			}}
		publish := func() processing.Job {
			select {
			case <-published:
			default:
			}
			ticks.publish <- time.Now()
			receiveImport(t, published)
			return f.status(uid)
		}
		open := f.worker.loader.Open
		f.worker.loader.Open = func(ctx context.Context, file id.ID, source io.Reader) (tempfile.File, tempfile.Sheet, error) {
			read, paused := 0, false
			return open(ctx, file, importReader(func(dst []byte) (int, error) {
				if read == tempfile.ChunkSize && !paused {
					paused = true
					p := publish().Progress
					require.EqualValues(t, tempfile.ChunkSize, p.Bytes)
					require.Zero(t, p.Rows)
				}
				n, err := source.Read(dst)
				read += n
				return n, err
			}))
		}
		var previous operation.Progress
		snapshots := 0
		phases := make(map[string]bool)
		f.worker.Barrier = func(_ context.Context, _ importJob, point string) error {
			switch point {
			case afterBatch, afterResolve, beforeApply:
				require.EqualValues(t, 1, f.attempts(uid))
				p := publish().Progress
				require.GreaterOrEqual(t, p.Rows, previous.Rows)
				require.GreaterOrEqual(t, p.Applied, previous.Applied)
				require.EqualValues(t, len(data), p.Bytes)
				phases[p.Phase] = true
				previous = p
				snapshots++
			}
			return nil
		}
		job := f.run(uid, operation.Completed)
		require.EqualValues(t, rows, f.result(job).Written)
		require.EqualValues(t, rows, job.Progress.Rows)
		require.EqualValues(t, rows, job.Progress.Applied)
		require.EqualValues(t, len(data), job.Progress.Bytes)
		require.Equal(t, map[string]bool{"Чтение файла": true, "Поиск ссылок": true, "Запись": true}, phases)
		require.Greater(t, snapshots, 20)
		require.EqualValues(t, rows+1, f.offerCount())
		require.EqualValues(t, rows, f.scalar(`SELECT count(*) FROM reg_sub_offer WHERE supplier_id=$1 AND currency_id=$2
			AND quantity=15000 AND flag AND article<>'other' AND article=lpad((price-1)::text,6,'0') AND price BETWEEN 1 AND $3`, f.supplier, f.currency, rows))
		require.Equal(t, importOffer{Supplier: f.supplier, Article: "other", Price: 5, Currency: f.currency}, f.offerAt("other"))
		require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM sys_event_log WHERE event_type='processing.finished' AND details->>'queue'='sub_offer' AND entity_id=$1", uid))
	})
	t.Run("xlsx", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		const count = 20_000
		book := excelize.NewFile()
		defer func() { require.NoError(t, book.Close()) }()
		sheet, err := book.NewStreamWriter("Sheet1")
		require.NoError(t, err)
		require.NoError(t, sheet.SetRow("A1", []any{"Поставщик", "Артикул", "Цена", "Валюта", "Количество", "Признак"}))
		for i := range count {
			require.NoError(t, sheet.SetRow("A"+strconv.Itoa(i+2), []any{"SUP", fmt.Sprintf("%05d", i), i + 1, "CUR", 2, "да"}))
		}
		require.NoError(t, sheet.Flush())
		data, err := book.WriteToBuffer()
		require.NoError(t, err)
		uid := f.queue("sub_offer", "offers.xlsx", data.Bytes(), offerMapping())
		require.EqualValues(t, count, f.result(f.run(uid, operation.Completed)).Written)
		require.EqualValues(t, count, f.offerCount())
		require.EqualValues(t, count, f.scalar(`SELECT count(*) FROM reg_sub_offer WHERE supplier_id=$1 AND currency_id=$2
			AND quantity=20000 AND flag AND article=lpad((price-1)::text,5,'0') AND price BETWEEN 1 AND $3`, f.supplier, f.currency, count))
	})
}

func (f *registerImportFixture) deletionPlan(uid id.ID) domain.DeletionPlan {
	f.t.Helper()
	plan, err := f.deleter.PlanDeletion(f.admin, []domain.MarkedObjectRef{{EntityName: _supplierDef.Name, EntityID: uid}})
	require.NoError(f.t, err)
	return plan
}

func (f *registerImportFixture) waitForLock(query string) {
	f.t.Helper()
	require.Eventually(f.t, func() bool {
		return f.scalar(`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()
			AND wait_event_type='Lock' AND query LIKE $1`, "%"+query+"%") > 0
	}, 5*time.Second, 10*time.Millisecond)
}

func (f *registerImportFixture) expireLease(uid id.ID) {
	f.t.Helper()
	f.exec("UPDATE sys_operations SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1", uid)
}

type importDocumentReference struct {
	information.RecordBase
	Document id.ID  `db:"document_id" json:"documentId" meta:"ref:fleet_waybill" register:"dimension"`
	Value    string `db:"value" json:"value" register:"resource"`
}

func testRegisterImportDocumentReference(t *testing.T) {
	f := newRegisterImportFixture(t)
	factories := v1.NewFactoryRegistry()
	factories.RegisterDocument(v1.Document[declaredWaybill](metadata.Presentation{Singular: "Путевой лист", Plural: "Путевые листы"}))
	register := information.New[importDocumentReference](importDefinition("sub_document_ref", information.NonPeriodic, information.Independent, true))
	factories.RegisterInformation(register)
	registry := v1.BuildReadRegistry(factories)
	table, catalog := postgres.ImportCatalogLookup(registry)("fleet_waybill")
	require.False(t, catalog)
	require.NotEmpty(t, table)
	f.router = gin.New()
	f.router.Use(middleware.ErrorHandler())
	v1.ResolvePoints(factories)
	v1.RegisterProcessingRoutes(f.router.Group(""), factories, nil, nil)
	f.ctx = f.admin
	require.NotContains(t, f.preview(f.ctx, "registers", registerimport.Params{}, 200).Body.String(), table)
	file := f.upload("document.csv", []byte("Документ\n"+id.New().String()+"\n"))
	require.Contains(t, f.refuse(register.Key(), file, loadOptions{
		Mode: registerimport.Upsert, Mapping: map[string]string{"Документ": "document_id"},
	}, 422), "Ссылка регистра должна вести на справочник")
	require.Zero(t, f.scalar("SELECT count(*) FROM sys_operations"))
}

type importReader func([]byte) (int, error)

func (r importReader) Read(dst []byte) (int, error) { return r(dst) }

type importJob = operation.Job[json.RawMessage, processing.Result]

func importJobs(command string) *operation_repo.Jobs[json.RawMessage, processing.Result] {
	return &operation_repo.Jobs[json.RawMessage, processing.Result]{Kind: "sdk.processing." + registerimport.Key + "." + command, KeepFile: true}
}

// Milestones of an attempt, observed through its stage and its storage.
const (
	afterBatch   = "after_batch"
	afterResolve = "after_resolve"
	beforeApply  = "before_apply"
	beforeFinish = "before_finish"
	afterFinish  = "after_finish"
)

// importWorker executes loads, and checks when there are none. It declares the
// processing over a loader of its own, so that a test may replace its parts.
type importWorker struct {
	*operation.Worker[json.RawMessage, processing.Result]
	check  *operation.Worker[json.RawMessage, processing.Result]
	loader *registerimport.Loader
	// Barrier observes a milestone inside the attempt.
	Barrier func(context.Context, importJob, string) error
}

type importJobKey struct{}

func newImportWorker(t *testing.T, factories *v1.FactoryRegistry, reads *readaccess.Service) *importWorker {
	t.Helper()
	w := &importWorker{loader: factories.RegisterLoader()}
	open := w.loader.Stage
	w.loader.Stage = func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
		stage, err := open(ctx, plan)
		return barrierStage{Stage: stage, reach: w.reach}, err
	}
	registry := processing.NewRegistry(func(any) *processing.Violation { return nil })
	registry.Register(w.loader.Definition())
	bind := func(ctx context.Context) (context.Context, error) { return readaccess.WithService(ctx, reads), nil }
	outcomes := processing.Outcomes{Events: postgres.NewEventLogRepo(), Notices: postgres.NewNotificationRepo()}
	for _, action := range registry.Actions() {
		if !action.Background() {
			continue
		}
		worker := operation_repo.NewQueue(action.Operation(bind, outcomes)).Worker()
		execute := worker.Execute
		worker.Execute = func(ctx context.Context, job importJob, p *operation.Attempt[json.RawMessage, processing.Result]) error {
			return execute(context.WithValue(ctx, importJobKey{}, job), job, p)
		}
		worker.Attempts = barrierAttempts{Attempts: worker.Attempts, reach: w.reach}
		if action.Info.Key == "load" {
			w.Worker = worker
		} else {
			w.check = worker
		}
	}
	return w
}

func (w *importWorker) reach(ctx context.Context, point string) error {
	if w.Barrier != nil {
		job, _ := ctx.Value(importJobKey{}).(importJob)
		if err := w.Barrier(ctx, job, point); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (w *importWorker) RunOne(ctx context.Context) (bool, error) {
	if worked, err := w.Worker.RunOne(ctx); worked || err != nil {
		return worked, err
	}
	w.check.MonitorTicks, w.check.AttemptClock = w.MonitorTicks, w.AttemptClock
	return w.check.RunOne(ctx)
}

type barrierAttempts struct {
	operation.Attempts[json.RawMessage, processing.Result]
	reach func(context.Context, string) error
}

func (a barrierAttempts) Finish(ctx context.Context, job importJob, out operation.Outcome[processing.Result]) (bool, error) {
	ok, err := a.Attempts.Finish(ctx, job, out)
	if err != nil || !ok || out.Status != operation.Completed {
		return ok, err
	}
	return ok, a.reach(ctx, afterFinish)
}

type barrierStage struct {
	registerimport.Stage
	reach func(context.Context, string) error
}

func (s barrierStage) Copy(ctx context.Context, rows []registerimport.Row, issues []operation.RowError) error {
	if err := s.Stage.Copy(ctx, rows, issues); err != nil {
		return err
	}
	return s.reach(ctx, afterBatch)
}

func (s barrierStage) Resolve(ctx context.Context, checkpoint func() error) error {
	if err := s.Stage.Resolve(ctx, checkpoint); err != nil {
		return err
	}
	return s.reach(ctx, afterResolve)
}

func (s barrierStage) Forecast(ctx context.Context) (registerimport.Result, error) {
	if err := s.reach(ctx, beforeApply); err != nil {
		return registerimport.Result{}, err
	}
	result, err := s.Stage.Forecast(ctx)
	if err != nil {
		return result, err
	}
	return result, s.reach(ctx, beforeFinish)
}

func (s barrierStage) Lock(ctx context.Context) error {
	if err := s.reach(ctx, beforeApply); err != nil {
		return err
	}
	return s.Stage.Lock(ctx)
}

func (s barrierStage) Apply(ctx context.Context, size int, progress func(int64) error) (registerimport.Result, error) {
	result, err := s.Stage.Apply(ctx, size, func(written int64) error {
		if err := progress(written); err != nil {
			return err
		}
		return s.reach(ctx, afterBatch)
	})
	if err != nil {
		return result, err
	}
	return result, s.reach(ctx, beforeFinish)
}
