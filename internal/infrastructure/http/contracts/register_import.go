package contracts

import (
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

func registerImportContracts() []Contract {
	return []Contract{
		Request[dto.CreateRegisterImportRequest]("CreateRegisterImportRequest"),
		Request[dto.PutRegisterImportChunkRequest]("PutRegisterImportChunkRequest"),
		Request[registerimport.Options]("StartRegisterImportRequest"),
		Response[dto.RegisterImportUploadResponse]("RegisterImportUploadResponse"),
		Response[[]registerimport.Register]("ImportableRegistersResponse"),
		Response[registerimport.Fields]("RegisterImportFieldsResponse"),
		Response[registerimport.Preview]("RegisterImportPreviewResponse"),
		Response[dto.RegisterImportResponse]("RegisterImportResponse"),
		Response[[]dto.RegisterImportResponse]("RegisterImportListResponse"),
		Response[[]registerimport.RowError]("RegisterImportErrorsResponse"),
	}
}

func registerImportRoutes() []RouteContract {
	return []RouteContract{
		{Scope: "api", Method: "GET", Path: "/registers/information", Response: "ImportableRegistersResponse"},
		{Scope: "api", Method: "GET", Path: "/registers/information/:key/import/fields", Response: "RegisterImportFieldsResponse"},
		{Scope: "api", Method: "POST", Path: "/registers/information/:key/imports", Request: "CreateRegisterImportRequest", Response: "RegisterImportUploadResponse"},
		{Scope: "api", Method: "GET", Path: "/registers/information/:key/imports", Response: "RegisterImportListResponse"},
		{Scope: "api", Method: "PUT", Path: "/register-imports/:id/chunks/:n", Request: "PutRegisterImportChunkRequest"},
		{Scope: "api", Method: "POST", Path: "/register-imports/:id/preview", Response: "RegisterImportPreviewResponse"},
		{Scope: "api", Method: "POST", Path: "/register-imports/:id/start", Request: "StartRegisterImportRequest"},
		{Scope: "api", Method: "GET", Path: "/register-imports/:id", Response: "RegisterImportResponse"},
		{Scope: "api", Method: "GET", Path: "/register-imports/:id/errors", Response: "RegisterImportErrorsResponse"},
		{Scope: "api", Method: "POST", Path: "/register-imports/:id/cancel"},
	}
}
