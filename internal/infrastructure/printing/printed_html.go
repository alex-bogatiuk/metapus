package printing

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// printedTags are the elements of a printed document. Everything that holds
// an address or runs (links, frames, scripts, forms, media, meta, base) is
// missing on purpose; images come inline.
var printedTags = map[string]bool{
	"div": true, "span": true, "p": true, "br": true, "hr": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"b": true, "strong": true, "i": true, "em": true, "u": true, "s": true, "small": true, "sub": true, "sup": true,
	"table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "td": true, "th": true,
	"caption": true, "colgroup": true, "col": true,
	"ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true,
	"section": true, "header": true, "footer": true, "article": true, "main": true,
	"blockquote": true, "pre": true, "code": true, "style": true, "img": true,
	"figure": true, "figcaption": true,
}

// printedAttrs are the attributes any printed element may carry; none holds
// an address. An image may also have src, of an inline picture only.
var printedAttrs = map[string]bool{
	"class": true, "id": true, "style": true, "title": true, "lang": true, "dir": true,
	"colspan": true, "rowspan": true, "align": true, "valign": true, "width": true, "height": true,
	"alt": true, "span": true,
}

var inlineImage = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=\s]+$`)

// checkPrintedHTML checks the body a custom template wrote against the
// printed-document rules and names the first thing that breaks them.
func checkPrintedHTML(body []byte) error {
	z := html.NewTokenizer(bytes.NewReader(body))
	inStyle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				return nil
			}
			return apperror.NewValidation("Шаблон выводит неразборчивый HTML")
		case html.DoctypeToken:
			return apperror.NewValidation("Шаблон пишет только содержимое страницы: <!DOCTYPE>, <html>, <head> и <body> добавляет платформа")
		case html.StartTagToken, html.SelfClosingTagToken:
			token := z.Token()
			if err := checkPrintedTag(token); err != nil {
				return err
			}
			inStyle = token.Data == "style"
		case html.EndTagToken:
			token := z.Token()
			if !printedTags[token.Data] {
				return forbiddenTag(token.Data)
			}
			inStyle = false
		case html.TextToken:
			if inStyle {
				if err := checkPrintedCSS(string(z.Text()), "<style>"); err != nil {
					return err
				}
			}
		}
	}
}

func checkPrintedTag(token html.Token) error {
	if !printedTags[token.Data] {
		return forbiddenTag(token.Data)
	}
	for _, attr := range token.Attr {
		name := strings.ToLower(attr.Key)
		switch {
		case attr.Namespace != "":
			return forbiddenAttr(token.Data, attr.Namespace+":"+name)
		case name == "src" && token.Data == "img":
			if !inlineImage.MatchString(strings.TrimSpace(attr.Val)) {
				return apperror.NewValidation("В печатной форме изображение может быть только встроенным (src=\"data:image/png;base64,...\"): внешние адреса запрещены")
			}
		case name == "style":
			if err := checkPrintedCSS(attr.Val, "style"); err != nil {
				return err
			}
		case !printedAttrs[name]:
			return forbiddenAttr(token.Data, name)
		}
	}
	return nil
}

// checkPrintedCSS refuses what lets a style reach the network: imports,
// addresses other than inline data, and escapes that could hide them.
func checkPrintedCSS(css, where string) error {
	lower := strings.ToLower(css)
	switch {
	case strings.Contains(lower, `\`):
		return apperror.NewValidation(fmt.Sprintf("В стилях (%s) запрещены экранированные символы", where))
	case strings.Contains(lower, "@import"), strings.Contains(lower, "image-set("), strings.Contains(lower, "expression("):
		return apperror.NewValidation(fmt.Sprintf("В стилях (%s) запрещены @import и загрузка внешних ресурсов", where))
	}
	for rest := lower; ; {
		i := strings.Index(rest, "url(")
		if i < 0 {
			return nil
		}
		rest = rest[i+len("url("):]
		target := strings.TrimLeft(rest, " \t\r\n\"'")
		if !strings.HasPrefix(target, "data:") {
			return apperror.NewValidation(fmt.Sprintf("В стилях (%s) url() может указывать только на встроенные данные (data:)", where))
		}
	}
}

func forbiddenTag(name string) error {
	return apperror.NewValidation(fmt.Sprintf("Тег <%s> в печатной форме запрещён", name))
}

func forbiddenAttr(tag, attr string) error {
	return apperror.NewValidation(fmt.Sprintf("Атрибут %s у <%s> в печатной форме запрещён", attr, tag))
}
