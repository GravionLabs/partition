package docs_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

var (
	composeVariable = regexp.MustCompile(`^\$\{([A-Z0-9_]+)(:-|-|:\?)([^}]*)\}$`)
	listenFlag      = regexp.MustCompile(`flags\.String\("((?:[a-z]+-)?listen)", "([^"]*)"`)
)

// published splits an entry of ports, "address:port:port in the container", at
// the colons that stand outside of a variable.
func published(entry string) []string {
	var parts []string
	depth, start := 0, 0
	for i, c := range entry {
		switch c {
		case '{':
			depth++
		case '}':
			depth--
		case ':':
			if depth == 0 {
				parts = append(parts, entry[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, entry[start:])
}

// defaultOf returns how the table writes the default of a part of an entry, and
// the variable that sets it, "" for a fixed one.
func defaultOf(part string) (value, variable string) {
	m := composeVariable.FindStringSubmatch(part)
	switch {
	case m != nil && m[2] == ":?":
		return "required", m[1]
	case m != nil:
		return "`" + m[3] + "`", m[1]
	case part == "":
		return "a free one", ""
	}
	return "`" + part + "`", ""
}

// composePorts returns a row, without the name of the listener, for every port
// a compose file publishes.
func composePorts(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../deploy/compose*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, file := range files {
		var compose struct {
			Services map[string]struct {
				Ports []string `yaml:"ports"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal([]byte(read(t, file)), &compose); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for service, s := range compose.Services {
			for _, entry := range s.Ports {
				parts := published(entry)
				if len(parts) != 3 {
					t.Fatalf("%s: %q is not address:port:port", file, entry)
				}
				address, addressVariable := defaultOf(parts[0])
				port, portVariable := defaultOf(parts[1])
				inside, _ := defaultOf(parts[2])
				var variables []string
				for _, v := range []string{addressVariable, portVariable} {
					if v != "" {
						variables = append(variables, "`"+v+"`")
					}
				}
				set := strings.Join(variables, ", ")
				if set == "" {
					set = "fixed"
				}
				rows = append(rows, strings.Join([]string{"`" + filepath.Base(file) + "`", "`" + service + "`", address, port, inside, set}, " | "))
			}
		}
	}
	slices.Sort(rows)
	return rows
}

// tableOf returns the rows below a header, without their first cell.
func tableOf(t *testing.T, page, header string) []string {
	t.Helper()
	_, table, ok := strings.Cut(page, header+"\n")
	if !ok {
		t.Fatalf("there is no table %q", header)
	}
	_, table, _ = strings.Cut(table, "\n") // the line below the header
	table, _, _ = strings.Cut(table, "\n\n")
	var rows []string
	for line := range strings.Lines(table) {
		name, rest, _ := strings.Cut(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if strings.TrimSpace(name) == "" {
			t.Errorf("%q names no listener", line)
		}
		rows = append(rows, strings.TrimSpace(rest))
	}
	return rows
}

func TestThePortsOfTheComposeFilesAreListedAndTheReverse(t *testing.T) {
	t.Parallel()
	listed := tableOf(t, read(t, "ports.md"),
		"| Listener | Compose file | Service | Default address | Default port | Port in the container | Set with |")
	slices.Sort(listed)
	code := composePorts(t)
	for _, row := range code {
		if !slices.Contains(listed, row) {
			t.Errorf("docs/ports.md has no row %q", row)
		}
	}
	for _, row := range listed {
		if !slices.Contains(code, row) {
			t.Errorf("docs/ports.md lists %q, which no compose file publishes so", row)
		}
	}
	if len(listed) != len(code) {
		t.Errorf("docs/ports.md has %d rows, the compose files publish %d ports", len(listed), len(code))
	}
}

func TestTheListenersOfTheBinaryAreListed(t *testing.T) {
	t.Parallel()
	var code []string
	for _, file := range filesBelow(t, "../cmd/partition") {
		if strings.HasSuffix(file, ".go") && !strings.HasSuffix(file, "_test.go") {
			for _, m := range listenFlag.FindAllStringSubmatch(read(t, file), -1) {
				value := "none"
				if m[2] != "" {
					value = "`" + m[2] + "`"
				}
				code = append(code, "`--"+m[1]+"` "+value)
			}
		}
	}
	var listed []string
	_, table, _ := strings.Cut(read(t, "ports.md"), "| Flag of `partition dispatch` | Serves | Default |\n| :-- | :-- | :-- |\n")
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) < 5 {
			break
		}
		listed = append(listed, strings.TrimSpace(cells[1])+" "+strings.TrimSpace(cells[3]))
	}
	slices.Sort(code)
	slices.Sort(listed)
	if len(code) == 0 || !slices.Equal(code, listed) {
		t.Errorf("docs/ports.md lists %v, the flags are %v", listed, code)
	}
}
