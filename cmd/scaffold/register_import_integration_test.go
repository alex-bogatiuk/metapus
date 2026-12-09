//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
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
	OrganizationID id.ID `db:"organization_id" json:"organizationId"`
}

func (registerImportSupplier) EntityDefinition() entity.Definition { return _supplierDef }

type importOffer struct {
	information.RecordBase
	Supplier id.ID            `db:"supplier_id" meta:"label:Поставщик,ref:sub_supplier" register:"dimension"`
	Article  string           `db:"article" meta:"label:Артикул" register:"dimension"`
	Price    types.MinorUnits `db:"price" meta:"label:Цена" register:"resource,currency=currency_id"`
	Currency id.ID            `db:"currency_id" meta:"label:Валюта,ref:sub_supplier" register:"resource"`
	Quantity types.Quantity   `db:"quantity" meta:"label:Количество" register:"resource"`
	Flag     bool             `db:"flag" meta:"label:Признак" register:"resource"`
}
type importRate struct {
	information.RecordBase
	Supplier id.ID          `db:"supplier_id" meta:"label:Поставщик,ref:sub_supplier" register:"dimension"`
	Quantity types.Quantity `db:"quantity" register:"resource"`
}
type importTick struct {
	information.RecordBase
	Name     string         `db:"name" register:"dimension"`
	Quantity types.Quantity `db:"quantity" register:"resource"`
}
type importIndex struct {
	information.RecordBase
	Quantity types.Quantity `db:"quantity" register:"resource"`
}

type registerImportFixture struct {
	t                                         *testing.T
	tenants                                   [2]*testsupport.SecurityTenant
	ctx                                       context.Context
	other                                     context.Context
	admin                                     context.Context
	author, org, otherOrg, supplier, currency id.ID
	profile                                   id.ID
	jobs                                      *register_repo.ImportJobs
	newService                                func(registerimport.Jobs) *registerimport.Service
	service                                   *registerimport.Service
	worker                                    registerimport.Worker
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
	f.tenants = testsupport.NewSecurityTenants(t, migration.WithPermissions(factories.Permissions()))
	author := appctx.UserContext{UserID: f.author.String(), Permissions: []string{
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
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), _txid BIGINT NOT NULL DEFAULT 0, _deleted_at TIMESTAMPTZ);
			CREATE TRIGGER cdc_mark BEFORE UPDATE OF deletion_mark ON cat_sub_suppliers FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();`)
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
	f.jobs = register_repo.NewImportJobs(postgres.NewEventLogRepo(), postgres.NewNotificationRepo(), factories.InformationRegisters()...)
	f.newService = func(jobs registerimport.Jobs) *registerimport.Service {
		return registerimport.NewService(jobs, register_repo.ImportTransaction, importing.OpenRegisterPreview,
			postgres.ImportCatalogLookup(reg), factories.InformationRegisters())
	}
	f.service = f.newService(f.jobs)
	f.worker = registerimport.Worker{
		Service: f.service, Attempts: f.jobs, ClassifyApplyError: register_repo.ClassifyImportApplyError, Open: importing.OpenRegisterFile,
		Stage: func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
			return register_repo.NewImportStage(ctx, plan, reads)
		},
		Principal: readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo()).ContextFor,
	}
	f.router = gin.New()
	f.router.Use(middleware.ErrorHandler())
	v1.RegisterInformationImportRoutes(f.router.Group(""), factories, reg)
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

func registerPath(key string) string { return "/registers/information/" + key }
func importPath(uid id.ID) string    { return "/register-imports/" + uid.String() }

func (f *registerImportFixture) create(key, name string, size int64, hash string) dto.RegisterImportUploadResponse {
	f.t.Helper()
	result := f.call(f.ctx, "POST", registerPath(key)+"/imports", dto.CreateRegisterImportRequest{FileName: name, Size: size, SHA256: hash}, 201)
	var upload dto.RegisterImportUploadResponse
	require.NoError(f.t, json.Unmarshal(result.Body.Bytes(), &upload))
	return upload
}

func (f *registerImportFixture) put(uid id.ID, n int, data []byte, hash string, want int) {
	f.t.Helper()
	f.call(f.ctx, "PUT", importPath(uid)+"/chunks/"+strconv.Itoa(n), dto.PutRegisterImportChunkRequest{
		Content: base64.StdEncoding.EncodeToString(data), SHA256: hash,
	}, want)
}

func (f *registerImportFixture) upload(key, name string, data []byte) id.ID {
	f.t.Helper()
	upload := f.create(key, name, int64(len(data)), importHash(data))
	for n, start := 0, 0; start < len(data); n, start = n+1, start+upload.ChunkSize {
		chunk := data[start:min(len(data), start+upload.ChunkSize)]
		f.put(upload.ID, n, chunk, importHash(chunk), 204)
	}
	return upload.ID
}

func (f *registerImportFixture) queue(key, name string, data []byte, options registerimport.Options) id.ID {
	f.t.Helper()
	uid := f.upload(key, name, data)
	f.call(f.ctx, "POST", importPath(uid)+"/start", options, 202)
	return uid
}

func (f *registerImportFixture) run(uid id.ID, status registerimport.Status) registerimport.Job {
	f.t.Helper()
	worked, err := f.worker.RunOne(f.ctx)
	require.NoError(f.t, err)
	require.True(f.t, worked)
	job := f.job(uid)
	require.Equal(f.t, status, job.Status, job.ErrorCode+" "+job.ErrorMessage)
	return job
}

func (f *registerImportFixture) job(uid id.ID) registerimport.Job {
	f.t.Helper()
	job, err := f.jobs.Get(f.ctx, uid, false)
	require.NoError(f.t, err)
	return job
}

func (f *registerImportFixture) status(uid id.ID) dto.RegisterImportResponse {
	f.t.Helper()
	response := f.call(f.ctx, "GET", importPath(uid), nil, 200)
	var view dto.RegisterImportResponse
	require.NoError(f.t, json.Unmarshal(response.Body.Bytes(), &view))
	return view
}

func (f *registerImportFixture) scalar(statement string, args ...any) int64 {
	f.t.Helper()
	var count int64
	require.NoError(f.t, f.tenants[0].Pool.QueryRow(f.ctx, statement, args...).Scan(&count))
	return count
}

func (f *registerImportFixture) chunks(uid id.ID) int64 {
	f.t.Helper()
	return f.scalar("SELECT count(*) FROM sys_register_import_chunks WHERE import_id=$1", uid)
}

func offerMapping() registerimport.Options {
	return registerimport.Options{Mode: registerimport.Upsert, Mapping: map[string]string{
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

func TestRegisterImportUpload(t *testing.T) {
	t.Run("serialization", testRegisterImportUploadSerialization)
	t.Run("document_reference", testRegisterImportDocumentReference)
	t.Run("chunks", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		data := append(offerCSV("SUP;one;1;CUR;2;да\n"), bytes.Repeat([]byte{'\n'}, registerimport.ChunkSize)...)
		upload := f.create("sub_offer", "offers.csv", int64(len(data)), importHash(data))
		require.Equal(t, 2, upload.Chunks)
		require.Equal(t, registerimport.ChunkSize, upload.ChunkSize)
		first, last := data[:upload.ChunkSize], data[upload.ChunkSize:]
		without := appctx.WithUser(f.ctx, &appctx.UserContext{UserID: f.author.String()})
		for _, operator := range []context.Context{without, f.other} {
			f.call(operator, "PUT", importPath(upload.ID)+"/chunks/1", dto.PutRegisterImportChunkRequest{
				Content: base64.StdEncoding.EncodeToString(last), SHA256: importHash(last),
			}, 403)
			f.call(operator, "POST", importPath(upload.ID)+"/start", offerMapping(), 403)
		}

		f.put(upload.ID, 2, last, importHash(last), 422)
		f.put(upload.ID, 0, last, importHash(last), 422)
		f.put(upload.ID, 0, first, importHash(last), 422)
		f.put(upload.ID, 1, last, importHash(last), 204)
		f.call(f.ctx, "POST", importPath(upload.ID)+"/start", offerMapping(), 422)
		f.put(upload.ID, 0, first, importHash(first), 204)
		f.put(upload.ID, 0, first, importHash(first), 204)
		f.call(f.ctx, "POST", importPath(upload.ID)+"/start", offerMapping(), 202)
		f.put(upload.ID, 0, first, importHash(first), 409)
		f.run(upload.ID, registerimport.Completed)
		require.Zero(t, f.chunks(upload.ID))
		require.Equal(t, int64(1), f.offerCount())

		for _, limit := range []struct {
			name string
			size int64
		}{
			{"large.csv", registerimport.MaxFileSize + 1}, {"large.xlsx", registerimport.MaxWorkbookSize + 1},
		} {
			f.call(f.ctx, "POST", registerPath("sub_offer")+"/imports", dto.CreateRegisterImportRequest{
				FileName: limit.name, Size: limit.size, SHA256: importHash(nil)}, 422)
		}
		f.request(f.ctx, "POST", registerPath("sub_offer")+"/imports", `{"fileName":"f.csv","extra":1}`, 400)
		f.call(appctx.WithUser(f.ctx, &appctx.UserContext{UserID: f.author.String()}), "GET", importPath(upload.ID), nil, 403)
		f.call(f.other, "POST", importPath(upload.ID)+"/cancel", nil, 403)
	})
	t.Run("fields_preview", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		result := f.call(f.other, "GET", registerPath("sub_offer")+"/import/fields", nil, 200)
		var fields registerimport.Fields
		require.NoError(t, json.Unmarshal(result.Body.Bytes(), &fields))
		require.Equal(t, information.NonPeriodic, fields.Periodicity)
		require.Equal(t, []registerimport.Field{
			{Column: "supplier_id", Label: "Поставщик", Type: information.FieldRef, Dimension: true, Required: true, RefKey: "sub_supplier", RefTable: "cat_sub_suppliers"},
			{Column: "article", Label: "Артикул", Type: information.FieldText, Dimension: true, Required: true},
			{Column: "price", Label: "Цена", Type: information.FieldAmount, Currency: "currency_id"},
			{Column: "currency_id", Label: "Валюта", Type: information.FieldRef, Required: true, RefKey: "sub_supplier", RefTable: "cat_sub_suppliers"},
			{Column: "quantity", Label: "Количество", Type: information.FieldQuantity},
			{Column: "flag", Label: "Признак", Type: information.FieldFlag},
		}, fields.Columns)
		require.Contains(t, f.call(f.ctx, "GET", registerPath("sub_rate")+"/import/fields", nil, 200).Body.String(), `"periodicity":"day"`)
		f.call(appctx.WithUser(f.ctx, &appctx.UserContext{UserID: f.author.String()}), "GET", registerPath("sub_offer")+"/import/fields", nil, 403)
		var csv strings.Builder
		expected := make([][]string, 0, 11)
		for n := 1; n <= 11; n++ {
			article, price := "x"+strconv.Itoa(n), strconv.Itoa(n)
			row := []string{"SUP", article, price, "CUR", "1", "да"}
			expected = append(expected, row)
			csv.WriteString(strings.Join(row, ";") + "\n")
		}
		data := offerCSV(csv.String())
		uid := f.upload("sub_offer", "preview.csv", data)
		f.call(f.other, "POST", importPath(uid)+"/preview", nil, 403)
		result = f.call(f.ctx, "POST", importPath(uid)+"/preview", nil, 200)
		var preview registerimport.Preview
		require.NoError(t, json.Unmarshal(result.Body.Bytes(), &preview))
		require.Equal(t, []string{"Поставщик", "Артикул", "Цена", "Валюта", "Количество", "Признак"}, preview.Headers)
		require.Equal(t, offerMapping().Mapping, preview.Mapping)
		require.Equal(t, expected[:10], preview.Rows)
		changed := bytes.ReplaceAll(data, []byte(";x1;"), []byte(";y1;"))
		f.put(uid, 0, changed, importHash(changed), 204)
		f.call(f.ctx, "POST", importPath(uid)+"/start", offerMapping(), 202)
		require.Equal(t, "FILE_HASH_MISMATCH", f.run(uid, registerimport.Failed).ErrorCode)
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
		require.Greater(t, len(data), registerimport.ChunkSize)
		uid := f.queue("sub_offer", "offers.csv", data, offerMapping())
		// Stop the encoding pass between the first two chunks and publish
		// from the monitor: progress must already count the bytes read.
		ticks := controlImportTicks(&f.worker)
		published := make(chan struct{}, 1)
		f.worker.Attempts = importAttemptProbe{Attempts: f.jobs,
			publish: func(ctx context.Context, job registerimport.Job, p registerimport.Progress) (bool, error) {
				ok, err := f.jobs.Publish(ctx, job, p)
				select {
				case published <- struct{}{}:
				default:
				}
				return ok, err
			}}
		var firstPass sync.Once
		f.worker.Service = f.newService(importChunkProbe{Jobs: f.jobs, chunk: func(n int) {
			if n != 1 {
				return
			}
			firstPass.Do(func() {
				select {
				case <-published:
				default:
				}
				ticks.publish <- time.Now()
				receiveImport(t, published)
				p := f.status(uid).Progress
				require.EqualValues(t, registerimport.ChunkSize, p.Bytes)
				require.Less(t, p.Bytes, int64(len(data)))
				require.Equal(t, "reading", p.Phase)
				require.Zero(t, p.Rows)
			})
		}})
		var previous registerimport.Progress
		snapshots := 0
		phases := make(map[string]bool)
		f.worker.Barrier = func(_ context.Context, _ registerimport.Job, point string) error {
			switch point {
			case registerimport.AfterBatch, registerimport.AfterResolve, registerimport.BeforeApply:
				job := f.status(uid)
				require.Equal(t, 1, job.Run)
				p := job.Progress
				require.GreaterOrEqual(t, p.Rows, previous.Rows)
				require.GreaterOrEqual(t, p.Bytes, previous.Bytes)
				require.GreaterOrEqual(t, p.Applied, previous.Applied)
				require.GreaterOrEqual(t, p.ErrorCount, previous.ErrorCount)
				require.Positive(t, p.Bytes)
				require.Positive(t, p.Rows)
				if p.Phase == "applying" {
					require.Positive(t, p.Applied)
				}
				phases[p.Phase] = true
				previous = p
				snapshots++
			}
			return nil
		}
		job := f.run(uid, registerimport.Completed)
		require.EqualValues(t, rows, job.Result.Written)
		require.EqualValues(t, rows, job.Progress.Rows)
		require.EqualValues(t, rows, job.Progress.Applied)
		require.EqualValues(t, len(data), job.Progress.Bytes)
		require.Equal(t, map[string]bool{"reading": true, "resolving": true, "checking": true, "applying": true}, phases)
		require.Greater(t, snapshots, 20)
		require.EqualValues(t, rows+1, f.offerCount())
		require.EqualValues(t, rows, f.scalar(`SELECT count(*) FROM reg_sub_offer WHERE supplier_id=$1 AND currency_id=$2
			AND quantity=15000 AND flag AND article<>'other' AND article=lpad((price-1)::text,6,'0') AND price BETWEEN 1 AND $3`, f.supplier, f.currency, rows))
		require.Equal(t, importOffer{Supplier: f.supplier, Article: "other", Price: 5, Currency: f.currency}, f.offerAt("other"))
		require.EqualValues(t, 1, f.scalar("SELECT count(*) FROM sys_event_log WHERE event_type='register_import.finished' AND entity_id=$1", uid))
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
		require.EqualValues(t, count, f.run(uid, registerimport.Completed).Result.Written)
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
	f.exec("UPDATE sys_register_imports SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1", uid)
}

type importDocumentReference struct {
	information.RecordBase
	Document id.ID  `db:"document_id" meta:"ref:fleet_waybill" register:"dimension"`
	Value    string `db:"value" register:"resource"`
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
	v1.RegisterInformationImportRoutes(f.router.Group(""), factories, registry)
	f.ctx = f.admin
	fields := f.call(f.ctx, "GET", registerPath(register.Key())+"/import/fields", nil, 200)
	require.NotContains(t, fields.Body.String(), table)
	uid := f.upload(register.Key(), "document.csv", []byte("Документ\n"+id.New().String()+"\n"))
	response := f.call(f.ctx, "POST", importPath(uid)+"/start", registerimport.Options{
		Mode: registerimport.Upsert, Mapping: map[string]string{"Документ": "document_id"},
	}, 422)
	require.Contains(t, response.Body.String(), "Ссылка регистра должна вести на справочник")
	require.Equal(t, registerimport.Uploading, f.job(uid).Status)
}

type importChunkProbe struct {
	registerimport.Jobs
	chunk func(n int)
}

func (p importChunkProbe) Chunk(ctx context.Context, uid id.ID, n int) ([]byte, error) {
	p.chunk(n)
	return p.Jobs.Chunk(ctx, uid, n)
}
