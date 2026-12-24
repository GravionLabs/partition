package dispatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/worker"
)

// A worker of this release takes the settings of the store and says what it
// applies.
func TestAWorkerFollowsTheSettingsOfTheStore(t *testing.T) {
	e := newEnv(t, Options{})
	token := e.token("owner", "box", repo)
	e.setting(store.SettingScope{}, protocol.SettingWorkerDefaults, `{"slots":3}`)
	e.setting(store.SettingScope{User: "owner", Worker: "box"}, protocol.SettingWorker, `{"repositories":"clones/{owner}/{repo}"}`)
	read, err := e.store.CreateReadToken(e.ctx, "owner", false)
	if err != nil {
		t.Fatal(err)
	}
	tls := httptest.NewTLSServer(e.server.Handler())
	t.Cleanup(tls.Close)
	sum := sha256.Sum256(tls.Certificate().Raw)
	dir := t.TempDir()
	path := filepath.Join(dir, "worker.yaml")
	content := fmt.Sprintf("name: box\nslots: 1\nrepositories: %s/{owner}/{repo}\ndispatcher_fingerprint: sha256:%s\nharnesses: [{harness: claude, accounts: [personal]}]\n",
		dir, hex.EncodeToString(sum[:]))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := worker.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	w, err := worker.New(worker.Options{Dispatcher: tls.URL, Token: token, Config: config})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, nil) }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()

	applies := func(slots int) protocol.ReadWorker {
		t.Helper()
		var last []protocol.ReadWorker
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			last = e.state(read).Workers
			if len(last) == 1 && last[0].SettingsCurrent != nil && *last[0].SettingsCurrent && last[0].Slots == slots {
				return last[0]
			}
		}
		t.Fatalf("the worker does not apply %d slots: %+v", slots, last)
		return protocol.ReadWorker{}
	}
	// Its worker.yaml sets no root, so the path is refused.
	if got := applies(3); len(got.RefusedSettings) != 1 || got.RefusedSettings[0].Key != "repositories" {
		t.Errorf("%+v", got)
	}
	// The next pull brings a change.
	e.setting(store.SettingScope{User: "owner", Worker: "box"}, protocol.SettingWorker, `{"slots":2}`)
	if got := applies(2); len(got.RefusedSettings) != 0 {
		t.Errorf("%+v", got)
	}
}
