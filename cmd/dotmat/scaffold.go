package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed template.dmt
var template string

// scaffold creates the project files and never overwrites existing ones.
func scaffold(dir, name string) error {
	files := []struct{ path, body string }{
		{"dotmat.toml", fmt.Sprintf("name = %q\n", name)},
		{filepath.Join("src", "main.dmt"), template},
		{".gitignore", "build/\n"},
	}
	for _, f := range files {
		path := filepath.Join(dir, f.path)
		if _, err := os.Stat(path); err == nil {
			fmt.Println("keep  ", path)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(f.body), 0o644); err != nil {
			return err
		}
		fmt.Println("create", path)
	}
	return nil
}
