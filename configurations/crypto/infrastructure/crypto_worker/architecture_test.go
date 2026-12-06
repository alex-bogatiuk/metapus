package crypto_worker

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGenericOrchestrationDoesNotImportFamilyAdapters(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read crypto_worker package: %v", err)
	}
	targets := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && filepath.Ext(name) == ".go" && !strings.HasSuffix(name, "_test.go") {
			targets = append(targets, name)
		}
	}
	if len(targets) == 0 {
		t.Fatal("crypto_worker contains no production Go files")
	}
	const infrastructurePkg = "github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/"
	forbidden := []string{
		"blockchain/tron",
		"blockchain/evm",
		"crypto/resources",
	}
	for _, dir := range forbidden {
		path := filepath.Join("..", filepath.FromSlash(dir))
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat family adapter %s: %v", path, err)
		}
		if !info.IsDir() {
			t.Fatalf("family adapter %s is not a directory", path)
		}
	}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			path := filepath.Clean(target)
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			for _, imported := range file.Imports {
				value, err := strconv.Unquote(imported.Path.Value)
				if err != nil {
					t.Fatalf("unquote import in %s: %v", path, err)
				}
				for _, dir := range forbidden {
					prefix := infrastructurePkg + dir
					if value == prefix || strings.HasPrefix(value, prefix+"/") {
						position := fileSetPosition(path, imported)
						t.Fatalf("generic orchestration imports family adapter %s at %s", value, position)
					}
				}
			}
		})
	}
}

func fileSetPosition(path string, node ast.Node) string {
	return path + ":" + strconv.Itoa(int(node.Pos()))
}
