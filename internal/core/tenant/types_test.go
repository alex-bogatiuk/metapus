package tenant

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreateTenantInputValidateCanonicalSlug(t *testing.T) {
	input := CreateTenantInput{
		Configuration: "probe",
		Slug:          "  Acme-Europe  ",
		DisplayName:   " ACME Europe ",
	}

	require.NoError(t, input.Validate())
	require.Equal(t, "acme-europe", input.Slug)
	require.Equal(t, "ACME Europe", input.DisplayName)
	require.Equal(t, PlanStandard, input.Plan)
	require.Equal(t, "localhost", input.DBHost)
	require.Equal(t, 5432, input.DBPort)
}

func TestCreateTenantInputValidateRejectsUnsafeSlugs(t *testing.T) {
	for _, slug := range []string{
		"-acme",
		"acme-",
		"acme_eu",
		"acme eu",
		"acme;drop-database",
		strings.Repeat("a", 64),
	} {
		t.Run(slug, func(t *testing.T) {
			input := CreateTenantInput{Configuration: "probe", Slug: slug, DisplayName: "ACME"}
			require.Error(t, input.Validate())
		})
	}
}

func TestGenerateDatabaseNameUsesTenantID(t *testing.T) {
	name, err := GenerateDatabaseName("0195d5a8-f32a-7bc8-a901-1234567890ab")

	require.NoError(t, err)
	require.Equal(t, "mt_0195d5a8f32a7bc8a9011234567890ab", name)
	require.Len(t, name, 35)
}

func TestSchemaNamesItsStackAndVersions(t *testing.T) {
	base := Schema{Configuration: "store", Version: 11, ConfigurationVersion: 3}
	shop := base
	shop.AddOn, shop.AddOnVersion = "shop", 2

	require.Equal(t, "store", base.Stack())
	require.Equal(t, "store+shop", shop.Stack())
	require.Equal(t, "platform 11, store 3", base.Versions())
	require.Equal(t, "platform 11, store 3, shop 2", shop.Versions())

	older := shop
	older.Version, older.ConfigurationVersion, older.AddOnVersion = 10, 2, 1
	require.True(t, older.SameStack(shop), "versions do not change the stack")
	require.False(t, older.Matches(shop))
	require.False(t, base.SameStack(shop), "the add-on is part of the stack")
	require.False(t, Schema{Configuration: "crypto"}.SameStack(base))
}
