// Package template renders the files a new product starts from
// (templates/, ADR 0019). It writes nothing and knows nothing of GitHub.
package template

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/GravionLabs/partition/templates"
)

// Input is what the files of a template are rendered for.
type Input struct {
	// Repo is the repository of the product, as owner/name. The command is
	// named like it.
	Repo string
	// Idea is what a person wrote about the product; it is taken as it is.
	Idea string
	// Version is that of the partition that writes the product.
	Version string
}

// File is a file of the product.
type File struct {
	// Path is relative to the root of the product, with slashes.
	Path       string
	Data       []byte
	Executable bool
}

// A name that begins with a dot or an underscore would give a folder cmd/<name>
// that the Go tools leave out, and one that ends with a dot is no element of a
// module path.
var repository = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?/([A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9_-])?)$`)

// reserved are folder names the Go tools treat in a way of their own.
var reserved = []string{"testdata", "vendor"}

// namedFolder is where the files of the command lie in a template, whose name
// the product gives.
const namedFolder = "cmd/name/"

// Render returns the files of the template of a kind, such as cli, in the order
// of their paths in the template. A file whose name ends in .tmpl is filled in
// and loses the ending; every other one is copied.
func Render(kind string, in Input) ([]File, error) {
	name, err := in.name()
	if err != nil {
		return nil, err
	}
	kinds, err := fs.ReadDir(templates.Files, ".")
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(kinds, func(k fs.DirEntry) bool { return k.Name() == kind }) {
		return nil, fmt.Errorf("there is no template of the kind %q", kind)
	}
	root, err := fs.Sub(templates.Files, kind)
	if err != nil {
		return nil, err
	}
	data := struct {
		Input
		Name string
	}{in, name}
	data.Idea = strings.TrimSpace(data.Idea)
	var files []File
	err = fs.WalkDir(root, ".", func(at string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(root, at)
		if err != nil {
			return err
		}
		to, fill := strings.CutSuffix(at, ".tmpl")
		if fill {
			if content, err = filled(at, content, data); err != nil {
				return err
			}
		}
		if rest, ok := strings.CutPrefix(to, namedFolder); ok {
			to = "cmd/" + name + "/" + rest
		}
		// An embedded file has no mode.
		files = append(files, File{Path: to, Data: content, Executable: strings.HasSuffix(to, ".sh")})
		return nil
	})
	return files, err
}

// name checks the input and returns the name of the repository, without its
// owner.
func (in Input) name() (string, error) {
	m := repository.FindStringSubmatch(in.Repo)
	switch {
	case m == nil || slices.Contains(reserved, m[1]):
		return "", fmt.Errorf("%q is no repository of the form owner/name that can name a Go command", in.Repo)
	case strings.TrimSpace(in.Idea) == "":
		return "", fmt.Errorf("the idea is empty")
	case in.Version == "":
		return "", fmt.Errorf("the version of partition is empty")
	}
	return m[1], nil
}

func filled(name string, content []byte, data any) ([]byte, error) {
	asJSON := func(v string) (string, error) {
		out, err := json.Marshal(v)
		return string(out), err
	}
	t, err := template.New(name).Funcs(template.FuncMap{"json": asJSON}).Parse(string(content))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, data); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
