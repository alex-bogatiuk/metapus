package dto

import "github.com/alex-bogatiuk/metapus/internal/core/id"

type CreateFileRequest struct {
	FileName string `json:"fileName" binding:"required"`
	Size     int64  `json:"size" binding:"required"`
	SHA256   string `json:"sha256" binding:"required"`
}

type FileUploadResponse struct {
	ID        id.ID `json:"id"`
	ChunkSize int   `json:"chunkSize"`
	Chunks    int   `json:"chunks"`
}

type PutFileChunkRequest struct {
	Content string `json:"content" binding:"required"`
	SHA256  string `json:"sha256" binding:"required"`
}
