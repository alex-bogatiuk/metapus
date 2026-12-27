package printing

import (
	"encoding/base64"
	"html/template"
)

// PrintPicture is a picture of a print form. It travels inside the page: the
// policy of a printed page allows no addresses.
type PrintPicture struct {
	Caption string
	// MediaType is image/png or image/jpeg.
	MediaType     string
	Width, Height int // pixels
	Data          []byte
}

// Src is the picture as the address of an <img>, for the templates.
func (p PrintPicture) Src() template.URL {
	return template.URL("data:" + p.MediaType + ";base64," + base64.StdEncoding.EncodeToString(p.Data)) //nolint:gosec // the bytes are base64 and the type is set by the server
}
