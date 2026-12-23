//go:build integration

package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

type importNotice struct {
	Title, Message, Severity, Link string
}

func (f *registerImportFixture) notices() []importNotice {
	f.t.Helper()
	rows, err := f.tenants[0].Pool.Query(f.ctx, `SELECT title, message, severity, coalesce(link,'')
		FROM sys_notifications WHERE user_id=$1 ORDER BY created_at, id`, f.author)
	require.NoError(f.t, err)
	defer rows.Close()
	var notices []importNotice
	for rows.Next() {
		var n importNotice
		require.NoError(f.t, rows.Scan(&n.Title, &n.Message, &n.Severity, &n.Link))
		notices = append(notices, n)
	}
	require.NoError(f.t, rows.Err())
	return notices
}

func TestRegisterImportNotices(t *testing.T) {
	f := newRegisterImportFixture(t)
	link := func(uid id.ID) string {
		return loadPath + "?command=" + f.command(uid) + "&job=" + uid.String()
	}

	done := f.queuedOffer(12)
	f.run(done, operation.Completed)

	dry := offerMapping()
	dry.DryRun = true
	checked := f.queue("sub_offer", "dry.csv", offerCSV("SUP;one;5;CUR;2;да\nSUP;two;6;CUR;2;да\n"), dry)
	f.run(checked, operation.Completed)

	bad := f.queue("sub_offer", "bad.csv", offerCSV("SUP;x;не число;CUR;2;да\nSUP;y;7;CUR;много;да\n"), offerMapping())
	f.run(bad, operation.Failed)

	cancelled := f.queuedOffer(14)
	f.cancel(cancelled, 204)
	require.Equal(t, operation.Cancelled, f.job(cancelled).Status)

	require.Equal(t, []importNotice{
		{"Обработка завершена", "«Загрузка регистров сведений» — Загрузить: «Регистр sub_offer», offers.csv: записано 1, удалено 0", "success", link(done)},
		{"Обработка завершена", "«Загрузка регистров сведений» — Проверить: «Регистр sub_offer», dry.csv: будет записано 2, удалено 0", "success", link(checked)},
		{"Обработка не выполнена", "«Загрузка регистров сведений» — Загрузить: «Регистр sub_offer», bad.csv: в файле есть ошибки, ошибок: 2", "error", link(bad)},
	}, f.notices())
}

func TestRegisterImportFindReferences(t *testing.T) {
	f := newRegisterImportFixture(t)
	require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("one", 1)))
	require.NoError(t, f.offer.Set(f.ctx, f.offerRecord("two", 2)))
	find := func(target id.ID) dto.FindReferencesResponse {
		var found dto.FindReferencesResponse
		body := domain.FindReferencesRequest{EntityName: "SubSupplier", EntityID: target}
		require.NoError(t, json.Unmarshal(f.call(f.admin, "POST", "/system/find-references", body, 200).Body.Bytes(), &found))
		return found
	}

	// Register records have no card: they are counted, not listed.
	supplier := find(f.supplier)
	require.Empty(t, supplier.Items)
	require.Equal(t, []domain.RegisterReference{{RegisterKey: "sub_offer", RegisterLabel: "Регистр sub_offer",
		Field: "supplier_id", FieldLabel: "Поставщик", Count: 2}}, supplier.Registers)
	require.Equal(t, []domain.RegisterReference{{RegisterKey: "sub_offer", RegisterLabel: "Регистр sub_offer",
		Field: "currency_id", FieldLabel: "Валюта", Count: 2}}, find(f.currency).Registers)
	unused := find(f.addSupplier("NONE", "Без ссылок", f.org, false))
	require.NotNil(t, unused.Registers)
	require.Empty(t, unused.Registers)
}
