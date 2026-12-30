package architecture_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Inspect the actual command's transitive imports, excluding test harnesses.
func TestEquipmentAgentRunsWithoutServer(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "./cmd/metapus-agent")
	cmd.Dir = repositoryRoot(t)
	data, err := cmd.CombinedOutput()
	require.NoError(t, err, string(data))
	deps := strings.Fields(string(data))
	require.Contains(t, deps, module+"internal/agent")
	// google/uuid implements database/sql/driver.Value. Check the
	// connection package itself and the complete PostgreSQL adapter tree.
	require.NotContains(t, deps, "database/sql")
	for _, dep := range deps {
		for _, root := range []string{"github.com/jackc/pgx", "github.com/lib/pq", "github.com/gin-gonic/gin", "github.com/pressly/goose",
			module + "db", module + "configurations", module + "extensions", module + "internal/bootstrap", module + "internal/configuration", module + "internal/infrastructure", module + "internal/domain"} {
			if dep == root || strings.HasPrefix(dep, root+"/") {
				t.Errorf("server dependency in metapus-agent: %s", dep)
			}
		}
	}
}
