package contracts

import (
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

func processingContracts() []Contract {
	return []Contract{
		Request[json.RawMessage]("ProcessingParametersRequest"),
		Request[dto.CreateFileRequest]("CreateFileRequest"),
		Request[dto.PutFileChunkRequest]("PutFileChunkRequest"),
		Response[dto.FileUploadResponse]("FileUploadResponse"),
		Request[dto.AttachFileRequest]("AttachFileRequest"),
		Response[dto.AttachmentResponse]("AttachmentResponse"),
		Response[dto.AttachmentListResponse]("AttachmentListResponse"),
		Response[[]processing.Summary]("ProcessingListResponse"),
		Response[processing.Metadata]("ProcessingMetadataResponse"),
		Response[[]processing.Metadata]("ProcessingTreeResponse"),
		Response[processing.Result]("ProcessingResultResponse"),
		Response[processing.Response]("ProcessingRunResponse"),
		Response[[]operation.RowError]("ProcessingErrorsResponse"),
		Response[processing.Job]("ProcessingJobResponse"),
		Response[[]processing.JobSummary]("ProcessingJobsResponse"),
		Response[json.RawMessage]("ProcessingJobParametersResponse"),
	}
}

func processingRoutes() []RouteContract {
	const cmd = "/processings/:key/commands/:command"
	return []RouteContract{
		{Scope: "api", Method: "GET", Path: "/meta/processings", Response: "ProcessingTreeResponse"},
		{Scope: "api", Method: "GET", Path: "/processings", Response: "ProcessingListResponse"},
		{Scope: "api", Method: "GET", Path: "/processings/:key", Response: "ProcessingMetadataResponse"},
		{Scope: "api", Method: "GET", Path: "/processings/:key/jobs", Response: "ProcessingJobsResponse"},
		{Scope: "api", Method: "POST", Path: "/processings/:key/files", Request: "CreateFileRequest", Response: "FileUploadResponse"},
		{Scope: "api", Method: "PUT", Path: "/processings/:key/files/:id/chunks/:n", Request: "PutFileChunkRequest"},
		{Scope: "api", Method: "POST", Path: cmd + "/preview", Request: "ProcessingParametersRequest", Response: "ProcessingResultResponse"},
		{Scope: "api", Method: "POST", Path: cmd + "/run", Request: "ProcessingParametersRequest", Response: "ProcessingRunResponse"},
		{Scope: "api", Method: "GET", Path: cmd + "/jobs/:id", Response: "ProcessingJobResponse"},
		{Scope: "api", Method: "GET", Path: cmd + "/jobs/:id/errors", Response: "ProcessingErrorsResponse"},
		{Scope: "api", Method: "GET", Path: cmd + "/jobs/:id/parameters", Response: "ProcessingJobParametersResponse"},
		{Scope: "api", Method: "POST", Path: cmd + "/jobs/:id/cancel"},
	}
}
