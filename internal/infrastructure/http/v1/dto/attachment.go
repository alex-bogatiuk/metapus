package dto

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// AttachmentResponse is a file kept with a catalog item or a document.
type AttachmentResponse struct {
	ID        id.ID     `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	Author    string    `json:"author"`
	// Preview is «image» or «pdf» for a file the page can show; other files
	// are only downloaded.
	Preview string `json:"preview,omitempty"`
	// Protected says why the file cannot be removed, for whoever may change
	// the files; empty for a file that can.
	Protected string `json:"protected,omitempty"`
	// Set for a removed file: it can be restored until KeptUntil.
	RemovedAt *time.Time `json:"removedAt,omitempty"`
	RemovedBy string     `json:"removedBy,omitempty"`
	KeptUntil *time.Time `json:"keptUntil,omitempty"`
}

// AttachmentListResponse is GET /catalog/<route>/:id/files and
// GET /document/<route>/:id/files. Removed is filled for whoever may change
// the files.
type AttachmentListResponse struct {
	Items     []AttachmentResponse `json:"items"`
	Removed   []AttachmentResponse `json:"removed"`
	CanChange bool                 `json:"canChange"`
	MaxSize   int64                `json:"maxSize"`
	MaxFiles  int                  `json:"maxFiles"`
}

// AttachFileRequest makes a finished upload a file of the object.
type AttachFileRequest struct {
	UploadID id.ID `json:"uploadId" binding:"required"`
}
