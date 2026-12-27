package attachment

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckFile(t *testing.T) {
	for given, kept := range map[string]string{
		"Акт осмотра.pdf":     "Акт осмотра.pdf",
		"  фото 1.JPG ":       "фото 1.JPG",
		"вмятина\u202e.jpg":   "вмятина.jpg",
		"строка\r\nвторая.md": "строкавторая.md",
		"без расширения":      "без расширения",
	} {
		name, err := checkFile(given, 1)
		require.NoError(t, err, given)
		require.Equal(t, kept, name)
	}
	refused := map[string]string{
		"":                       "имя",
		"\u200b ":                "имя",
		"../secret.txt":          "имя",
		`C:\act.pdf`:             "имя",
		"\xff.pdf":               "имя",
		strings.Repeat("я", 201): "длиннее 200",
		"setup.exe":              ".exe",
		"Фото.JPG.Exe":           ".exe",
		"фото.exe. .":            ".exe",
		"gpj.\u202eexe":          ".exe",
	}
	for given, reason := range refused {
		_, err := checkFile(given, 1)
		require.ErrorContains(t, err, reason, given)
	}
	_, err := checkFile("a.pdf", 0)
	require.ErrorContains(t, err, "пустой")
	_, err = checkFile("a.pdf", MaxFileSize)
	require.NoError(t, err)
	_, err = checkFile("a.pdf", MaxFileSize+1)
	require.ErrorContains(t, err, "больше 50 МБ")
}

// Only the content decides whether the page may show a file.
func TestPreviewGoesByContent(t *testing.T) {
	for content, want := range map[string]Preview{
		"\xff\xd8\xff\xe0 jpeg":                     PreviewImage,
		"\x89PNG\r\n\x1a\n":                         PreviewImage,
		"GIF89a":                                    PreviewImage,
		"RIFF\x00\x00\x00\x00WEBPVP8 ":              PreviewImage,
		"%PDF-1.7":                                  PreviewPDF,
		"<html><script>alert(1)</script>":           PreviewNone,
		`<svg xmlns="http://www.w3.org/2000/svg"/>`: PreviewNone,
		`<?xml version="1.0"?><svg/>`:               PreviewNone,
		"просто текст":                              PreviewNone,
		"PK\x03\x04":                                PreviewNone,
	} {
		mediaType, err := mediaTypeOf(strings.NewReader(content))
		require.NoError(t, err)
		require.NotEmpty(t, mediaType)
		require.Equal(t, want, PreviewOf(mediaType), content)
	}
}
