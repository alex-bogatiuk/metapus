package dto

import (
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// ScanResponse is GET /catalog/<route>/scan: every item the scanned code may
// mean. The user chooses when there are several.
type ScanResponse struct {
	Items []ScanItem `json:"items"`
}

// ScanItem is one item a code may mean and how many of it one scan adds.
type ScanItem struct {
	ID       id.ID          `json:"id"`
	Code     string         `json:"code"`
	Name     string         `json:"name"`
	Quantity types.Quantity `json:"quantity"`
	// Note tells apart what the code is on: «Коробка».
	Note string `json:"note"`
	// Cells go to the columns of the line that exist and may be written.
	Cells []ScanCell `json:"cells"`
}

// ScanCell is a value for a column of the line, named by its JSON name.
type ScanCell struct {
	Column string `json:"column"`
	// Value is an ID or a decimal in text.
	Value string `json:"value"`
	// Name is the presentation of a reference.
	Name string `json:"name"`
}
