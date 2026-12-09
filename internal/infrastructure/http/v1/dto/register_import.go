package dto

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

type CreateRegisterImportRequest struct {
	FileName string `json:"fileName" binding:"required"`
	Size     int64  `json:"size" binding:"required"`
	SHA256   string `json:"sha256" binding:"required"`
}

type RegisterImportUploadResponse struct {
	ID        id.ID `json:"id"`
	ChunkSize int   `json:"chunkSize"`
	Chunks    int   `json:"chunks"`
}

type PutRegisterImportChunkRequest struct {
	Content string `json:"content" binding:"required"`
	SHA256  string `json:"sha256" binding:"required"`
}

type RegisterImportResponse struct {
	ID             id.ID                 `json:"id"`
	Register       string                `json:"register"`
	Author         id.ID                 `json:"author"`
	Status         registerimport.Status `json:"status"`
	Mode           string                `json:"mode"`
	Run            int                   `json:"run"`
	Failures       int                   `json:"failures"`
	CreatedAt      time.Time             `json:"createdAt"`
	LastActivityAt time.Time             `json:"lastActivityAt"`
	QueuedAt       *time.Time            `json:"queuedAt"`
	StartedAt      *time.Time            `json:"startedAt"`
	FinishedAt     *time.Time            `json:"finishedAt"`
	registerimport.Progress
	registerimport.Result

	FileName     *string            `json:"fileName,omitzero"`
	FileSize     *int64             `json:"fileSize,omitzero"`
	Mapping      *map[string]string `json:"mapping,omitzero"`
	Scope        *map[string]string `json:"scope,omitzero"`
	Period       *string            `json:"period,omitzero"`
	DryRun       *bool              `json:"dryRun,omitzero"`
	ErrorCode    *string            `json:"errorCode,omitzero"`
	ErrorMessage *string            `json:"errorMessage,omitzero"`
}

func RegisterImportView(job registerimport.Job, details bool) RegisterImportResponse {
	response := RegisterImportResponse{
		ID: job.ID, Register: job.Key, Author: job.Author, Status: job.Status, Mode: job.Options.Mode,
		Run: job.Run, Failures: job.Failures, CreatedAt: job.CreatedAt, LastActivityAt: job.LastActivityAt,
		QueuedAt: job.QueuedAt, StartedAt: job.StartedAt, FinishedAt: job.FinishedAt,
		Progress: job.Progress, Result: job.Result,
	}
	if details {
		response.FileName = &job.Name
		response.FileSize = &job.Size
		response.Mapping = &job.Options.Mapping
		response.Scope = &job.Options.Scope
		response.Period = &job.Options.Period
		response.DryRun = &job.Options.DryRun
		response.ErrorCode = &job.ErrorCode
		response.ErrorMessage = &job.ErrorMessage
	}
	return response
}
