package contracts

import (
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/domain/userpref"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
)

func systemContracts() []Contract {
	return []Contract{
		Response[dto.HealthInfoResponse]("HealthInfoResponse"),
		Response[dto.PoolStatsResponse]("PoolStatsResponse"),
		Response[dto.TenantPoolStatsResponse]("TenantPoolStatsResponse"),
		Response[[]dto.PolicyRuleResponse]("PolicyRuleListResponse"),
		Response[dto.OptionResponse]("OptionResponse"),
		Response[[]dto.OptionResponse]("OptionListResponse"),
		Request[dto.UpdateOptionRequest]("UpdateOptionRequest"),
		Response[settings.Settings]("SystemSettingsResponse"),
		Response[settings.GeneralSettings]("GeneralSettingsResponse"),
		Request[dto.SettingsSectionRequest[settings.GeneralSettings]]("UpdateGeneralSettingsRequest"),
		Request[dto.SettingsSectionRequest[settings.PerformanceSettings]]("UpdatePerformanceSettingsRequest"),
		Request[dto.SettingsSectionRequest[settings.ExchangeRatesSettings]]("UpdateExchangeRatesSettingsRequest"),
		Request[dto.SettingsSectionRequest[settings.PeriodLockSettings]]("UpdatePeriodLockSettingsRequest"),
		Response[dto.SettingsGroupResponse]("SettingsGroupResponse"),
		Response[[]dto.SettingsGroupResponse]("SettingsGroupListResponse"),
		Request[dto.UpdateSettingsGroupRequest]("UpdateSettingsGroupRequest"),
		Response[userpref.UserPreferences]("UserPreferencesResponse"),
		Request[userpref.InterfacePrefs]("UpdateInterfacePreferencesRequest"),
		Response[dto.SystemVersionResponse]("SystemVersionResponse"),
		Response[dto.TypedCursorListResponse[dto.EventLogResponse]]("EventLogCursorResponse"),
		Response[dto.EventLogTraceResponse]("EventLogTraceResponse"),
		Response[dto.NotificationResponse]("NotificationResponse"),
		Response[dto.NotificationListResponse]("NotificationListResponse"),
		Response[dto.GroupedReportResponse]("GroupedReportResponse"),
		Response[dto.TenantSummary]("TenantSummary"),
		Response[dto.TenantListResponse]("TenantListResponse"),
		Response[[]dto.ListViewResponse]("ListViewListResponse"),
		Response[[]dto.VariantResponse]("VariantListResponse"),
		Response[diagnostics.ProcessSnapshot]("ProcessSnapshotResponse"),
		Request[diagnostics.CancelQueryRequest]("CancelQueryRequest"),
		Response[diagnostics.CancelQueryResult]("CancelQueryResponse"),
		Response[accumulation.IntegrityCheckResult]("RegisterIntegrityCheckResponse"),
		Response[accumulation.RebuildBalancesResult]("RebuildRegisterBalancesResponse"),
		Response[accumulation.AnalyzeResult]("AnalyzeRegistersResponse"),
		Response[dto.PrintTemplateForm]("PrintTemplateForm"),
		Response[dto.PrintTemplateListResponse]("PrintTemplateListResponse"),
		Response[dto.PrintTemplateResponse]("PrintTemplateResponse"),
		Request[dto.SavePrintTemplateRequest]("SavePrintTemplateRequest"),
		Request[dto.ResetPrintTemplateRequest]("ResetPrintTemplateRequest"),
		Request[dto.PreviewPrintTemplateRequest]("PreviewPrintTemplateRequest"),
		Response[dto.PreviewPrintTemplateResponse]("PreviewPrintTemplateResponse"),
		Request[compiler.DrillDownRequest]("ReportDrillDownRequest"),
		Response[compiler.DrillDownResponse]("ReportDrillDownResponse"),
	}
}

func systemRoutes() []RouteContract {
	routes := []RouteContract{}
	add := func(method, path, request, response string) {
		routes = append(routes, RouteContract{Scope: "api", Method: method, Path: path, Request: request, Response: response})
	}
	add("GET", "/options", "", "OptionListResponse")
	add("PUT", "/options/:key", "UpdateOptionRequest", "OptionListResponse")
	add("GET", "/settings", "", "SystemSettingsResponse")
	add("GET", "/settings/general", "", "GeneralSettingsResponse")
	for _, section := range []struct{ path, name string }{
		{"general", "General"}, {"performance", "Performance"}, {"exchangeRates", "ExchangeRates"}, {"periodLock", "PeriodLock"},
	} {
		add("PATCH", "/settings/"+section.path, "Update"+section.name+"SettingsRequest", "SystemSettingsResponse")
	}
	add("GET", "/settings/configuration", "", "SettingsGroupListResponse")
	add("PUT", "/settings/configuration/:key", "UpdateSettingsGroupRequest", "SettingsGroupResponse")
	add("GET", "/system/version", "", "SystemVersionResponse")
	add("GET", "/system/event-log", "", "EventLogCursorResponse")
	add("GET", "/system/event-log/stats", "", "EventLogStatsResponse")
	add("GET", "/system/event-log/trace/:traceId", "", "EventLogTraceResponse")
	add("GET", "/system/event-log/:id", "", "EventLogResponse")
	add("GET", "/system/worker-jobs", "", "WorkerJobListResponse")
	add("GET", "/system/worker-jobs/stats", "", "WorkerJobStatsResponse")
	add("GET", "/system/diagnostics/processes", "", "ProcessSnapshotResponse")
	add("POST", "/system/diagnostics/processes/:pid/cancel", "CancelQueryRequest", "CancelQueryResponse")
	add("GET", "/system/diagnostics/registers/integrity", "", "RegisterIntegrityCheckResponse")
	add("POST", "/system/diagnostics/registers/:key/rebuild", "", "RebuildRegisterBalancesResponse")
	add("POST", "/system/diagnostics/registers/analyze", "", "AnalyzeRegistersResponse")
	add("GET", "/system/print-templates", "", "PrintTemplateListResponse")
	add("GET", "/system/print-templates/:entityKey/:formName", "", "PrintTemplateResponse")
	add("PUT", "/system/print-templates/:entityKey/:formName", "SavePrintTemplateRequest", "PrintTemplateResponse")
	add("POST", "/system/print-templates/:entityKey/:formName/reset", "ResetPrintTemplateRequest", "PrintTemplateResponse")
	add("POST", "/system/print-templates/:entityKey/:formName/preview", "PreviewPrintTemplateRequest", "PreviewPrintTemplateResponse")
	add("GET", "/system/notifications", "", "NotificationListResponse")
	add("PUT", "/system/notifications/mark-all-read", "", "")
	add("PUT", "/system/notifications/:id/read", "", "")
	add("PUT", "/system/notifications/:id/unread", "", "")
	add("DELETE", "/system/notifications/:id", "", "")
	add("GET", "/admin/tenants", "", "TenantListResponse")
	add("GET", "/admin/tenants/:tenantId", "", "TenantSummary")
	add("GET", "/me/preferences", "", "UserPreferencesResponse")
	add("PUT", "/me/preferences/interface", "UpdateInterfacePreferencesRequest", "")
	add("GET", "/me/list-views/:entityType", "", "ListViewListResponse")
	add("POST", "/me/list-views", "CreateListViewRequest", "ListViewResponse")
	add("PUT", "/me/list-views/:id", "UpdateListViewRequest", "ListViewResponse")
	add("DELETE", "/me/list-views/:id", "", "")
	add("PUT", "/me/list-views/:id/default", "", "")
	add("GET", "/reports/:dataset/metadata", "", "ReportMetadataResponse")
	add("POST", "/reports/:dataset", "DatasetQueryRequest", "DatasetQueryResponse")
	add("POST", "/reports/:dataset/grouped", "DatasetQueryRequest", "GroupedReportResponse")
	add("POST", "/reports/:dataset/drilldown", "ReportDrillDownRequest", "ReportDrillDownResponse")
	add("GET", "/reports/:dataset/variants", "", "VariantListResponse")
	add("POST", "/reports/variants", "CreateVariantRequest", "VariantResponse")
	add("PUT", "/reports/variants/:id", "UpdateVariantRequest", "StatusResponse")
	add("DELETE", "/reports/variants/:id", "", "StatusResponse")
	return routes
}
