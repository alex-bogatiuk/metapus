// Package documents holds the crypto configuration's document attributes.
package documents

import "github.com/alex-bogatiuk/metapus/pkg/sdk/id"

// Origin identifies the operation that produced a crypto document. It can
// point to a verification, incident or activation task outside the document registry.
type Origin struct {
	BasisType string `db:"basis_type" json:"basisType,omitempty" meta:"label:Тип источника"`
	BasisID   *id.ID `db:"basis_id" json:"basisId,omitempty" meta:"label:Источник,type:id"`
}
