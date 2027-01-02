package dispatcher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/fake"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// A change of a limit holds without a restart for items accepted after it, and
// an item in work keeps the policy of its acceptance.
func TestAChangedLimitHoldsForItemsAcceptedAfterIt(t *testing.T) {
	t.Parallel()
	e := newEnv(t, Options{})
	e.token("owner", "mac", repo)
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	stored, err := NewStoredRepositories(e.ctx, e.store, file, nil)
	if err != nil {
		t.Fatal(err)
	}
	reactor, err := NewReactor(ReactorOptions{Store: e.store, Now: e.clock.Now,
		Repositories: func() ReactorRepositories { return stored.Current() }}, RoutineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error {
		r.Base, r.User, r.Off = "main", "owner", false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	limit := func(value string) {
		t.Helper()
		if _, err := e.store.SetSetting(e.ctx, store.SettingScope{}, "flow:standard", []byte(value), "owner", nil); err != nil {
			t.Fatal(err)
		}
	}
	accept := func(number int) flow.Policy {
		t.Helper()
		if err := fake.NewTracker(e.store).Accept(e.ctx, store.ItemRef{Repo: repo, Number: number}); err != nil {
			t.Fatal(err)
		}
		if err := reactor.ProcessAll(e.ctx); err != nil {
			t.Fatal(err)
		}
		return policyOf(e, number)
	}
	def := flow.DefaultPolicy("", "").Budget

	if p := accept(7); p.Budget != def {
		t.Fatalf("budget %d, want the default %d", p.Budget, def)
	}
	limit(`{"budget":9}`)
	if p := accept(8); p.Budget != 9 {
		t.Errorf("budget %d, want 9", p.Budget)
	}
	limit(`null`)
	if p := accept(9); p.Budget != def {
		t.Errorf("budget %d, want the default %d", p.Budget, def)
	}
	if p7, p8 := policyOf(e, 7), policyOf(e, 8); p7.Budget != def || p8.Budget != 9 {
		t.Errorf("items in work have budgets %d and %d", p7.Budget, p8.Budget)
	}
}
