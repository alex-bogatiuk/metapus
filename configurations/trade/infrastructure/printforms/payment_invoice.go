package printforms

import (
	"context"
	"time"

	"github.com/skip2/go-qrcode"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/payment_invoice"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

var PaymentInvoiceForm = printing.PrintFormDef{Name: "standard", Label: "Счёт на оплату", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard}

func PaymentInvoice(ctx context.Context, d *payment_invoice.Invoice, _ *security.FieldPolicy, snap billing.Snapshot) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || d.OrganizationID == nil || !d.Posted {
		return nil, apperror.NewValidation("Проведите счёт и проверьте доступ к реквизитам")
	}
	org, err := reads.ReadOne(ctx, "organization", *d.OrganizationID)
	if err != nil {
		return nil, err
	}
	bank, err := reads.ReadOne(ctx, "bank_account", d.BankAccountID)
	if err != nil {
		return nil, err
	}
	payer, err := reads.ReadOne(ctx, "counterparty", d.CounterpartyID)
	if err != nil {
		return nil, err
	}
	value := func(row map[string]any, k string) string { s, _ := row[k].(string); return s }
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	due := d.Amount - snap.Paid()
	if due <= 0 {
		return nil, apperror.NewValidation("Счёт уже оплачен")
	}
	t := &printing.PrintTable{Title: "Счёт на оплату", Subtitle: "№ " + d.Number + " от " + d.Date.In(loc).Format("02.01.2006"),
		HeaderRows: [][]printing.PrintHeaderField{
			{{Label: "Получатель", Value: value(org.Fields, "name")}, {Label: "ИНН", Value: value(org.Fields, "inn")}},
			{{Label: "Банк", Value: value(bank.Fields, "bankName")}, {Label: "БИК", Value: value(bank.Fields, "bic")}},
			{{Label: "Расчётный счёт", Value: value(bank.Fields, "accountNumber")}, {Label: "Корр. счёт", Value: value(bank.Fields, "correspondentAccount")}},
			{{Label: "Плательщик", Value: value(payer.Fields, "name")}, {Label: "ИНН", Value: value(payer.Fields, "inn")}},
			{{Label: "Назначение перевода", Value: "INV:" + d.Number + " " + d.Purpose}},
		},
		Columns: []printing.PrintColumn{{Label: "Основание платежа"}, {Label: "Сумма, ₽", Number: true}},
		Rows:    []printing.PrintTableRow{{Values: []string{d.Purpose, render.FormatMoney(d.Amount, 2)}}},
		Totals:  []printing.PrintTotalLine{{Label: "Зачтено", Value: render.FormatMoney(snap.Paid(), 2)}, {Label: "К оплате", Value: render.FormatMoney(due, 2) + " ₽", Grand: true}},
	}
	if r := snap.Request; r != nil {
		link := r.Link(time.Now())
		if link == "" || r.Amount != due {
			return nil, apperror.NewValidation("Сверьте статус СБП перед печатью или выставьте новый счёт")
		}
		png, err := qrcode.Encode(link, qrcode.Medium, 512)
		if err != nil {
			return nil, err
		}
		t.PhotosTitle = "СБП · Тестовый терминал"
		t.Photos = []printing.PrintPicture{{Caption: "До " + r.Expires.In(loc).Format("02.01.2006 15:04") + " · " + link, MediaType: "image/png", Width: 512, Height: 512, Data: png}}
	}
	return &printing.PrintData{Table: t}, nil
}
