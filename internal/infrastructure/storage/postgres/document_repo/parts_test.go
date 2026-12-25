package document_repo

import (
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestRegisterTablePartRejectsConflictingPrefixes(t *testing.T) {
	for _, tt := range []struct {
		name string
		give []entity.Part
		want string
	}{
		{"camel then snake", []entity.Part{{Key: "camel", Field: "visitReasons"}, {Key: "snake", Field: "visit_reasons"}}, `part filter prefix "visit_reasons" conflicts between parts "visitReasons" and "visit_reasons"`},
		{"snake then camel", []entity.Part{{Key: "snake", Field: "visit_reasons"}, {Key: "camel", Field: "visitReasons"}}, `part filter prefix "visit_reasons" conflicts between parts "visit_reasons" and "visitReasons"`},
		{"own alias", []entity.Part{{Key: "goods", Field: "goods"}}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			def := entity.Definition{Kind: entity.DocumentKind, Key: "visit", Name: "Visit", Route: "visits", Table: "doc_visits", Parts: tt.give}
			repo := &BaseDocumentRepo[*entity.Document]{tableName: def.Table}
			register := func() {
				for _, part := range def.Parts {
					repo.RegisterTablePart(part.Field, def.MustPartTable(part.Key), "document_id", nil)
				}
			}
			if tt.want == "" {
				require.NoError(t, def.Validate())
				require.NotPanics(t, register)
				return
			}
			require.PanicsWithValue(t, `document "doc_visits": `+tt.want, register)
			require.ErrorContains(t, def.Validate(), tt.want)
		})
	}
}

// A repository filters by the lines of every part its Definition declares,
// whoever builds it.
func TestDocumentRepoFiltersByDeclaredParts(t *testing.T) {
	type line struct {
		LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
		LineNo int    `db:"line_no" json:"lineNo"`
		Reason string `db:"reason" json:"reason"`
	}
	type document struct {
		entity.Document
		Reasons []line `db:"-" json:"visitReasons"`
	}
	def := entity.Definition{Kind: entity.DocumentKind, Key: "visit", Name: "Visit", Route: "visits", Table: "doc_visits",
		Parts: []entity.Part{{Key: "reasons", Field: "visitReasons"}}}
	repo := NewDocumentRepoForDefinition(def, []string{"id"}, func() *document { return new(document) })
	require.Equal(t, "doc_visits__reasons", repo.tableParts["visitReasons"].TableName)
	require.Contains(t, repo.tableParts["visitReasons"].Fields, "reason")

	def.Parts[0].Field = "missing"
	require.PanicsWithValue(t, `document "Visit": the model has no lines with json name "missing"`, func() {
		NewDocumentRepoForDefinition(def, []string{"id"}, func() *document { return new(document) })
	})
}

func TestStoredPartWriteErrorConfirmsForeignKeyColumn(t *testing.T) {
	type line struct {
		LineID id.ID `db:"line_id" json:"lineId" meta:"type:id"`
		LineNo int   `db:"line_no" json:"lineNo"`
		ItemID id.ID `db:"sku_code" json:"supplierSkuId"`
	}
	part, err := deriveStoredPart("visitReasons", "doc_visits__reasons", reflect.TypeFor[line]())
	require.NoError(t, err)
	for _, tt := range []struct {
		name string
		give pgconn.PgError
		want string
	}{
		{"unknown constraint", pgconn.PgError{ConstraintName: "arbitrary_fk"}, ""},
		{"unparseable detail", pgconn.PgError{ConstraintName: "arbitrary_fk", Detail: "unavailable"}, ""},
		{"not a row column", pgconn.PgError{ConstraintName: "sku_code", Detail: "Key (document_id)=(x) is not present"}, ""},
		{"constraint names a column", pgconn.PgError{ConstraintName: "sku_code"}, "visitReasons.supplierSkuId"},
		{"conventional constraint", pgconn.PgError{ConstraintName: "doc_visits__reasons_sku_code_fkey"}, "visitReasons.supplierSkuId"},
		{"detail confirms column", pgconn.PgError{ConstraintName: "arbitrary_fk", Detail: "Key (sku_code)=(x) is not present"}, "visitReasons.supplierSkuId"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.give.Code = "23503"
			var got *apperror.AppError
			require.ErrorAs(t, part.writeError(&tt.give), &got)
			require.Equal(t, "INVALID_REFERENCE", got.Code)
			if tt.want == "" {
				require.NotContains(t, got.Details, "field")
			} else {
				require.Equal(t, tt.want, got.Details["field"])
			}
		})
	}
}
