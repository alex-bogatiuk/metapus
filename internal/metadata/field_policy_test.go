package metadata

import (
	"testing"

	"github.com/stretchr/testify/require"
)

type policyProbe struct {
	ISOCode  string            `db:"iso_code" json:"isoCode"`
	Computed string            `json:"computed"`
	Lines    []policyProbeLine `db:"-" json:"lines"`
}

type policyProbeLine struct {
	UnitPrice int64 `db:"unit_price" json:"unitPrice"`
}

func TestFieldPolicyVocabularyNamesColumns(t *testing.T) {
	reg := NewRegistry()
	def := Inspect(policyProbe{}, "PolicyProbe", TypeDocument)
	def.Key = "policy_probe"
	// An add-on field has no column of the entity's table: its own table's
	// column names it.
	def.Fields = append(def.Fields, FieldDef{Name: "warrantyMonths", Extension: &ExtensionColumn{Table: "ext_probe", Column: "warranty_months"}})
	def.Attachments = true
	reg.Register(def)

	fields, parts, ok := reg.FieldPolicyVocabulary("policy_probe")
	require.True(t, ok)
	require.Equal(t, map[string]bool{"iso_code": true, "computed": true, "warranty_months": true, "lines": true, "attachments": true}, fields,
		"columns, the add-on column, the JSON name of a field without one, the table parts and the files")
	require.Equal(t, map[string]map[string]bool{"lines": {"unit_price": true}}, parts)

	registered, ok := reg.Get("policy_probe")
	require.True(t, ok)
	keys := map[string]string{}
	for _, f := range registered.Fields {
		keys[f.Name] = f.PolicyKey
	}
	require.Equal(t, map[string]string{"isoCode": "iso_code", "computed": "computed", "warrantyMonths": "warranty_months"}, keys,
		"/meta gives the editor the key the server checks")
	require.Equal(t, "unit_price", registered.TableParts[0].Columns[0].PolicyKey)
	require.Empty(t, def.Fields[0].PolicyKey, "Register leaves the caller's definition alone")

	for _, other := range []string{"PolicyProbe", "policyprobe", "missing"} {
		_, _, ok := reg.FieldPolicyVocabulary(other)
		require.False(t, ok, "policies are looked up by the exact key, not %q", other)
	}
}
