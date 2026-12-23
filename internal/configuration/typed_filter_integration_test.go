//go:build integration

package configuration_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type filterLine struct {
	LineID id.ID           `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int             `db:"line_no" json:"lineNo"`
	Target entity.TypedRef `db:"target" json:"target" meta:"refs:filter_doc"`
}
type filterDoc struct {
	entity.Document
	Target entity.TypedRef `db:"target" json:"target" meta:"refs:pair_target"`
	Lines  []filterLine    `db:"-" json:"lines"`
}

func (filterDoc) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "filter_doc", Name: "FilterDoc", Table: "doc_filter", Route: "filter-doc", Parts: []entity.Part{{Key: "lines", Field: "lines"}}}
}

func (*filterDoc) GetDocumentType() string { return "FilterDoc" }

func TestTypedRefFilterFieldsResolved(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	_, err := db.Pool.Exec(ctx, `create table doc_filter(id uuid,number text,deletion_mark bool,target_type text,target_id uuid);create table doc_filter__lines(document_id uuid,target_type text,target_id uuid)`)
	require.NoError(t, err)
	def := filterDoc{}.EntityDefinition()
	repo := document_repo.NewDocumentRepoForDefinition(def, postgres.ExtractDBColumns[filterDoc](), func() *filterDoc { return &filterDoc{} })
	document_repo.NewPartStore[*filterDoc](def).RegisterFilters(repo)
	check := func(field, value string, status int) {
		t.Helper()
		_, err := repo.ListIDs(ctx, domain.ListFilter{AdvancedFilters: []filter.Item{{Field: field, Operator: "eq", Value: value}}}, 10)
		if status == 200 {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
			require.Equal(t, status, apperror.GetHTTPStatus(err))
		}
	}
	check("number", "1", 200)
	check("target_type", "PairTarget", 500)
	for _, first := range []bool{false, true, true} {
		configuration.Compose(none.New(), func(r *v1.FactoryRegistry) {
			cat := v1.Catalog[targetPair](metadata.Presentation{})
			if first {
				r.RegisterCatalog(cat)
			}
			r.RegisterDocument(v1.Document[filterDoc](metadata.Presentation{}))
			if !first {
				r.RegisterCatalog(cat)
			}
		})
		check("target_type", "PairTarget", 200)
		check("target_type", "FilterDoc", 400)
		check("lines.target_type", "FilterDoc", 200)
		check("lines.target_type", "PairTarget", 400)
	}
}
