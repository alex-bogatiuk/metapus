//go:build integration

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

func (f *registerImportFixture) errors(uid id.ID, after, limit int) []registerimport.RowError {
	f.t.Helper()
	response := f.call(f.ctx, "GET", fmt.Sprintf("%s/errors?after=%d&limit=%d", importPath(uid), after, limit), nil, 200)
	var rows []registerimport.RowError
	require.NoError(f.t, json.Unmarshal(response.Body.Bytes(), &rows))
	return rows
}

func TestRegisterImportErrors(t *testing.T) {
	t.Run("row_errors", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		f.addSupplier("AMB1", "Неоднозначный", f.org, false)
		f.addSupplier("AMB2", "Неоднозначный", f.org, false)
		f.addSupplier("FOLDER", "Группа", f.org, true)
		marked := f.addSupplier("MARKED", "Помечен", f.org, false)
		f.exec("UPDATE cat_sub_suppliers SET deletion_mark=true WHERE id=$1", marked)
		f.exec("INSERT INTO reg_sub_offer VALUES ($1,'kept',14,$2,12,true)", f.supplier, f.currency)
		before := f.offerAt("kept")
		uid := f.queue("sub_offer", "bad.csv", offerCSV(strings.Join([]string{
			"SUP;one;1;CUR;bad;да",
			"SUP;;1;CUR;2;да",
			"SUP;currency;1;;2;да",
			"unknown;absent;1;CUR;2;да",
			"Неоднозначный;many;1;CUR;2;да",
			"FOLDER;folder;1;CUR;2;да",
			"MARKED;marked;1;CUR;2;да",
			"SUP;repeat;1;CUR;2;да",
			"SUP;repeat;2;CUR;3;да",
		}, "\n")), offerMapping())
		job := f.run(uid, registerimport.Failed)
		require.EqualValues(t, 10, job.Progress.ErrorCount)
		issues := f.errors(uid, 0, 100)
		got := make([]string, 0, len(issues))
		for _, issue := range issues {
			got = append(got, fmt.Sprintf("%d:%s:%s", issue.Line, issue.Column, issue.Code))
		}
		require.Equal(t, []string{
			"2:quantity:VALIDATION_ERROR", "3:article:VALIDATION_ERROR", "4:price:VALIDATION_ERROR", "4:currency_id:VALIDATION_ERROR",
			"5:supplier_id:REFERENCE_NOT_FOUND", "6:supplier_id:AMBIGUOUS_REFERENCE", "7:supplier_id:REFERENCE_NOT_FOUND",
			"8:supplier_id:REFERENCE_NOT_FOUND", "9:supplier_id:DUPLICATE_KEY", "10:supplier_id:DUPLICATE_KEY",
		}, got)
		require.EqualValues(t, 1, f.offerCount())
		require.Equal(t, before, f.offerAt("kept"))
		require.Zero(t, f.chunks(uid))
	})
	t.Run("authorized_references", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		visible := f.addSupplier("VISIBLE", "Совпадение", f.org, false)
		rls := f.addSupplier("RLS", "Совпадение", f.otherOrg, false)
		cel := f.addSupplier("CEL", "Совпадение", f.org, false)
		f.exec(`INSERT INTO auth_security_policy_rules(profile_id,name,description,entity_name,actions,effect,expression)
			VALUES ($1,'Скрытый элемент','','sub_supplier',ARRAY['read'],'deny','doc.code == "CEL"')`, f.profile)
		csv := offerCSV("совпадение;x;1;рубль;2;да\n")
		cp1251, err := charmap.Windows1251.NewEncoder().Bytes(csv)
		require.NoError(t, err)
		uid := f.queue("sub_offer", "scope.csv", cp1251, offerMapping())
		f.run(uid, registerimport.Completed)
		require.Equal(t, visible, f.offerAt("x").Supplier)
		f.exec(`INSERT INTO auth_security_profile_field_policies(profile_id,entity_name,action,allowed_fields)
			VALUES ($1,'sub_supplier','read',ARRAY['name'])`, f.profile)
		uid = f.queue("sub_offer", "hidden.csv", offerCSV(fmt.Sprintf("VISIBLE;y;1;Рубль;2;да\n%s;z;1;Рубль;2;да\n%s;w;1;Рубль;2;да\n", rls, cel)), offerMapping())
		f.run(uid, registerimport.Failed)
		issues := f.errors(uid, 0, 100)
		require.Len(t, issues, 3)
		for i, issue := range issues {
			require.Equal(t, i+2, issue.Line)
			require.Equal(t, "supplier_id", issue.Column)
			require.Equal(t, "REFERENCE_NOT_FOUND", issue.Code)
			require.Equal(t, "Элемент не найден", issue.Message)
		}
		f.exec(`DELETE FROM auth_role_permissions rp USING auth_permissions p
			WHERE rp.permission_id=p.id AND p.code='catalog:sub_supplier:read' AND rp.role_id IN
			(SELECT id FROM auth_roles WHERE code='operator')`)
		uid = f.queue("sub_offer", "uuid.csv", offerCSV(fmt.Sprintf("%s;y;1;%s;2;да\n", visible, f.currency)), offerMapping())
		f.run(uid, registerimport.Failed)
		issues = f.errors(uid, 0, 100)
		require.Len(t, issues, 2)
		for _, issue := range issues {
			require.Equal(t, "REFERENCE_NOT_FOUND", issue.Code)
		}
		require.EqualValues(t, 1, f.offerCount())
	})
	t.Run("sequence_cursor", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		var data strings.Builder
		data.WriteString("Признак;Поставщик;Количество;Артикул;Валюта;Цена\n")
		for i := range 500 {
			fmt.Fprintf(&data, "bad;SUP;bad;sku%d;CUR;bad\n", i)
		}
		uid := f.queue("sub_offer", "errors.csv", []byte(data.String()), offerMapping())
		job := f.run(uid, registerimport.Failed)
		require.EqualValues(t, 1500, job.Progress.ErrorCount)
		require.EqualValues(t, 1000, f.scalar("SELECT count(*) FROM sys_register_import_errors WHERE import_id=$1", uid))
		for i := range 1000 {
			row := f.errors(uid, i, 1)
			require.Len(t, row, 1)
			require.Equal(t, i+1, row[0].Seq)
			require.Equal(t, 2+i/3, row[0].Line)
			require.Equal(t, []string{"flag", "quantity", "price"}[i%3], row[0].Column)
		}
		require.Empty(t, f.errors(uid, 1000, 1))
		require.Zero(t, f.offerCount())
	})
}

func replaceOptions() registerimport.Options {
	options := offerMapping()
	options.Mode = registerimport.Replace
	options.Scope = map[string]string{"supplier_id": "SUP"}
	return options
}

func testRegisterImportReplace(t *testing.T) {
	t.Run("scope", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		other := f.addSupplier("OTHER", "Другой", f.org, false)
		f.exec("INSERT INTO reg_sub_offer VALUES ($1,'delete',19,$2,20,false),($3,'keep',17,$2,20,false)", f.supplier, f.currency, other)
		opt := replaceOptions()
		delete(opt.Mapping, "Поставщик")
		csv := []byte("Артикул;Цена;Валюта;Количество;Признак\nnew;37;CUR;6;да\n")
		uid := f.queue("sub_offer", "replacement.csv", csv, opt)
		job := f.run(uid, registerimport.Completed)
		require.EqualValues(t, 1, job.Result.Deleted)
		require.EqualValues(t, 1, job.Result.Written)
		require.EqualValues(t, 2, f.offerCount())
		require.Equal(t, f.supplier, f.offerAt("new").Supplier)
		require.Equal(t, other, f.offerAt("keep").Supplier)

		bad := f.upload("sub_offer", "outside.csv", offerCSV("OTHER;new;19;CUR;1;да\n"))
		opt = replaceOptions()
		opt.Scope = nil
		f.call(f.ctx, "POST", importPath(bad)+"/start", opt, 422)
		opt.Scope = map[string]string{}
		f.call(f.ctx, "POST", importPath(bad)+"/start", opt, 422)
		opt.Scope = map[string]string{"supplier_id": " "}
		f.call(f.ctx, "POST", importPath(bad)+"/start", opt, 422)
		f.call(f.ctx, "POST", importPath(bad)+"/start", replaceOptions(), 202)
		f.run(bad, registerimport.Failed)
		require.Equal(t, "OUTSIDE_SCOPE", f.errors(bad, 0, 2)[0].Code)

		opt = replaceOptions()
		opt.Scope["supplier_id"] = "missing-scope"
		bad = f.queue("sub_offer", "unknown_scope.csv", offerCSV("SUP;new;19;CUR;invalid;да\n"), opt)
		f.run(bad, registerimport.Failed)
		issues := f.errors(bad, 0, 2)
		require.Len(t, issues, 2)
		require.Equal(t, "REFERENCE_NOT_FOUND", issues[0].Code)
		require.Zero(t, issues[0].Line)
		require.Equal(t, 2, issues[1].Line)
		require.Equal(t, "quantity", issues[1].Column)
		require.EqualValues(t, 2, f.offerCount())
		require.EqualValues(t, 37, f.offerAt("new").Price)
	})
	t.Run("periods", func(t *testing.T) {
		f := newRegisterImportFixture(t)
		other := f.addSupplier("RATES", "Курсы", f.org, false)
		f.exec("INSERT INTO reg_sub_rate VALUES ('2026-12-01Z',$1,123),('2026-12-02Z',$1,124),('2026-12-01Z',$2,125)", f.supplier, other)
		opt := registerimport.Options{Mode: registerimport.Replace, Scope: map[string]string{"supplier_id": "SUP"}, Mapping: map[string]string{"Дата": "period", "Курс": "quantity"}}
		bad := f.upload("sub_rate", "rate.csv", []byte("Дата;Курс\n02.12.2026;3\n"))
		f.call(f.ctx, "POST", importPath(bad)+"/start", opt, 422)
		opt.Period = "01.12.2026"
		f.call(f.ctx, "POST", importPath(bad)+"/start", opt, 202)
		f.run(bad, registerimport.Failed)
		require.Equal(t, "OUTSIDE_SCOPE", f.errors(bad, 0, 2)[0].Code)
		ok := f.queue("sub_rate", "rate.csv", []byte("Дата;Курс\n01.12.2026;7\n"), opt)
		f.run(ok, registerimport.Completed)
		require.EqualValues(t, 70000, f.scalar("SELECT quantity FROM reg_sub_rate WHERE period='2026-12-01Z' AND supplier_id=$1", f.supplier))
		require.EqualValues(t, 124, f.scalar("SELECT quantity FROM reg_sub_rate WHERE period='2026-12-02Z' AND supplier_id=$1", f.supplier))
		require.EqualValues(t, 125, f.scalar("SELECT quantity FROM reg_sub_rate WHERE period='2026-12-01Z' AND supplier_id=$1", other))

		tick := registerimport.Options{Mode: registerimport.Replace, Scope: map[string]string{"name": "ticks"}, Period: "02.12.2026 10:11:12",
			Mapping: map[string]string{"Дата": "period", "Курс": "quantity"}}
		ok = f.queue("sub_tick", "tick.csv", []byte("Дата;Курс\n02.12.2026 10:11:12.713;8\n"), tick)
		f.run(ok, registerimport.Completed)
		saved, err := f.tick.Records(f.ctx, nil, time.Time{}, time.Time{})
		require.NoError(t, err)
		require.Len(t, saved, 1)
		require.True(t, saved[0].Period.Equal(time.Date(2026, 12, 2, 10, 11, 12, 0, time.UTC)))
		require.Equal(t, "ticks", saved[0].Name)
		index := registerimport.Options{
			Mode: registerimport.Replace, Scope: map[string]string{"quantity": "2"}, Period: "02.12.2026",
			Mapping: map[string]string{"Дата": "period", "Курс": "quantity"},
		}
		bad = f.upload("sub_index", "index.csv", []byte("Дата;Курс\n02.12.2026;2\n"))
		response := f.call(f.ctx, "POST", importPath(bad)+"/start", index, 422)
		require.Contains(t, response.Body.String(), `"code":"VALIDATION_ERROR"`)
		require.Contains(t, response.Body.String(), "Замещение требует регистра с измерениями")
		require.Equal(t, registerimport.Uploading, f.job(bad).Status)
	})
}

func testRegisterImportPeriod(t *testing.T) {
	f := newRegisterImportFixture(t)
	opt := registerimport.Options{Mode: registerimport.Upsert, Mapping: map[string]string{"Поставщик": "supplier_id", "Курс": "quantity"}}
	uid := f.upload("sub_rate", "rate.csv", []byte("Поставщик;Курс\nSUP;3\n"))
	f.call(f.ctx, "POST", importPath(uid)+"/start", opt, 422)
	opt.Period = "02.12.2026"
	f.call(f.ctx, "POST", importPath(uid)+"/start", opt, 202)
	f.run(uid, registerimport.Completed)
	opt.Period = ""
	opt.Mapping["Дата"] = "period"
	uid = f.queue("sub_rate", "rates.csv", []byte("Поставщик;Курс;Дата\nSUP;5;03.12.2026\n"), opt)
	f.run(uid, registerimport.Completed)
	rates, err := f.rate.Records(f.ctx, nil, time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Len(t, rates, 2)
	for i, rate := range rates {
		require.True(t, rate.Period.Equal(time.Date(2026, 12, 2+i, 0, 0, 0, 0, time.UTC)))
		require.Equal(t, f.supplier, rate.Supplier)
	}
	require.Equal(t, types.Quantity(30000), rates[0].Quantity)
	require.Equal(t, types.Quantity(50000), rates[1].Quantity)
	for _, data := range []string{"Поставщик;Курс;Дата", "Поставщик;Курс;Дата\n\n;;\n   \n"} {
		uid := f.queue("sub_rate", "empty.csv", []byte(data), opt)
		require.Equal(t, "EMPTY_FILE", f.run(uid, registerimport.Failed).ErrorCode)
		require.EqualValues(t, 2, f.scalar("SELECT count(*) FROM reg_sub_rate"))
	}
}

type countedImportChunks struct {
	registerimport.Jobs
	read []int
}

func (r *countedImportChunks) Chunk(ctx context.Context, uid id.ID, n int) ([]byte, error) {
	r.read = append(r.read, n)
	return r.Jobs.Chunk(ctx, uid, n)
}

func TestRegisterImportCSVTwoPasses(t *testing.T) {
	f := newRegisterImportFixture(t)
	var input strings.Builder
	input.WriteString("supplier_id;article;price;currency_id;quantity;flag\n")
	for i := range 11 {
		fmt.Fprintf(&input, "SUP;sku%d;%d;CUR;1;yes\n", i, i)
	}
	input.WriteString(strings.Repeat("\n", registerimport.ChunkSize))
	input.WriteString("SUP;деталь;41;CUR;1;да\n")
	data, err := charmap.Windows1251.NewEncoder().String(input.String())
	require.NoError(t, err)
	uid := f.upload("sub_offer", "fallback.csv", []byte(data))
	response := f.call(f.ctx, "POST", importPath(uid)+"/preview", nil, 200)
	var preview registerimport.Preview
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
	require.Len(t, preview.Rows, 10)
	f.call(f.ctx, "POST", importPath(uid)+"/start", registerimport.Options{Mode: registerimport.Upsert, Mapping: preview.Mapping}, 202)
	chunks := &countedImportChunks{Jobs: f.jobs}
	f.worker.Service = f.newService(chunks)
	job := f.run(uid, registerimport.Completed)
	require.Equal(t, []int{0, 1, 0, 1}, chunks.read)
	require.EqualValues(t, len(data), job.Progress.Bytes)
	require.EqualValues(t, 12, job.Result.Written)
	require.EqualValues(t, 41, f.offerAt("деталь").Price)
}
