// Command render-template writes the product a template gives into a folder, so
// that the job lint-workflows of CI can lint its workflows.
// Usage: go run ./scripts/render-template <directory>
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/GravionLabs/partition/internal/template"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] == "" {
		fmt.Fprintln(os.Stderr, "usage: render-template <directory>")
		os.Exit(2)
	}
	if err := render(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "render-template:", err)
		os.Exit(1)
	}
}

// render writes the command-line tool of a product that is made up.
func render(dir string) error {
	files, err := template.Render("cli", template.Input{Repo: "acme/product", Idea: "A product.", Version: "dev"})
	if err != nil {
		return err
	}
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f.Path))
		mode := os.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, f.Data, mode); err != nil {
			return err
		}
	}
	return nil
}
