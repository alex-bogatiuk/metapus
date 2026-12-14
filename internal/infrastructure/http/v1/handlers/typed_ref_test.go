package handlers

import "testing"

func TestTypedRefUnsupportedSurfaces(t *testing.T) {
	row := map[string]any{"target": map[string]any{"refType": "Doc", "refId": "id"}, "targetDisplay": map[string]any{"name": "Накладная"}}
	if err := resolveExportValues(row, []string{"target"}); err != nil || row["target"] != "Накладная" {
		t.Fatal(row, err)
	}
}
