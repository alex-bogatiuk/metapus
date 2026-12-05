package main

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIntegrationRunnerRequiresExplicitCluster(t *testing.T) {
	t.Setenv("METAPUS_TEST_ADMIN_DSN", "")
	require.ErrorContains(t, run(context.Background()), "must identify")
	t.Setenv("METAPUS_TEST_ADMIN_DSN", "not a PostgreSQL URL")
	require.ErrorContains(t, run(context.Background()), "must be a postgres")
}

func TestIntegrationEnvironmentCannotReuseInputDatabase(t *testing.T) {
	want := map[string]string{
		"DATABASE_URL":               "postgres://admin/generated_database",
		"METAPUS_TEST_DATABASE_DSN":  "postgres://admin/generated_database",
		"METAPUS_TEST_MIGRATION_DSN": "postgres://admin/generated_database",
		"METAPUS_TEST_ADMIN_DSN":     "postgres://admin/test_cluster",
		"PATH":                       "tools",
	}
	original := []string{"PATH=tools"}
	for key := range want {
		if key != "PATH" {
			original = append(original, key+"=do-not-touch")
		}
	}
	env := integrationEnv(original, "postgres://admin/test_cluster", "postgres://admin/generated_database")
	counts := map[string]int{}
	got := map[string]string{}
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		counts[key]++
		got[key] = value
	}
	require.Equal(t, want, got)
	for _, count := range counts {
		require.Equal(t, 1, count)
	}
}

func TestIntegrationRunnerRunsTheWholeSuiteOrTheGivenArguments(t *testing.T) {
	flags := []string{"-tags=integration", "-race", "-count=1", "-p=1", "-timeout=60m"}
	require.Equal(t, append(append([]string{}, flags...), "./..."), testArgs(nil))
	given := []string{"-run", "^TestX$", "-coverprofile=c.out", "./internal/x/"}
	require.Equal(t, append(append([]string{}, flags...), given...), testArgs(given))
}
