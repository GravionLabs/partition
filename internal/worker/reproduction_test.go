package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

// The worker names the field to its sessions and passes on what they wrote,
// whatever its shape.
func TestTheReproductionOfASessionIsPassedOn(t *testing.T) {
	if shape := shapes[protocol.ResultPullRequest]; !strings.Contains(shape, `"reproduction"`) || !strings.Contains(shape, "only when the task asks") {
		t.Errorf("shape %s", shape)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	for _, field := range []string{`{"command":"c","failure":"f","test":"T"}`, `"T fails"`} {
		body := `{"number":1,"head_commit":"0123456789012345678901234567890123456789","reproduction":` + field + `,"summary":"Done."}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		result, _, err := readResult(path, protocol.ResultPullRequest, (*credential)(nil).clean)
		if err != nil || !strings.Contains(string(result), `"reproduction":`+field) {
			t.Errorf("result %s, %v", result, err)
		}
	}
}
