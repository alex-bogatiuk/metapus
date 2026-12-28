//go:build integration

package content_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type priceListFixture struct {
	processing string
	t          *testing.T
	db         *sdktest.Tenant
	reg        *registry.Registry
	policies   *security.PolicyEngine
	reads      *readaccess.Service
	router     *gin.Engine
	author     appctx.UserContext

	supplier, currency, foreign, bosch id.ID
}

func newPriceListFixture(t *testing.T) *priceListFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	f := &priceListFixture{processing: core.Key, t: t, db: sdktest.NewTenant(t, content.Automotive()), reg: sdktest.Compose(content.Automotive()),
		supplier: id.New(), currency: id.New(), foreign: id.New(), bosch: id.New()}
	var err error
	f.policies, err = sdktest.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(f.policies.Stop)
	f.reads = sdktest.NewAuthorizedReadService(sdktest.BuildReadRegistry(f.reg), f.policies)
	f.router = gin.New()
	f.router.Use(sdktest.ErrorHandler())
	sdktest.RegisterProcessingRoutes(f.router.Group(""), f.reg, nil, nil)

	f.author = appctx.UserContext{UserID: id.New().String()}
	f.exec(`INSERT INTO auth_users(id,email,password_hash,is_admin,first_name,last_name) VALUES ($1,'purchaser@example.test','fixture',false,'Имя','Фамилия')`, f.author.UserID)
	f.exec(`INSERT INTO auth_user_roles(user_id,role_id) SELECT $1, id FROM auth_roles WHERE code = $2`, f.author.UserID, trade.RolePurchaser)
	require.NoError(t, f.db.Pool.QueryRow(t.Context(), `SELECT array_agg(p.code) FROM auth_roles r JOIN auth_role_permissions rp ON rp.role_id = r.id
		JOIN auth_permissions p ON p.id = rp.permission_id WHERE r.code = $1`, trade.RolePurchaser).Scan(&f.author.Permissions))

	f.exec(`INSERT INTO cat_currencies (id, code, name, iso_code, symbol, decimal_places, is_base) VALUES ($1,'RUB-T','Рубль','RUB','₽',2,TRUE), ($2,'EUR-T','Евро','EUR','€',2,FALSE)`, f.currency, f.foreign)
	f.exec(`INSERT INTO cat_counterparties (id, code, name) VALUES ($1,'SUP-1','ООО «Детали»')`, f.supplier)
	f.exec(`INSERT INTO cat_part_brands (id, code, name, spelling) VALUES ($1,'BR-1','Bosch','BOSCH')`, f.bosch)
	return f
}

func (f *priceListFixture) exec(statement string, args ...any) {
	f.t.Helper()
	_, err := f.db.Pool.Exec(f.t.Context(), statement, args...)
	require.NoError(f.t, err)
}

func (f *priceListFixture) call(method, path string, body any, status int, out any) {
	f.t.Helper()
	f.callAs(f.author, method, path, body, status, out)
}

func (f *priceListFixture) callAs(user appctx.UserContext, method, path string, body any, status int, out any) {
	f.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(f.t, err)
	req := httptest.NewRequestWithContext(sdktest.WithReadService(f.db.Context(user), f.reads), method, "/processings/"+f.processing+"/"+path, strings.NewReader(string(raw)))
	req.Header.Set("Idempotency-Key", id.New().String())
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	require.Equal(f.t, status, w.Code, w.Body.String())
	if out != nil {
		require.NoError(f.t, json.Unmarshal(w.Body.Bytes(), out))
	}
}

func (f *priceListFixture) upload(content string) string {
	f.t.Helper()
	return f.uploadFile("прайс.csv", content)
}

func (f *priceListFixture) uploadFile(name, content string) string {
	f.t.Helper()
	sum := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(sum[:])
	var file struct {
		ID string `json:"id"`
	}
	f.call("POST", "files", map[string]any{"fileName": name, "size": len(content), "sha256": hash}, 201, &file)
	f.call("PUT", "files/"+file.ID+"/chunks/0", map[string]any{"content": base64.StdEncoding.EncodeToString([]byte(content)), "sha256": hash}, 204, nil)
	return file.ID
}

func (f *priceListFixture) params(file string, changes map[string]any) map[string]any {
	p := map[string]any{
		"file": file, "supplierId": f.supplier, "currencyId": f.currency, "mode": "replace", "maxChange": 30, "changes": "hold",
		"articleColumn": "Артикул", "brandColumn": "Бренд", "nameColumn": "Название", "priceColumn": "Цена", "stockColumn": "Остаток", "brands": []any{},
	}
	for key, value := range changes {
		p[key] = value
	}
	return p
}

type priceListJob struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	ErrorMessage string `json:"errorMessage"`
	Progress     struct {
		Applied int64 `json:"applied"`
	} `json:"progress"`
	Result struct {
		Message string      `json:"message"`
		Data    core.Report `json:"data"`
	} `json:"result"`
}

// run submits a command and executes it as the worker does.
func (f *priceListFixture) run(command string, params map[string]any) (job priceListJob) {
	f.t.Helper()
	var reply struct {
		JobID string `json:"jobId"`
	}
	f.call("POST", "commands/"+command+"/run", params, 202, &reply)
	worked, err := sdktest.RunProcessing(f.db.Context(appctx.UserContext{}), f.reg, f.policies, "processing."+f.processing+"."+command)
	require.NoError(f.t, err)
	require.True(f.t, worked)
	f.call("GET", "commands/"+command+"/jobs/"+reply.JobID, nil, 200, &job)
	return job
}

func (f *priceListFixture) completed(command string, params map[string]any) core.Report {
	f.t.Helper()
	job := f.run(command, params)
	require.Equal(f.t, "completed", job.Status, job.ErrorMessage)
	return job.Result.Data
}

// offers are the supplier's offers as "article brand": price.
func (f *priceListFixture) offers() map[string]int64 {
	f.t.Helper()
	rows, err := f.db.Pool.Query(f.t.Context(), `SELECT o.article || ' ' || b.name, o.price FROM reg_supplier_offers o JOIN cat_part_brands b ON b.id = o.brand_id WHERE o.supplier_id = $1`, f.supplier)
	require.NoError(f.t, err)
	defer rows.Close()
	offers := map[string]int64{}
	for rows.Next() {
		var key string
		var price int64
		require.NoError(f.t, rows.Scan(&key, &price))
		offers[key] = price
	}
	require.NoError(f.t, rows.Err())
	return offers
}

func (f *priceListFixture) count(query string, args ...any) (n int) {
	f.t.Helper()
	require.NoError(f.t, f.db.Pool.QueryRow(f.t.Context(), query, args...).Scan(&n))
	return n
}

const _firstPrice = `Артикул;Бренд;Название;Цена;Остаток
0 986 494 524;BOSCH;Колодки;1 000,00;>10
0986494524;Bosch;Колодки дешевле;900,00;2
W 712/75;MANN-FILTER;Фильтр масляный;450,00;5
OC 90;Mann Filter;Фильтр;300,00;
C 25 101;MAHLE;Фильтр воздушный;700,00;1
F 026;BOSCH;Фильтр топливный;звоните;1
;BOSCH;Без артикула;10,00;1
`

// The purchaser reads the columns, checks, decides on the brands and loads:
// the offers, the brands and the document appear together.
func TestPriceListIsCheckedAndLoaded(t *testing.T) {
	f := newPriceListFixture(t)
	file := f.upload(_firstPrice)

	var columns struct {
		Data struct {
			Headers []string   `json:"headers"`
			Rows    [][]string `json:"rows"`
		} `json:"data"`
	}
	f.call("POST", "commands/columns/preview", map[string]any{"file": file}, 200, &columns)
	require.Equal(t, []string{"Артикул", "Бренд", "Название", "Цена", "Остаток"}, columns.Data.Headers)
	require.Len(t, columns.Data.Rows, 5)

	report := f.completed("check", f.params(file, nil))
	require.Equal(t, core.Report{
		Lines: 7, Added: 1, Skipped: 2, Unbranded: 3, BrandCount: 2,
		Brands: []core.UnknownBrand{
			{Name: "MANN-FILTER", Lines: 2, Example: "Фильтр масляный"}, {Name: "MAHLE", Lines: 1, Example: "Фильтр воздушный"},
		},
		Deviations: []core.Deviation{}, Currency: "RUB", Places: 2,
	}, report)
	require.Empty(t, f.offers(), "a check writes nothing")

	params := f.params(file, map[string]any{"brands": []any{
		map[string]any{"name": "MANN-FILTER", "create": true, "brandId": nil},
		map[string]any{"name": "MAHLE", "create": false, "brandId": f.bosch},
	}})
	require.Equal(t, 4, f.completed("check", params).Added)
	require.Equal(t, 1, f.count(`SELECT count(*) FROM cat_part_brands`), "a check creates no brands")

	job := f.run("load", params)
	require.Equal(t, "completed", job.Status, job.ErrorMessage)
	require.Equal(t, 4, job.Result.Data.Added)
	require.EqualValues(t, 4, job.Progress.Applied)
	require.Equal(t, "1", job.Result.Data.Rate)
	require.Equal(t, job.ID, job.Result.Data.DocumentID.String(), "the document has the ID of its run")
	require.Equal(t, map[string]int64{"0986494524 Bosch": 90000, "W71275 MANN-FILTER": 45000, "OC90 MANN-FILTER": 30000, "C25101 Bosch": 70000}, f.offers())
	require.Equal(t, 1, f.count(`SELECT count(*) FROM cat_part_brand_synonyms WHERE spelling = 'MAHLE' AND owner_id = $1 AND code != ''`, f.bosch))
	require.Equal(t, 1, f.count(`SELECT count(*) FROM reg_supplier_offers WHERE article = 'OC90' AND NOT stock_known AND stock = 0`))
	require.Equal(t, 1, f.count(`SELECT count(*) FROM doc_price_list_loads WHERE id = $1 AND created_by = $2 AND number LIKE 'ПЛ-%' AND author LIKE '%Фамилия%' AND file_name = 'прайс.csv'
		AND lines = 7 AND added = 4 AND skipped = 2 AND rate = 1`, job.ID, f.author.UserID))
	require.Equal(t, 1, f.count(`SELECT count(*) FROM sys_event_log WHERE entity_id = $1 AND entity_type = 'price_list_load' AND event_type LIKE '%create%'`, job.ID))

	var problems []struct {
		Line    int    `json:"line"`
		Column  string `json:"column"`
		Message string `json:"message"`
	}
	f.call("GET", "commands/load/jobs/"+job.ID+"/errors", nil, 200, &problems)
	require.Len(t, problems, 2)
	require.Equal(t, 7, problems[0].Line)
	require.Equal(t, "Цена", problems[0].Column)

	again := f.completed("check", params)
	require.Equal(t, 4, again.Same, "the same file changes nothing")
	require.Zero(t, again.Added+again.Changed+again.Removed)
}

// Prices that moved too far and lines that cannot be read keep the present
// offers, unless the purchaser accepts the prices.
func TestPriceListKeepsWhatIsNotAccepted(t *testing.T) {
	f := newPriceListFixture(t)
	f.completed("load", f.params(f.upload("Артикул;Бренд;Название;Цена;Остаток\nA1;Bosch;Один;100;1\nA2;Bosch;Два;100;1\nA3;Bosch;Три;100;1\nA4;Bosch;Четыре;100;1\n"), nil))
	next := f.upload("Артикул;Бренд;Название;Цена;Остаток\nA1;Bosch;Один;120;1\nA2;Bosch;Два;500;1\nA3;Bosch;Три;по запросу;1\nA5;Bosch;Пять;100;1\n")

	report := f.completed("check", f.params(next, nil))
	require.Equal(t, []core.Deviation{{Line: 3, Article: "A2", Brand: "Bosch", Name: "Два", OldPrice: 10000, NewPrice: 50000}}, report.Deviations)
	require.Equal(t, []int{1, 1, 2, 1, 1}, []int{report.Added, report.Changed, report.Held, report.Removed, report.DeviationNo})

	f.completed("load", f.params(next, map[string]any{"mode": "update"}))
	require.Equal(t, map[string]int64{"A1 Bosch": 12000, "A2 Bosch": 10000, "A3 Bosch": 10000, "A4 Bosch": 10000, "A5 Bosch": 10000}, f.offers())

	f.completed("load", f.params(next, nil))
	require.Equal(t, map[string]int64{"A1 Bosch": 12000, "A2 Bosch": 10000, "A3 Bosch": 10000, "A5 Bosch": 10000}, f.offers(), "replacing removes only what the file does not name")

	report = f.completed("load", f.params(next, map[string]any{"changes": "accept"}))
	require.Equal(t, 1, report.Changed)
	require.EqualValues(t, 50000, f.offers()["A2 Bosch"])
	require.Equal(t, 4, f.count(`SELECT count(*) FROM doc_price_list_loads`))
}

func TestPriceListRateAndAccess(t *testing.T) {
	f := newPriceListFixture(t)
	file := f.upload("Артикул;Цена\nA1;10,50\n")
	foreign := map[string]any{"currencyId": f.foreign, "brandColumn": "", "nameColumn": "", "stockColumn": "", "brandId": f.bosch}
	var problem struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	f.call("POST", "commands/load/run", f.params(file, foreign), 400, &problem)
	require.Contains(t, problem.Message+problem.Error.Message, "курс")
	foreign["rate"] = "91.25"
	require.Equal(t, "91.25", f.completed("load", f.params(file, foreign)).Rate)
	require.Equal(t, map[string]int64{"A1 Bosch": 1050}, f.offers())

	// The same part in another currency is loaded; its price is not compared.
	foreign["currencyId"] = f.currency
	foreign["rate"] = nil
	report := f.completed("load", f.params(file, foreign))
	require.Equal(t, []int{1, 1, 0}, []int{report.Changed, report.Recurrency, report.DeviationNo})

	empty := f.run("load", f.params(f.upload("Артикул;Бренд;Название;Цена;Остаток\nA9;Неизвестный;Девять;1;1\n"), nil))
	require.Equal(t, "failed", empty.Status, "a price list without offers does not wipe the supplier's")
	require.Contains(t, empty.ErrorMessage, "нет предложений")
	require.Len(t, f.offers(), 1)
	wrong := f.run("check", f.params(file, map[string]any{"priceColumn": "Опт"}))
	require.Equal(t, "failed", wrong.Status)

	limited := f.author
	limited.Permissions = []string{"processing:load_price_list:run", "catalog:counterparty:read", "catalog:currency:read", "catalog:part_brand:read"}
	decide := func(decision map[string]any) map[string]any {
		return f.params(file, map[string]any{"brands": []any{decision}})
	}
	f.callAs(limited, "POST", "commands/load/run", decide(map[string]any{"name": "NEW", "create": true, "brandId": nil}), 403, nil)
	f.callAs(limited, "POST", "commands/load/run", decide(map[string]any{"name": "NEW", "create": false, "brandId": f.bosch}), 403, nil)
	limited.Permissions = nil
	f.callAs(limited, "POST", "files", map[string]any{"fileName": "a.csv", "size": 1, "sha256": strings.Repeat("0", 64)}, 403, nil)
	f.call("POST", "commands/check/run", f.params(file, map[string]any{"supplierId": id.New()}), 400, nil)
}

// A spelling belongs to one brand, whether it is a name or a synonym.
func TestBrandSpellingsAreUnique(t *testing.T) {
	f := newPriceListFixture(t)
	call := serveItems(t, f.db)
	status, mann := call("POST", "/catalog/part-brands", `{"code":"","name":" MANN-FILTER ","country":"DE","original":false,"quality":"premium"}`)
	require.Equal(t, 201, status, mann)
	require.Equal(t, "MANNFILTER", mann["spelling"])
	status, body := call("POST", "/catalog/part-brands", `{"name":"Mann Filter"}`)
	require.Equal(t, 422, status, body)
	synonyms := registeredSynonyms(t, f)
	ctx := sdktest.WithReadService(f.db.AdminContext(), f.reads)
	synonym := func(owner, name string) error {
		service, err := synonyms(ctx)
		require.NoError(t, err)
		return service.Create(ctx, &part_brand_synonym.PartBrandSynonym{Catalog: entity.NewCatalog("", name), Owned: entity.Owned{OwnerID: id.MustParse(owner)}})
	}
	require.ErrorContains(t, synonym(f.bosch.String(), "mannfilter"), "MANN-FILTER")
	require.NoError(t, synonym(mann["id"].(string), "MANN HUMMEL"))
	require.ErrorContains(t, synonym(f.bosch.String(), "Mann-Hummel"), "MANN-FILTER")
	require.Error(t, synonym(id.New().String(), "NEW"), "a synonym needs its brand")
	status, body = call("POST", "/catalog/part-brands", `{"name":"MannHummel"}`)
	require.Equal(t, 422, status, body)
}

// registeredSynonyms is the service of the synonyms as a processing gets it.
func registeredSynonyms(t *testing.T, f *priceListFixture) func(context.Context) (*domain.CatalogService[*part_brand_synonym.PartBrandSynonym], error) {
	t.Helper()
	for _, catalog := range f.reg.Catalogs() {
		if synonyms, ok := catalog.(*registry.AutoCatalog[part_brand_synonym.PartBrandSynonym, *part_brand_synonym.PartBrandSynonym]); ok {
			return synonyms.ServiceFor
		}
	}
	t.Fatal("the synonyms are not registered")
	return nil
}
