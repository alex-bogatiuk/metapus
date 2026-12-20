package diagnostics

import (
	"regexp"
	"strings"
)

// sqlToken matches what a preview hides or keeps whole, the first alternative
// that fits from the left. A statement PostgreSQL cut short may end inside a
// literal or a comment, so each of them may also run to the end of the text. A
// literal goes on in the next quotes after a line break, with the same escapes.
var sqlToken = regexp.MustCompile(`(?s)` + strings.Join([]string{
	`(?P<comment>--[^\r\n]*|/\*)`,
	`(?P<escaped>\b[eE]'(?:[^'\\]|\\.|'')*(?:'(?:(?:[\s\v]|--[^\r\n]*[\r\n])*'(?:[^'\\]|\\.|'')*')*(?:(?:[\s\v]|--[^\r\n]*[\r\n])*'(?:[^'\\]|\\.|'')*\\?$)?|\\?$))`,
	`(?P<string>'(?:[^']|'')*(?:'|$))`,
	`(?P<dollar>\$(?:[a-zA-Z_[:^ascii:]][\w[:^ascii:]]*)?\$)`,
	`(?P<name>"(?:[^"]|"")*(?:"|$)|[a-zA-Z_[:^ascii:]][\w$[:^ascii:]]*|\$\d+)`,
	`(?P<number>\.?\d(?:[eE][+-]\d|[\w.])*)`,
	`(?P<space>[\s\v]+)`,
}, "|"))

// SanitizeQueryPreview is raw without its data: string literals and numbers
// become ?, comments go, runs of spaces become one. Longer than maxRunes, it is
// cut. Where a plain literal ends depends on standard_conforming_strings if a
// backslash stands before any of its quotes, so the text after it is hidden
// too.
func SanitizeQueryPreview(raw string, maxRunes int) string {
	var b strings.Builder
	for raw != "" {
		at := sqlToken.FindStringSubmatchIndex(raw)
		if at == nil {
			b.WriteString(raw)
			break
		}
		b.WriteString(raw[:at[0]])
		token, rest := raw[at[0]:at[1]], raw[at[1]:]
		switch kind(at) {
		case "comment":
			if token == "/*" {
				rest = afterComment(rest)
			}
			b.WriteByte(' ')
		case "string":
			b.WriteByte('?')
			if strings.Contains(token, `\'`) {
				rest = ""
				b.WriteString("…")
			}
		case "dollar":
			_, rest, _ = strings.Cut(rest, token)
			b.WriteByte('?')
		case "name":
			b.WriteString(token)
		case "space":
			b.WriteByte(' ')
		default:
			b.WriteByte('?')
		}
		raw = rest
	}
	runes := []rune(strings.Join(strings.Fields(b.String()), " "))
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return string(runes)
}

// kind is the name of the group of sqlToken that matched at.
func kind(at []int) string {
	for i, name := range sqlToken.SubexpNames() {
		if name != "" && at[2*i] >= 0 {
			return name
		}
	}
	return ""
}

// afterComment is the text after the block comment it starts inside of; block
// comments nest.
func afterComment(text string) string {
	for depth := 1; depth > 0; {
		i := strings.IndexAny(text, "*/")
		if i < 0 {
			return ""
		}
		switch {
		case strings.HasPrefix(text[i:], "*/"):
			depth, i = depth-1, i+1
		case strings.HasPrefix(text[i:], "/*"):
			depth, i = depth+1, i+1
		}
		text = text[i+1:]
	}
	return text
}
