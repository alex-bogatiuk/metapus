package architecture_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// module is the repository's module path with a trailing slash.
const module = "github.com/alex-bogatiuk/metapus/"

// repositoryConfiguration is a configuration of the repository: its name, its
// directory from the repository root and, for an add-on (надстройка), the
// base configuration it is built on.
type repositoryConfiguration struct {
	name string
	dir  string
	base string
}

// repositoryConfigurations lists every configuration of the repository; the
// architecture tests take the configurations' roots from it.
var repositoryConfigurations = []repositoryConfiguration{
	{name: "crypto", dir: "configurations/crypto"},
	{name: "trade", dir: "configurations/trade"},
	{name: "automotive", dir: "configurations/automotive", base: "trade"},
}

func TestEveryConfigurationIsClassified(t *testing.T) {
	t.Parallel()
	root := repositoryRoot(t)
	names := make([]string, 0, len(repositoryConfigurations))
	for _, c := range repositoryConfigurations {
		require.Equal(t, "configurations/"+c.name, c.dir, "configuration %s", c.name)
		names = append(names, c.name)
	}

	tests := []struct {
		give string
		want []string
	}{
		{give: "configurations", want: names},
		{give: "internal/configuration", want: []string{"none", "configurationtest"}},
	}
	for _, tt := range tests {
		t.Run(tt.give, func(t *testing.T) {
			entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(tt.give)))
			require.NoError(t, err)
			dirs := make([]string, 0, len(entries))
			for _, entry := range entries {
				if entry.IsDir() {
					dirs = append(dirs, entry.Name())
				}
			}
			require.ElementsMatch(t, tt.want, dirs, "subdirectories of %s", tt.give)
		})
	}
}

// pkg is the configuration's root import path.
func (c repositoryConfiguration) pkg() string { return module + c.dir }

// owns reports whether importPath is the configuration's root or below it.
func (c repositoryConfiguration) owns(importPath string) bool {
	return importPath == c.pkg() || strings.HasPrefix(importPath, c.pkg()+"/")
}

// configurationNamed returns the repository's configuration of that name.
func configurationNamed(name string) repositoryConfiguration {
	for _, c := range repositoryConfigurations {
		if c.name == name {
			return c
		}
	}
	panic("no repository configuration " + name)
}

// configurationOwning returns the configuration importPath belongs to.
func configurationOwning(importPath string) (repositoryConfiguration, bool) {
	for _, c := range repositoryConfigurations {
		if c.owns(importPath) {
			return c, true
		}
	}
	return repositoryConfiguration{}, false
}
