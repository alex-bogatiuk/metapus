package printing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html/template"
	"io"
	"regexp"
	"strings"
	"sync"
	"text/template/parse"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

// A tenant's print template is written by its administrator and filled with
// the data of whoever prints. html/template escapes that data, but it trusts
// the author: what the author writes is shown as written, and a template is a
// program. So a custom template is held to what a print form needs:
//
//   - it is the body of the page; the platform writes the head, whose content
//     security policy comes before anything of the template and so holds in a
//     srcdoc frame, where the policy of the response does not reach;
//   - its output may contain only the tags and attributes of a printed
//     document, without addresses: no links, frames, scripts or forms, images
//     only inline, styles without imports and external addresses;
//   - it runs in bounded work: no templates of its own (so no recursion), no
//     formatting functions such as printf, a range only over a field of the
//     value at hand, so nested ranges walk the data once, and at most
//     maxCustomRanges of them; its output stops at MaxCustomOutputBytes.
const (
	// MaxCustomTemplateBytes bounds the text of a custom template.
	MaxCustomTemplateBytes = 64 << 10
	// MaxCustomOutputBytes bounds the page a custom template writes; the PDF
	// service accepts 4 MiB of HTML.
	MaxCustomOutputBytes = 4 << 20
	maxCustomRanges      = 32
	maxCustomCalls       = 4
	maxCompiledTemplates = 256
	customTemplateName   = "custom"
)

// PrintCSP is the content security policy of every printed page: no network,
// no scripts, no frames and no forms; styles and images only inline.
const PrintCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; form-action 'none'; base-uri 'none'"

// customFuncs are the only functions a custom template may call. The data is
// formatted already, so the template compares, counts and numbers rows.
var customFuncs = template.FuncMap{
	"add": func(a, b int) int { return a + b },
}

var customBuiltins = []string{"and", "or", "not", "eq", "ne", "lt", "le", "gt", "ge", "len", "index"}

// basePartials are the platform's templates a custom template may include.
var basePartials = map[string]bool{"styles": true, "table_form": true}

// customView is what a custom template sees: the form's title and its
// prepared table, the same content as the built-in form and the DOCX file.
type customView struct {
	FormLabel string
	Table     *printmodel.PrintTable
}

// DefaultCustomBody is the built-in form written as a custom template, the
// starting point of an administrator's own.
const DefaultCustomBody = `{{template "styles"}}
<div class="page">
  {{template "table_form" .}}
</div>
`

type customTemplate struct {
	tmpl *template.Template
}

// CompileCustom checks a custom template's text and builds it. A broken rule
// is a validation error that names it.
func CompileCustom(body string) (*customTemplate, error) {
	if strings.TrimSpace(body) == "" {
		return nil, apperror.NewValidation("Шаблон пуст")
	}
	if len(body) > MaxCustomTemplateBytes {
		return nil, apperror.NewValidation(fmt.Sprintf("Шаблон больше %d КиБ", MaxCustomTemplateBytes>>10))
	}
	if err := checkCustomStructure(body); err != nil {
		return nil, err
	}
	base, err := template.New("base").ParseFS(templateFS, "templates/base.gohtml")
	if err != nil {
		return nil, fmt.Errorf("parse base print templates: %w", err)
	}
	tmpl, err := base.New(customTemplateName).Funcs(customFuncs).Parse(body)
	if err != nil {
		return nil, apperror.NewValidation("Ошибка в шаблоне: " + templateErrorText(err))
	}
	return &customTemplate{tmpl: tmpl}, nil
}

func checkCustomStructure(body string) error {
	funcs := map[string]any{}
	for name := range customFuncs {
		funcs[name] = customFuncs[name]
	}
	for _, name := range customBuiltins {
		funcs[name] = true
	}
	trees, err := parse.Parse(customTemplateName, body, "{{", "}}", funcs)
	if err != nil {
		return apperror.NewValidation("Ошибка в шаблоне: " + templateErrorText(err))
	}
	for name := range trees {
		if name != customTemplateName {
			return apperror.NewValidation(fmt.Sprintf("Свои шаблоны внутри шаблона ({{define %q}}, {{block}}) не поддерживаются", name))
		}
	}
	tree := trees[customTemplateName]
	if tree == nil || tree.Root == nil {
		return nil
	}
	c := &structureCheck{}
	return c.list(tree.Root, false)
}

type structureCheck struct {
	ranges int
	calls  int
}

func (c *structureCheck) list(list *parse.ListNode, inRange bool) error {
	if list == nil {
		return nil
	}
	for _, node := range list.Nodes {
		if err := c.node(node, inRange); err != nil {
			return err
		}
	}
	return nil
}

func (c *structureCheck) node(node parse.Node, inRange bool) error {
	switch n := node.(type) {
	case *parse.TextNode, *parse.CommentNode, *parse.BreakNode, *parse.ContinueNode, *parse.ActionNode:
		return nil
	case *parse.IfNode:
		return c.branch(&n.BranchNode, inRange)
	case *parse.WithNode:
		if inRange && !dotField(n.Pipe) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: внутри {{range}} {{with}} может взять только поле текущего значения, например {{with .Table}}", n.Line))
		}
		return c.branch(&n.BranchNode, inRange)
	case *parse.RangeNode:
		c.ranges++
		if c.ranges > maxCustomRanges {
			return apperror.NewValidation(fmt.Sprintf("В шаблоне больше %d циклов {{range}}", maxCustomRanges))
		}
		if !dotField(n.Pipe) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: {{range}} перебирает только поле текущего значения, например {{range .Rows}}", n.Line))
		}
		return c.branch(&n.BranchNode, true)
	case *parse.TemplateNode:
		if !basePartials[n.Name] {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: можно подключить только шаблоны платформы «styles» и «table_form»", n.Line))
		}
		if inRange {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: шаблоны платформы подключаются вне {{range}}", n.Line))
		}
		c.calls++
		if c.calls > maxCustomCalls {
			return apperror.NewValidation(fmt.Sprintf("Шаблоны платформы подключаются не больше %d раз", maxCustomCalls))
		}
		return nil
	default:
		return apperror.NewValidation(fmt.Sprintf("Конструкция %q в шаблоне не поддерживается", node.String()))
	}
}

func (c *structureCheck) branch(b *parse.BranchNode, inRange bool) error {
	if err := c.list(b.List, inRange); err != nil {
		return err
	}
	return c.list(b.ElseList, inRange)
}

// dotField reports whether a pipeline is just a field of the current value
// (.Rows, .Table.Rows), with or without declared variables. Such a range
// walks part of the data it is in, never the whole of it again.
func dotField(pipe *parse.PipeNode) bool {
	if pipe == nil || len(pipe.Cmds) != 1 || len(pipe.Cmds[0].Args) != 1 {
		return false
	}
	_, ok := pipe.Cmds[0].Args[0].(*parse.FieldNode)
	return ok
}

// templateErrorText turns "template: custom:3: ..." into "строка 3: ...".
func templateErrorText(err error) string {
	text := err.Error()
	if i := strings.Index(text, customTemplateName+":"); i >= 0 {
		text = "строка " + text[i+len(customTemplateName)+1:]
	}
	return undefinedFunction.ReplaceAllString(text, "функция $1 в шаблоне печати недоступна")
}

var undefinedFunction = regexp.MustCompile(`function "([^"]+)" not defined`)

// errOutputTooLarge stops a template whose page outgrows MaxCustomOutputBytes.
var errOutputTooLarge = errors.New("print output too large")

type limitedWriter struct {
	buf   bytes.Buffer
	limit int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		return 0, errOutputTooLarge
	}
	return w.buf.Write(p)
}

// render runs the template on data and returns the whole page: the
// platform's head with the policy, then the template's checked body.
func (t *customTemplate) render(data *printmodel.PrintData) ([]byte, error) {
	out := &limitedWriter{limit: MaxCustomOutputBytes}
	view := customView{FormLabel: data.FormLabel, Table: data.Table}
	if err := t.tmpl.ExecuteTemplate(out, customTemplateName, view); err != nil {
		if errors.Is(err, errOutputTooLarge) {
			return nil, apperror.NewValidation(fmt.Sprintf("Печатная форма получилась больше %d МиБ", MaxCustomOutputBytes>>20))
		}
		return nil, apperror.NewValidation("Шаблон не выполнился: " + templateErrorText(err))
	}
	if err := checkPrintedHTML(out.buf.Bytes()); err != nil {
		return nil, err
	}
	var page bytes.Buffer
	page.Grow(out.buf.Len() + 512)
	page.WriteString(`<!DOCTYPE html><html lang="ru"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="`)
	page.WriteString(PrintCSP)
	page.WriteString(`"><title>`)
	page.WriteString(template.HTMLEscapeString(data.FormLabel))
	page.WriteString("</title></head><body>")
	page.Write(out.buf.Bytes())
	page.WriteString("</body></html>")
	return page.Bytes(), nil
}

// customCache keeps built templates by the hash of their text, so a saved
// template is built once per server and any change of text builds anew.
type customCache struct {
	mu    sync.Mutex
	items map[[32]byte]*customTemplate
}

func (c *customCache) get(body string) (*customTemplate, error) {
	key := sha256.Sum256([]byte(body))
	c.mu.Lock()
	t := c.items[key]
	c.mu.Unlock()
	if t != nil {
		return t, nil
	}
	t, err := CompileCustom(body)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.items == nil || len(c.items) >= maxCompiledTemplates {
		c.items = make(map[[32]byte]*customTemplate)
	}
	c.items[key] = t
	c.mu.Unlock()
	return t, nil
}

// WithOverrides makes the renderer print a form with the tenant's own
// template when it has one.
func (r *Renderer) WithOverrides(store printmodel.TemplateOverrides) *Renderer {
	r.overrides = store
	return r
}

// RenderForm writes the page of a document's print form: the tenant's own
// template of the form when there is one, else the built-in template.
func (r *Renderer) RenderForm(ctx context.Context, w io.Writer, entityKey string, form printmodel.PrintFormDef, data *printmodel.PrintData) error {
	if r.overrides != nil {
		override, err := r.overrides.Get(ctx, entityKey, form.Name)
		if err != nil {
			return fmt.Errorf("read print template of %s/%s: %w", entityKey, form.Name, err)
		}
		if override != nil {
			page, err := r.RenderCustom(override.Body, data)
			if err != nil {
				return err
			}
			_, err = w.Write(page)
			return err
		}
	}
	return r.Render(w, form.Template, data)
}

// RenderCustom builds and runs a custom template on data.
func (r *Renderer) RenderCustom(body string, data *printmodel.PrintData) ([]byte, error) {
	t, err := r.custom.get(body)
	if err != nil {
		return nil, err
	}
	return t.render(data)
}

// ValidateCustom checks a template before it is saved: its text, and a run on
// a sample form, whose output must keep to the rules as well.
func (r *Renderer) ValidateCustom(body string) error {
	_, err := r.RenderCustom(body, SamplePrintData("Образец"))
	return err
}

// Sample is SamplePrintData for the template service.
func (r *Renderer) Sample(label string) *printmodel.PrintData { return SamplePrintData(label) }

// samplePicture is a grey dot: enough for a template to show a photograph.
var samplePicture = []byte("\x89\x50\x4e\x47\x0d\x0a\x1a\x0a\x00\x00\x00\x0d\x49\x48\x44\x52\x00\x00\x00\x01\x00\x00\x00\x01\x08\x00\x00\x00\x00\x3a\x7e\x9b\x55\x00\x00\x00\x0a\x49\x44\x41\x54\x78\x9c\x63\x98\x09\x00\x00\x9b\x00\x9a\xad\x2e\x48\xb4\x00\x00\x00\x00\x49\x45\x4e\x44\xae\x42\x60\x82")

// SamplePrintData is a filled form for checking and previewing a template
// without a document.
func SamplePrintData(label string) *printmodel.PrintData {
	return &printmodel.PrintData{
		FormLabel: label,
		Table: &printmodel.PrintTable{
			Title:    label,
			Subtitle: "№ 00001 от 21.12.2026",
			HeaderRows: [][]printmodel.PrintHeaderField{
				{{Label: "Организация", Value: "ООО «Пример»"}, {Label: "Контрагент", Value: "ООО «Покупатель»"}},
				{{Label: "Склад", Value: "Основной склад"}},
			},
			Columns: []printmodel.PrintColumn{
				{Label: "№"}, {Label: "Номенклатура"}, {Label: "Количество", Number: true}, {Label: "Цена", Number: true}, {Label: "Сумма", Number: true},
			},
			Rows: []printmodel.PrintTableRow{
				{Values: []string{"1", "Фильтр масляный", "2", "450,00", "900,00"}},
				{Values: []string{"2", "Свеча зажигания", "4", "275,00", "1 100,00"}},
			},
			Totals:         []printmodel.PrintTotalLine{{Label: "Итого", Value: "2 000,00 RUB", Grand: true}},
			SignatureBlock: printmodel.HorizontalSignatures("Отпустил", "Получил"),
			PhotosTitle:    "Фотографии",
			Photos:         []printmodel.PrintPicture{{Caption: "Фото 1", MediaType: "image/png", Width: 1, Height: 1, Data: samplePicture}},
		},
	}
}
