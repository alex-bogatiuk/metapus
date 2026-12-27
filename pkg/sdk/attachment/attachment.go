// Package attachment reads the files kept with documents.
package attachment

import (
	core "github.com/alex-bogatiuk/metapus/internal/application/attachment"
)

type (
	// File is a file of an object, without the content.
	File = core.File
	// Reader gives the files of a document's objects with the rights of the
	// user; registry.AutoDocument.Files returns one.
	Reader = core.Reader
)

const (
	// CodeProtected is the refusal to remove a file its object must keep.
	CodeProtected = core.CodeProtected
	// PreviewImage marks a file whose content is a picture a page can show.
	PreviewImage = core.PreviewImage
)

// PreviewOf tells how a file of the media type may be shown.
func PreviewOf(mediaType string) core.Preview { return core.PreviewOf(mediaType) }
