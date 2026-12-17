package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitProject(t *testing.T) {
	project := filepath.Join(t.TempDir(), "app")
	args := []string{"init", "--module", "example.com/app", "--dir", project}

	if err := run(t.Context(), args); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"main.go", "main_test.go", "Makefile", ".env.example", ".gitignore", "token.abi.json"} {
		if _, err := os.Stat(filepath.Join(project, name)); err != nil {
			t.Error(err)
		}
	}

	path := filepath.Join(project, "go.mod")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(string(data), "module example.com/app\n") {
		t.Fatalf("go.mod = %s", data)
	}

	if err := run(t.Context(), args); err == nil {
		t.Fatal("second init overwrote an existing project")
	}
}

func TestInitPostgresTemplates(t *testing.T) {
	for _, name := range []string{"payments", "indexer"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()

			args := []string{"init", "--template", name, "--module", "example.com/myapp", "--dir", dir}
			if err := run(t.Context(), args); err != nil {
				t.Fatal(err)
			}

			for _, file := range []string{"compose.yaml", "main.go", "main_test.go", "go.mod", ".env.example", "evmkit.yaml"} {
				if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
					t.Error(err)
				}
			}

			if err := run(t.Context(), args); err == nil {
				t.Fatal("scaffold overwrote an existing file")
			}
		})
	}
}
