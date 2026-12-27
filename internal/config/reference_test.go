package config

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

	"github.com/GravionLabs/partition/internal/flow"
	"go.yaml.in/yaml/v3"
)

// keyTypes adds to types every key below a type of partition.yaml, by its
// yaml tag, with the type the table of docs/configuration.md names.
func keyTypes(t reflect.Type, prefix string, types map[string]string) {
	for i := range t.NumField() {
		field := t.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if !field.IsExported() || name == "-" {
			continue
		}
		key := prefix + name
		if slices.Contains(movedKeys, key) {
			continue
		}
		typ := field.Type
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		switch {
		case typ == reflect.TypeFor[Duration]():
			types[key] = "duration"
		case typ == reflect.TypeFor[yaml.Node]():
			// A text whose missing key and empty value differ.
			types[key] = "string"
		case typ.Kind() == reflect.Struct:
			types[key] = "section"
			keyTypes(typ, key+".", types)
		case typ.Kind() == reflect.Map:
			types[key] = "map"
			entry := key + ".<" + map[string]string{"flows": "name", "tasks": "kind", "repositories": "owner/repo", "roles": "role", "steps": "step"}[name] + ">"
			if typ.Elem().Kind() == reflect.Struct {
				types[entry] = "section"
				keyTypes(typ.Elem(), entry+".", types)
			} else {
				types[entry] = scalarType(typ.Elem())
			}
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
	case reflect.Float64:
		return "number"
	case reflect.Bool:
		return "boolean"
	}
	return t.String()
}

// keyDefaults are the defaults of the code, as the table writes them. A new key
// has to be added here.
func keyDefaults() map[string]string {
	code := func(v any) string {
		switch v := v.(type) {
		case int:
			return "`" + strconv.Itoa(v) + "`"
		case float64:
			return "`" + strconv.FormatFloat(v, 'f', -1, 64) + "`"
		case time.Duration:
			s := v.String()
			if strings.HasSuffix(s, "m0s") {
				s = strings.TrimSuffix(s, "0s")
			}
			return "`" + s + "`"
		}
		return "`" + v.(string) + "`"
	}
	policy := flow.DefaultPolicy("", "")
	var strong []string
	var task flow.Policy
	for _, fl := range flow.Builtin().All() {
		if t, ok := fl.(flow.TaskFlow); ok {
			task = flow.DefaultTaskPolicy("", "", t.TaskKind())
			if task.Tier != policy.Tier && !slices.Contains(strong, code(t.TaskKind())) {
				strong = append(strong, code(t.TaskKind()))
			}
		}
	}
	slices.Sort(strong)
	defaults := map[string]string{
		"request_timeout":  code(DefaultRequestTimeout),
		"github.reconcile": code(DefaultReconcile),
		"github.reader":    code(ReaderREST),
		"repositories.<owner/repo>.release.faults": code(FaultsPropose),
		"flows.<name>.version":                     "latest",
		"flows.<name>.roles.<role>.prompt":         "of the flow",
		"flows.<name>.roles.<role>.tier":           "of the flow",
		"flows.<name>.roles.<role>.harness":        code(policy.Harness),
		"flows.<name>.roles.<role>.model":          "of the tier",
		"flows.<name>.budget":                      code(policy.Budget),
		"flows.<name>.conflict_budget":             code(policy.ConflictBudget),
		"flows.<name>.merge_method":                code(policy.MergeMethod),
		"flows.<name>.checks_timeout_minutes":      code(policy.ChecksTimeoutMinutes),
		"flows.<name>.base_timeout_minutes":        code(policy.BaseTimeoutMinutes),
		"flows.<name>.steps.<step>":                code("on"),
		"tasks.<kind>.prompt":                      "built-in",
		"tasks.<kind>.tier":                        code(policy.Tier) + "; " + code(policy.StrongTier) + " for " + strings.Join(strong, ", "),
		"tasks.<kind>.harness":                     code(task.Harness),
		"tasks.<kind>.budget":                      code(task.Budget),
		"tasks.<kind>.run_cost_usd":                code(flow.DefaultObserveRunCostUSD) + "; " + code(flow.DefaultProjectReviewRunCostUSD) + " for " + code(flow.KindProjectReview) + " and " + code(flow.KindBreakdown),
		"tasks.<kind>.week_cost_usd":               code(flow.DefaultObserveWeekCostUSD) + "; " + code(flow.DefaultProjectReviewWeekCostUSD) + " for " + code(flow.KindProjectReview) + " and " + code(flow.KindBreakdown),
	}
	defaults["web.prompt_editor_role"] = code(DefaultPromptEditorRole)
	defaults["web.docs_url"] = code(DefaultDocsURL)
	for _, key := range requiredKeys {
		defaults[key] = "required"
	}
	return defaults
}

// requiredKeys are refused when they are left out, which
// TestTheRequiredKeysAreRequired shows.
var requiredKeys = []string{
	"backup.command", "notify.url_file",
	"web.issuer", "web.audience", "web.client_id", "web.keys_url", "web.roles_claim", "web.admin_role", "web.operator_role",
	"flows", "flows.<name>.flow", "routes", "routes[].policy",
}

// tableRows returns type and default of every row of the table of the keys.
func tableRows(t *testing.T) (types, defaults map[string]string) {
	t.Helper()
	page, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, ok := strings.Cut(string(page), "| Key | Type | Default | Meaning |\n| :-- | :-- | :-- | :-- |\n")
	if !ok {
		t.Fatal("docs/configuration.md has no table of the keys")
	}
	table, _, _ = strings.Cut(table, "\n\n")
	types, defaults = map[string]string{}, map[string]string{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 6 || strings.TrimSpace(cells[4]) == "" {
			t.Fatalf("%q is not a row with a meaning", line)
		}
		key := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if _, twice := types[key]; twice {
			t.Errorf("%s is listed twice", key)
		}
		types[key], defaults[key] = strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3])
	}
	return types, defaults
}

func TestTheTableOfKeysHasEveryKeyWithTypeAndDefault(t *testing.T) {
	t.Parallel()
	types := map[string]string{}
	keyTypes(reflect.TypeFor[File](), "", types)
	defaults := keyDefaults()
	listed, listedDefaults := tableRows(t)
	all := maps.Clone(types)
	maps.Copy(all, listed)
	for _, key := range slices.Sorted(maps.Keys(all)) {
		switch {
		case types[key] == "":
			t.Errorf("docs/configuration.md lists %s, which is no key", key)
		case listed[key] == "":
			t.Errorf("docs/configuration.md has no row for %s", key)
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
	for key := range defaults {
		if types[key] == "" {
			t.Errorf("a default is given for %s, which is no key", key)
		}
	}
}

func TestTheRequiredKeysAreRequired(t *testing.T) {
	t.Parallel()
	const full = `
backup: {command: "true"}
notify: {url_file: notify.url}
web:
  issuer: https://id.example/realms/p
  audience: a
  client_id: c
  keys_url: https://id.example/certs
  roles_claim: roles
  admin_role: admin
  operator_role: operator
flows: {standard: {flow: default}}
routes: [{policy: standard}]
`
	load := func(document map[string]any) error {
		data, err := yaml.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "partition.yaml")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = Load(path, flow.Builtin())
		return err
	}
	parse := func() map[string]any {
		var document map[string]any
		if err := yaml.Unmarshal([]byte(full), &document); err != nil {
			t.Fatal(err)
		}
		return document
	}
	if err := load(parse()); err != nil {
		t.Fatal(err)
	}
	for _, key := range requiredKeys {
		document := parse()
		section := any(document)
		parts := strings.Split(strings.NewReplacer("<name>", "standard", "[]", ".0").Replace(key), ".")
		for _, part := range parts[:len(parts)-1] {
			if list, ok := section.([]any); ok {
				section = list[0]
				continue
			}
			section = section.(map[string]any)[part]
		}
		delete(section.(map[string]any), parts[len(parts)-1])
		if err := load(document); err == nil {
			t.Errorf("a file without %s is accepted", key)
		}
	}
}
