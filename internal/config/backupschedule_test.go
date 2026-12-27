package config

import (
	"github.com/GravionLabs/partition/internal/protocol"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/flow"
)

func TestBackupAtAndTimeZone(t *testing.T) {
	const valid = "flows: {standard: {flow: default}}\nroutes: [{policy: standard}]\n"
	for name, tc := range map[string]struct{ section, at, want string }{
		"without at":         {"backup: {command: x}\n", "", ""},
		"a zone alone":       {"backup: {command: x, time_zone: Europe/Berlin}\n", "", ""},
		"at and zone":        {"backup: {command: x, at: '03:00', time_zone: Europe/Berlin}\n", "03:00", ""},
		"unquoted":           {"backup: {command: x, at: 03:00, time_zone: UTC}\n", "03:00", ""},
		"no time":            {"backup: {command: x, at: '25:00', time_zone: UTC}\n", "", "backup.at"},
		"no zone":            {"backup: {command: x, at: '03:00'}\n", "", "backup.time_zone: is required"},
		"local":              {"backup: {command: x, at: '03:00', time_zone: Local}\n", "", "not Local"},
		"local without at":   {"backup: {command: x, time_zone: Local}\n", "", "not Local"},
		"an unknown zone":    {"backup: {command: x, at: '03:00', time_zone: Mars/Base}\n", "", "backup.time_zone"},
		"at without command": {"backup: {at: '03:00', time_zone: UTC}\n", "", "backup.command"},
	} {
		path := filepath.Join(t.TempDir(), "partition.yaml")
		if err := os.WriteFile(path, []byte(valid+tc.section), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := LoadMoved(path, flow.Builtin())
		switch {
		case tc.want != "":
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: %v", name, err)
			}
		case err != nil:
			t.Errorf("%s: %v", name, err)
		case f.Backup.At != tc.at:
			t.Errorf("%s: at %q", name, f.Backup.At)
		}
	}
}

func TestBackupLastDue(t *testing.T) {
	b := protocol.BackupTimes{At: "02:30", TimeZone: "Europe/Berlin"}
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for name, tc := range map[string]struct{ now, want string }{
		"after it today":  {"2030-01-02T10:00:00Z", "2030-01-02T01:30:00Z"},
		"at it":           {"2030-01-02T01:30:00Z", "2030-01-02T01:30:00Z"},
		"before it today": {"2030-01-02T01:29:00Z", "2030-01-01T01:30:00Z"},
		// 2030-03-31 skips from 02:00 to 03:00.
		"the skipped hour": {"2030-03-31T12:00:00Z", "2030-03-31T01:30:00Z"},
	} {
		if got := LastBackupDue(b, at(tc.now)); !got.Equal(at(tc.want)) {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
