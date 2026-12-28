package flow_test

import (
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// mostVersions is how many versions of a flow may be registered: the latest and
// the one before. default may have three, but only while v17 is one of them. The
// exception ends with v17, which goes once its last open items, in handover, are
// done: #538, #1032, #1047, #1110, #1111, #1113, GravionLabs/cartouche#754 and
// GravionLabs/elysion#1180.
func mostVersions(name string, versions []int) int {
	if name == "default" && slices.Contains(versions, 17) {
		return 3
	}
	return 2
}

// An older version goes with its fixtures once no item is open on it.
func TestNoFlowHasMoreVersionsThanAllowed(t *testing.T) {
	r := flow.Builtin()
	for _, f := range r.All() {
		versions := r.Versions(f.Name())
		if most := mostVersions(f.Name(), versions); len(versions) > most {
			t.Errorf("flow %s has the versions %v, want at most %d", f.Name(), versions, most)
		}
	}
	if got := r.Versions("default"); !slices.Equal(got, []int{17, 18, 19}) {
		t.Errorf("the versions of default are %v, want 17, 18 and 19", got)
	}
}

func TestOnlyDefaultWithVersion17MayHaveThreeVersions(t *testing.T) {
	for _, c := range []struct {
		name     string
		versions []int
		want     int
	}{
		{"default", []int{17, 18, 19}, 3},
		{"default", []int{18, 19, 20}, 2},
		{"draft", []int{16, 17, 18}, 2},
	} {
		if got := mostVersions(c.name, c.versions); got != c.want {
			t.Errorf("%s %v: %d versions are allowed, want %d", c.name, c.versions, got, c.want)
		}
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
		{"default", 1, 19, true},
		{"default", 16, 19, true},
		{"default", 17, 17, false},
		{"default", 18, 18, false},
		{"default", 19, 19, false},
		// Of a release after this one, before a way back.
		{"default", 20, 0, false},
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
