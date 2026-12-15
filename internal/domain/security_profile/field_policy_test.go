package security_profile

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

type vocabulary map[string]struct {
	fields map[string]bool
	parts  map[string]map[string]bool
}

func (v vocabulary) FieldPolicyVocabulary(key string) (map[string]bool, map[string]map[string]bool, bool) {
	e, ok := v[key]
	return e.fields, e.parts, ok
}

func TestValidateFieldPolicies(t *testing.T) {
	known := vocabulary{"doc": {
		fields: map[string]bool{"iso_code": true, "lines": true},
		parts:  map[string]map[string]bool{"lines": {"unit_price": true}},
	}}
	profile := func(p security.FieldPolicy) *SecurityProfile {
		return &SecurityProfile{FieldPolicies: map[string]*security.FieldPolicy{p.EntityName + ":" + p.Action: &p}}
	}

	for name, p := range map[string]security.FieldPolicy{
		"exclusion": {EntityName: "doc", Action: "read", AllowedFields: []string{"*", "-iso_code"}},
		"whitelist": {EntityName: "doc", Action: "write", AllowedFields: []string{"iso_code", "lines"}},
		"deny all":  {EntityName: "doc", Action: "read", AllowedFields: []string{}},
		"part":      {EntityName: "doc", Action: "read", AllowedFields: []string{"*"}, TableParts: map[string][]string{"lines": {"*", "-unit_price"}}},
	} {
		require.NoError(t, profile(p).ValidateFieldPolicies(known), name)
	}

	for name, p := range map[string]security.FieldPolicy{
		"json name":         {EntityName: "doc", Action: "read", AllowedFields: []string{"*", "-isoCode"}},
		"json whitelist":    {EntityName: "doc", Action: "read", AllowedFields: []string{"isoCode"}},
		"empty token":       {EntityName: "doc", Action: "read", AllowedFields: []string{"*", ""}},
		"unknown entity":    {EntityName: "Doc", Action: "read", AllowedFields: []string{"*"}},
		"unknown action":    {EntityName: "doc", Action: "post", AllowedFields: []string{"*"}},
		"unknown part":      {EntityName: "doc", Action: "read", AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*"}}},
		"part json name":    {EntityName: "doc", Action: "read", AllowedFields: []string{"*"}, TableParts: map[string][]string{"lines": {"*", "-unitPrice"}}},
		"column of another": {EntityName: "doc", Action: "read", AllowedFields: []string{"*"}, TableParts: map[string][]string{"lines": {"iso_code"}}},
	} {
		err := profile(p).ValidateFieldPolicies(known)
		require.Error(t, err, name)
		require.Equal(t, 400, apperror.GetHTTPStatus(err), name)
	}
}
