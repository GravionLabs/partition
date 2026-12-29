package docs_test

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// A limit that is not raised with the versions hides the open items that the
// update leaves behind.
func TestTheQueryBeforeAnUpdateFindsEachVersionThatGoes(t *testing.T) {
	t.Parallel()
	found := regexp.MustCompile(`flow_name = 'default' AND flow_version < (\d+)`).FindAllStringSubmatch(read(t, "updating.md"), -1)
	if len(found) != 1 {
		t.Fatalf("updating.md has %d queries for the items on a version that goes, want 1", len(found))
	}
	if want := strconv.Itoa(flow.Builtin().Versions("default")[0]); found[0][1] != want {
		t.Errorf("updating.md asks for the versions below %s, the oldest that is left is %s", found[0][1], want)
	}
}
