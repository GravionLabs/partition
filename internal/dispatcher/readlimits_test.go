package dispatcher

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

func (e *webEnv) limits(token string) (int, protocol.ReadLimits) {
	e.t.Helper()
	resp, body := e.request(http.MethodGet, protocol.PathLimits, "Bearer "+token)
	var out protocol.ReadLimits
	if resp.StatusCode == http.StatusOK {
		if err := protocol.ValidateReadLimits([]byte(body)); err != nil {
			e.t.Fatalf("%v in %s", err, body)
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			e.t.Fatal(err)
		}
	}
	return resp.StatusCode, out
}

func limitKey(t *testing.T, sub protocol.ReadLimitSubject, name string) protocol.ReadLimitKey {
	t.Helper()
	i := slices.IndexFunc(sub.Keys, func(k protocol.ReadLimitKey) bool { return k.Key == name })
	if i < 0 {
		t.Fatalf("%s: no key %s in %+v", sub.Name, name, sub.Keys)
	}
	return sub.Keys[i]
}

// Each key says who set it: not who changed another key of the same setting.
func TestTheLimitsSayDefaultsAndWhoSetEachKey(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	admin := e.access("owner", "boss")
	other := e.access("guest", "boss")
	set := e.changed(admin, changeBody("task:observe", "", 0, `{"budget":9}`))
	set = e.changed(other, changeBody("task:observe", "", set.Revision, `{"budget":9,"tier":"cheap"}`))

	status, got := e.limits(e.access("guest", "hand"))
	if status != http.StatusOK || got.MayChange || got.BackupCommand != nil {
		t.Fatalf("operator: %d %+v", status, got)
	}
	if _, got := e.limits(admin); !got.MayChange {
		t.Error("an admin may not change")
	}
	i := slices.IndexFunc(got.Tasks, func(s protocol.ReadLimitSubject) bool { return s.Name == "task:observe" })
	if i < 0 || len(got.Tasks) != len(config.TaskKinds()) {
		t.Fatalf("%d tasks", len(got.Tasks))
	}
	observe := got.Tasks[i]
	if observe.Revision != set.Revision {
		t.Errorf("revision %d, want %d", observe.Revision, set.Revision)
	}
	if k := limitKey(t, observe, "budget"); k.By != "owner" || k.At == nil || k.Default != "3" {
		t.Errorf("budget: %+v", k)
	}
	if k := limitKey(t, observe, "tier"); k.By != "guest" || k.Default != flow.DefaultStrongTier {
		t.Errorf("tier: %+v", k)
	}
	if k := limitKey(t, observe, "run_cost_usd"); k.By != "" || k.At != nil || k.Default != "5" {
		t.Errorf("run_cost_usd: %+v", k)
	}
	if got.Backup.Name != "backup" || got.Backup.Revision != 0 || string(got.Backup.Value) != "null" {
		t.Errorf("backup: %+v", got.Backup)
	}
}

func TestTheLimitsNeedARole(t *testing.T) {
	t.Parallel()
	e := settingsEnv(t)
	if status, _ := e.limits(e.access("guest")); status != http.StatusForbidden {
		t.Errorf("without a role: %d", status)
	}
}

func TestTheLimitFieldsOfAPolicyFollowItsFlow(t *testing.T) {
	t.Parallel()
	file := fileWithPolicy(t, "flows: {standard: {flow: default}, old: {flow: draft, version: 1}}\nroutes: [{policy: standard}]\n")
	stored, err := file.WithStored(config.Stored{Limits: map[string]protocol.FlowLimits{
		"old": {RepeatReview: new("changes")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.PolicyNames(); !slices.Equal(got, []string{"old", "standard"}) {
		t.Fatalf("%q", got)
	}
	name, keys := stored.FlowLimitFields("standard")
	sub := protocol.ReadLimitSubject{Name: "standard", Keys: keys}
	if name != "default" || limitKey(t, sub, "budget").Default != "5" || limitKey(t, sub, "roles.review.tier").Default != flow.DefaultStrongTier ||
		limitKey(t, sub, "roles.implement.tier").Default != flow.DefaultTier || limitKey(t, sub, "repeat_review").Unused {
		t.Errorf("%s %+v", name, keys)
	}
	// The draft flow knows no such review: the stored key is named as without effect.
	_, keys = stored.FlowLimitFields("old")
	if k := limitKey(t, protocol.ReadLimitSubject{Keys: keys}, "repeat_review"); !k.Unused {
		t.Errorf("%+v", k)
	}
}

func fileWithPolicy(t *testing.T, text string) *config.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	return file
}
