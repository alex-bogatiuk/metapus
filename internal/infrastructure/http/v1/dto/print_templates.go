package dto

import "time"

// PrintTemplateForm is a registered print form and the tenant's template state.
type PrintTemplateForm struct {
	EntityKey   string `json:"entityKey"`
	EntityLabel string `json:"entityLabel"`
	FormName    string `json:"formName"`
	Label       string `json:"label"`
	PaperSize   string `json:"paperSize"`
	// Customized is true when the tenant prints the form with its own template.
	Customized bool `json:"customized"`
	// Version of the tenant's template; 0 without one. A save or reset names it.
	Version   int        `json:"version"`
	UpdatedBy *string    `json:"updatedBy"`
	UpdatedAt *time.Time `json:"updatedAt"`
}

// PrintTemplateListResponse lists every registered print form.
type PrintTemplateListResponse struct {
	Items []PrintTemplateForm `json:"items"`
}

// PrintTemplateResponse is a form and the text to edit: the tenant's
// template, or the built-in page written as one.
type PrintTemplateResponse struct {
	Form PrintTemplateForm `json:"form"`
	Body string            `json:"body"`
}

// SavePrintTemplateRequest stores a template in place of version (0: none yet).
type SavePrintTemplateRequest struct {
	Body    string `json:"body" binding:"required"`
	Version int    `json:"version" binding:"min=0"`
}

// ResetPrintTemplateRequest removes the template of version.
type ResetPrintTemplateRequest struct {
	Version int `json:"version" binding:"min=1"`
}

// PreviewPrintTemplateRequest runs a template on a document, or on a sample
// form without documentId.
type PreviewPrintTemplateRequest struct {
	Body       string  `json:"body" binding:"required"`
	DocumentID *string `json:"documentId"`
}

// PreviewPrintTemplateResponse is the whole printed page.
type PreviewPrintTemplateResponse struct {
	HTML string `json:"html"`
}
