package worker

import (
	"context"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestTheWorkerSendsItsVersionWhenItRegisters(t *testing.T) {
	for name, tt := range map[string]struct{ version, sent string }{
		"a release":          {"0.3.0", `"version":"0.3.0"`},
		"none":               {"", ""},
		"one not to be sent": {strings.Repeat("1", protocol.MaxVersionLength+1), ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.worker.version = tt.version
			if err := f.worker.register(context.Background()); err != nil {
				t.Fatal(err)
			}
			body := f.dispatcher.bodies[0]
			if tt.sent == "" && strings.Contains(body, "version\":\"") {
				t.Errorf("sent %s", body)
			}
			if !strings.Contains(body, tt.sent) {
				t.Errorf("sent %s, want %s", body, tt.sent)
			}
		})
	}
}
