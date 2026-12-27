// Package attachment keeps files with catalog items and documents: a scan of a
// signed act, photographs of a car. A file has no access rules of its own: it
// opens to whoever may read its object and changes with the right to update it.
package attachment

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// CodeProtected is the refusal to remove a file its object must keep.
const CodeProtected = "ATTACHMENT_PROTECTED"

const (
	// MaxFileSize bounds one file: a photograph or a long scan fits.
	MaxFileSize = 50 << 20
	// MaxFiles bounds the files of one object, the removed ones not counted.
	MaxFiles = 100
	// Retention is how long a removed file can be restored.
	Retention = 30 * 24 * time.Hour

	maxNameLength = 200
	sniffLength   = 512
)

// ObjectRef names the object files are kept with: the key of its entity and
// its ID.
type ObjectRef struct {
	Type string
	ID   id.ID
}

// File is a file of an object, without the content.
type File struct {
	ID        id.ID
	Name      string
	MediaType string
	Size      int64
	SHA256    []byte
	Chunks    int
	CreatedAt time.Time
	Author    string
	// RemovedAt is nil for a file in use.
	RemovedAt *time.Time
	RemovedBy string
}

// KeptUntil is when a removed file can no longer be restored.
func (f File) KeptUntil() *time.Time {
	if f.RemovedAt == nil {
		return nil
	}
	until := f.RemovedAt.Add(Retention)
	return &until
}

// Preview is how a page may show a file. Everything else is only saved: a
// document with scripts, such as HTML or SVG, must not open in the page.
type Preview string

const (
	PreviewNone  Preview = ""
	PreviewImage Preview = "image"
	PreviewPDF   Preview = "pdf"
)

// PreviewOf goes by the content: the name says nothing certain.
func PreviewOf(mediaType string) Preview {
	switch mediaType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return PreviewImage
	case "application/pdf":
		return PreviewPDF
	}
	return PreviewNone
}

// blockedExtensions open as programs on a double click after downloading.
var blockedExtensions = []string{
	".appref-ms", ".bat", ".chm", ".cmd", ".com", ".cpl", ".dll", ".dmg", ".exe", ".hta", ".iso", ".jar", ".js", ".jse", ".lnk",
	".msc", ".msi", ".msp", ".pif", ".pkg", ".ps1", ".reg", ".scf", ".scr", ".sh", ".url", ".vbe", ".vbs", ".wsf", ".wsh",
}

// checkFile returns the name a file is kept under. Invisible characters are
// dropped: among them are those that write «gpj.exe» as «exe.jpg».
func checkFile(name string, size int64) (string, error) {
	if !utf8.ValidString(name) {
		return "", invalid("Недопустимое имя файла")
	}
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name))
	// Windows drops the dots and the spaces at the end of a name.
	extension := strings.ToLower(filepath.Ext(strings.TrimRight(name, ". ")))
	switch {
	case name == "" || strings.ContainsAny(name, `/\`):
		return "", invalid("Недопустимое имя файла")
	case utf8.RuneCountInString(name) > maxNameLength:
		return "", invalid(fmt.Sprintf("Имя файла длиннее %d символов", maxNameLength))
	case slices.Contains(blockedExtensions, extension):
		return "", invalid(fmt.Sprintf("Файлы %s прикреплять нельзя: это программа или сценарий", extension))
	case size <= 0:
		return "", invalid("Файл пустой")
	case size > MaxFileSize:
		return "", invalid(fmt.Sprintf("Файл больше %d МБ", MaxFileSize>>20))
	}
	return name, nil
}

func invalid(message string) error { return apperror.NewBusinessRule(apperror.CodeValidation, message) }

// mediaTypeOf reads the type from the first bytes of the content.
func mediaTypeOf(content io.Reader) (string, error) {
	head, err := io.ReadAll(io.LimitReader(content, sniffLength))
	if err != nil {
		return "", err
	}
	mediaType, _, _ := strings.Cut(http.DetectContentType(head), ";")
	return mediaType, nil
}

// contentReader reads a file chunk by chunk and holds no connection between
// them: a slow download must not occupy one.
type contentReader struct {
	ctx     context.Context
	repo    Repository
	file    File
	next    int
	pending []byte
}

func (r *contentReader) Read(dst []byte) (int, error) {
	if len(r.pending) == 0 {
		if r.next == r.file.Chunks {
			return 0, io.EOF
		}
		chunk, err := r.repo.Chunk(r.ctx, r.file.ID, r.next)
		if err != nil {
			return 0, fmt.Errorf("read chunk %d of attachment %s: %w", r.next, r.file.ID, err)
		}
		r.next++
		r.pending = chunk
	}
	n := copy(dst, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}
