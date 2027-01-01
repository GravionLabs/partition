package flow_test

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// mostVersions is how many versions of a flow may be registered: the latest and
// the one before.
const mostVersions = 2

// An older version goes with its fixtures once no item is open on it.
func TestNoFlowHasMoreVersionsThanAllowed(t *testing.T) {
	r := flow.Builtin()
	for _, f := range r.All() {
		if versions := r.Versions(f.Name()); len(versions) > mostVersions {
			t.Errorf("flow %s has the versions %v, want at most %d", f.Name(), versions, mostVersions)
		}
	}
	if got := r.Versions("default"); !slices.Equal(got, []int{20, 21}) {
		t.Errorf("the versions of default are %v, want 20 and 21", got)
	}
}

func TestAVersionThatIsGoneIsReadAsTheLatest(t *testing.T) {
	r := flow.Builtin()
	for _, c := range []struct {
		name    string
		version int
		reads   int // 0 for none
		gone    bool
	}{
		{"default", 1, 21, true},
		{"default", 17, 21, true},
		{"default", 18, 21, true},
		{"default", 19, 21, true},
		{"default", 20, 20, false},
		{"default", 21, 21, false},
		// Of a release after this one, before a way back.
		{"default", 22, 0, false},
		{"default", 0, 0, false},
		{"draft", 1, 1, false},
		{"unknown", 1, 0, false},
	} {
		f, ok := r.Get(c.name, c.version)
		if ok != (c.reads != 0) || (ok && f.Version() != c.reads) {
			t.Errorf("Get(%s, %d) = %v, %t, want version %d", c.name, c.version, f, ok, c.reads)
		}
		if got := r.Gone(c.name, c.version); got != c.gone {
			t.Errorf("Gone(%s, %d) = %t", c.name, c.version, got)
		}
		// What a person names is never another version.
		if _, ok := r.Registered(c.name, c.version); ok != (c.reads != 0 && !c.gone) {
			t.Errorf("Registered(%s, %d) = %t", c.name, c.version, ok)
		}
	}
}
