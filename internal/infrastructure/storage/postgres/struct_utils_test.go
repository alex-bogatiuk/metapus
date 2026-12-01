package postgres

import (
	"fmt"
	"reflect"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type MockCatalog struct {
	entity.BaseCatalog
	Code string `db:"code" json:"code"`
	Name string `db:"name" json:"name"`
}

func TestExtractDBColumns_CDCFields(t *testing.T) {
	cols := ExtractDBColumns[MockCatalog]()

	expectedCols := []string{
		"id", "deletion_mark", "version", "attributes", "_deleted_at", "_txid", "code", "name",
	}

	for _, expected := range expectedCols {
		assert.Contains(t, cols, expected)
	}
}

func TestStructToMap_CDCFields(t *testing.T) {
	now := time.Now().UTC()
	cat := MockCatalog{
		ID:           id.New(),
		DeletionMark: true,
		Version:      5,
		TxID:         12345,
		DeletedAt:    &now,
		Code:         "TEST",
		Name:         "Test Name",
	}

	m := StructToMap(cat)

	assert.Equal(t, cat.ID, m["id"])
	assert.Equal(t, true, m["deletion_mark"])
	assert.Equal(t, 5, m["version"])
	assert.Equal(t, int64(12345), m["_txid"])
	assert.Equal(t, &now, m["_deleted_at"])
	assert.Equal(t, "TEST", m["code"])
	assert.Equal(t, "Test Name", m["name"])
}

type flatInner struct {
	Code string `db:"code"`
}

type flatPointed struct {
	Note string `db:"note"`
}

type flatOuter struct {
	Code string `db:"code"`
	flatInner
	*flatPointed
	Skip string `db:"-"`
}

// Writes and add-on line checks walk the same fields: a shadowed embedded
// field is still visited, and embedded pointers are descended into.
func TestStructFieldsWithEmbeddedKeepsShadowedAndPointerFields(t *testing.T) {
	var got []string
	for field := range StructFieldsWithEmbedded(reflect.TypeFor[flatOuter]()) {
		got = append(got, fmt.Sprintf("%s%v", field.Name, field.Index))
	}
	assert.Equal(t, []string{"Code[0]", "flatInner[1]", "Code[1 0]", "flatPointed[2]", "Note[2 0]", "Skip[3]"}, got)

	var columns []string
	for _, field := range getOrCreateFlatMetadata(reflect.TypeFor[flatOuter]()).fields {
		columns = append(columns, fmt.Sprintf("%s%v", field.dbTag, field.indexPath))
	}
	assert.Equal(t, []string{"code[0]", "code[1 0]", "note[2 0]"}, columns)
}
