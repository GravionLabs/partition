package worker

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"
)

// keyTypes adds to types every key below a type of worker.yaml, by its yaml
// tag, with the type the table of docs/worker.md names.
func keyTypes(t reflect.Type, prefix string, types map[string]string) {
	for i := range t.NumField() {
		field := t.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		// A key that does nothing any more has no row.
		if !field.IsExported() || name == "-" || field.Type == reflect.TypeFor[gone]() {
			continue
		}
		key, typ := prefix+name, field.Type
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		switch {
		case typ == reflect.TypeFor[Inherit]():
			types[key] = "list of strings or `all`"
		case typ == reflect.TypeFor[Duration]():
			types[key] = "duration"
		case typ.Kind() == reflect.Map:
			entry := ".<tier>"
			if typ.Elem() == reflect.TypeFor[Deploy]() {
				entry = ".<repo>"
			}
			types[key], types[key+entry] = "map", "section"
			keyTypes(typ.Elem(), key+entry+".", types)
		case typ.Kind() == reflect.Slice && typ.Elem().Kind() == reflect.Struct:
			types[key] = "list"
			keyTypes(typ.Elem(), key+"[].", types)
		case typ.Kind() == reflect.Slice:
			types[key] = "list of " + scalarType(typ.Elem()) + "s"
		default:
			types[key] = scalarType(typ)
		}
	}
}

func scalarType(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Int:
		return "integer"
	case reflect.Bool:
		return "boolean"
	}
	return t.String()
}

// The smallest file that is accepted: the required keys and no other.
const smallest = `
repositories: /clones/{owner}/{repo}
dispatcher_fingerprint: sha256:0000000000000000000000000000000000000000000000000000000000000000
harnesses:
  - harness: claude
    accounts: [personal]
`

var requiredKeys = []string{
	"repositories", "dispatcher_fingerprint", "harnesses", "harnesses[].harness", "harnesses[].accounts",
	"shares[].repo", "shares[].slots",
}

func loadDocument(t *testing.T, document map[string]any) (Config, error) {
	t.Helper()
	data, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "worker.yaml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadConfig(path)
}

func smallestDocument(t *testing.T) map[string]any {
	t.Helper()
	var document map[string]any
	if err := yaml.Unmarshal([]byte(smallest), &document); err != nil {
		t.Fatal(err)
	}
	return document
}

// keyDefaults are the defaults as the code applies them to the smallest file,
// written as the table writes them.
func keyDefaults(t *testing.T) map[string]string {
	t.Helper()
	c, err := loadDocument(t, smallestDocument(t))
	if err != nil {
		t.Fatal(err)
	}
	duration := func(d Duration) string {
		s := time.Duration(d).String()
		for _, zero := range []string{"0s", "0m"} {
			if strings.HasSuffix(s, "m"+zero) || strings.HasSuffix(s, "h"+zero) {
				s = strings.TrimSuffix(s, zero)
			}
		}
		return "`" + s + "`"
	}
	// lend and session_logs are not completed: lend is read by fromFile, and
	// session_logs counts unless it is off.
	if c.Harnesses[0].Command != c.Harnesses[0].Harness {
		t.Errorf("command is %q", c.Harnesses[0].Command)
	}
	defaults := map[string]string{
		"name":                "`" + c.Name + "`",
		"slots":               "`" + strconv.Itoa(c.Slots) + "`",
		"worktree_dir":        "`" + c.WorktreeDir + "`",
		"time_limit":          duration(c.TimeLimit),
		"grace":               duration(c.Grace),
		"lend":                "`" + strconv.FormatBool(c.fromFile().lend) + "`",
		"session_logs":        "`on`",
		"harnesses[].command": "the harness name",
	}
	for _, key := range requiredKeys {
		defaults[key] = "required"
	}
	return defaults
}

func TestTheTableOfKeysHasEveryKeyWithTypeAndDefault(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../../docs/worker.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(page), "| Key | Type | Default | Meaning |\n| :-- | :-- | :-- | :-- |\n")
	if !ok {
		t.Fatal("docs/worker.md has no table of the keys")
	}
	table, _, _ = strings.Cut(table, "\n\n")
	listed, listedDefaults := map[string]string{}, map[string]string{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 6 || strings.TrimSpace(cells[4]) == "" {
			t.Fatalf("%q is not a row with a meaning", line)
		}
		key := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if _, twice := listed[key]; twice {
			t.Errorf("%s is listed twice", key)
		}
		listed[key], listedDefaults[key] = strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3])
	}
	types := map[string]string{}
	keyTypes(reflect.TypeFor[Config](), "", types)
	defaults := keyDefaults(t)
	all := maps.Clone(types)
	maps.Copy(all, listed)
	for _, key := range slices.Sorted(maps.Keys(all)) {
		switch {
		case types[key] == "":
			t.Errorf("docs/worker.md lists %s, which is no key", key)
		case listed[key] == "":
			t.Errorf("docs/worker.md has no row for %s", key)
		default:
			if listed[key] != types[key] {
				t.Errorf("%s: type %q in the table, %q in the code", key, listed[key], types[key])
			}
			want := defaults[key]
			if want == "" {
				want = "none"
			}
			if listedDefaults[key] != want {
				t.Errorf("%s: default %q in the table, %q in the code", key, listedDefaults[key], want)
			}
		}
	}
}

func TestTheRequiredKeysAreRequired(t *testing.T) {
	t.Parallel()
	for _, key := range requiredKeys {
		document := smallestDocument(t)
		document["shares"] = []any{map[string]any{"repo": "acme/shop", "slots": 1}}
		if _, err := loadDocument(t, document); err != nil {
			t.Fatal(err)
		}
		list, name, nested := strings.Cut(key, "[].")
		if nested {
			delete(document[list].([]any)[0].(map[string]any), name)
		} else {
			delete(document, key)
		}
		if _, err := loadDocument(t, document); err == nil {
			t.Errorf("a file without %s is accepted", key)
		}
	}
}
