package printforms

import (
	"fmt"
	"strings"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
)

// OrderLabelItem describes one customer-order part label (58 × 40 mm).
type OrderLabelItem struct {
	OrderNumber      string
	CustomerName     string
	VehicleDisplay   string
	BrandName        string
	Article          string
	RequestedArticle string
	ItemName         string
	Barcode          string
	BinDisplay       string
	QuantityLabel    string
	WarehouseName    string
	Copies           int
}

// RenderOrderLabels builds a self-contained HTML page of 58 × 40 mm customer
// order labels through the platform label renderer.
func RenderOrderLabels(items []OrderLabelItem) (string, int, error) {
	if len(items) == 0 {
		return "", 0, apperror.NewValidation("Нет позиций для печати этикеток заказа")
	}
	labels := printing.Labels{
		Title:  "Этикетки заказов",
		Format: printing.LabelRoll,
		Items:  make([]printing.Label, 0, len(items)),
	}
	total := 0
	for _, item := range items {
		copies := item.Copies
		if copies < 1 {
			copies = 1
		}
		title := strings.TrimSpace(item.OrderNumber)
		if title != "" {
			title = "Заказ № " + title
		} else {
			title = "Деталь под заказ"
		}
		var lines []string
		part := joinNonEmpty(" · ", item.BrandName, prefixed("Арт. ", item.Article))
		if item.RequestedArticle != "" && !strings.EqualFold(strings.TrimSpace(item.RequestedArticle), strings.TrimSpace(item.Article)) {
			part = joinNonEmpty(" ", part, fmt.Sprintf("(запрос: %s)", strings.TrimSpace(item.RequestedArticle)))
		}
		if part != "" {
			lines = append(lines, part)
		}
		if name := strings.TrimSpace(item.ItemName); name != "" {
			lines = append(lines, name)
		}
		client := joinNonEmpty(" · ", item.CustomerName, item.VehicleDisplay)
		if client != "" {
			lines = append(lines, client)
		}
		if bin := strings.TrimSpace(item.BinDisplay); bin != "" {
			lines = append(lines, "Ячейка: "+bin)
		}
		if bc := strings.TrimSpace(item.Barcode); bc != "" {
			lines = append(lines, "ШК: "+bc)
		}
		footer := joinNonEmpty(" · ", item.QuantityLabel, item.WarehouseName)
		labels.Items = append(labels.Items, printing.Label{
			Title:  title,
			Lines:  lines,
			Footer: footer,
			Copies: copies,
		})
		total += copies
	}
	page, err := render.Labels(labels)
	if err != nil {
		return "", 0, err
	}
	return page, total, nil
}

func prefixed(prefix, value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return ""
	}
	return prefix + v
}

func joinNonEmpty(sep string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, sep)
}
