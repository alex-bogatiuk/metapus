// Package tempfile describes user-owned, chunked uploads. Use postgres.NewTemporaryFiles.
package tempfile

import core "github.com/alex-bogatiuk/metapus/internal/application/tempfile"

type (
	File    = core.File
	Service = core.Service
)

const (
	ChunkSize = core.ChunkSize
	MaxSize   = core.MaxSize
)
