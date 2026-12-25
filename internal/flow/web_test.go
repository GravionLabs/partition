package flow_test

import (
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// The page "Flows" of the web app says what each flow is for.
func TestWebAppDescribesEveryFlow(t *testing.T) {
	data, err := os.ReadFile("../../web/src/app/flows/catalog.ts")
	if err != nil {
		t.Fatal(err)
	}
	var described []string
	for _, m := range regexp.MustCompile(`(?m)^  '?([a-z-]+)'?: \{`).FindAllStringSubmatch(string(data), -1) {
		described = append(described, m[1])
	}
	var registered []string
	for _, f := range flow.Builtin().All() {
		registered = append(registered, f.Name())
	}
	slices.Sort(described)
	slices.Sort(registered)
	if registered = slices.Compact(registered); !slices.Equal(described, registered) {
		t.Errorf("web/src/app/flows/catalog.ts describes %q, registered are %q", described, registered)
	}
}
