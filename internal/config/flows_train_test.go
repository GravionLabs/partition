package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

func loadPolicy(t *testing.T, keys string) (flow.Policy, bool, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "partition.yaml")
	text := "flows:\n  default: {flow: default" + keys + "}\nroutes:\n  - policy: default\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path, flow.Builtin())
	if err != nil {
		return flow.Policy{}, false, err
	}
	return f.policies["default"].policy, f.MergesByTrain("o/r"), nil
}

func TestThePolicyOfAMergeTrain(t *testing.T) {
	without, trains, err := loadPolicy(t, "")
	if err != nil || trains || without.Merge != "" {
		t.Fatalf("%+v %v %v", without, trains, err)
	}
	// With direct nothing changes.
	direct, trains, err := loadPolicy(t, ", merge: direct")
	if err != nil || trains || !reflect.DeepEqual(direct, without) {
		t.Fatalf("direct: %+v %v %v", direct, trains, err)
	}
	p, trains, err := loadPolicy(t, ", merge: train")
	if err != nil || !trains || p.TrainSize != 3 || p.TrainWaitMinutes != 10 {
		t.Fatalf("train: %+v %v %v", p, trains, err)
	}
	p, _, err = loadPolicy(t, ", merge: train, train_size: 5, train_wait_minutes: 2")
	if err != nil || p.TrainSize != 5 || p.TrainWaitMinutes != 2 {
		t.Fatalf("own figures: %+v %v", p, err)
	}
	for keys, want := range map[string]string{
		", merge: queue":                             "merge:",
		", train_size: 2":                            "only with merge: train",
		", merge: direct, train_wait_minutes: 2":     "only with merge: train",
		", merge: train, train_size: 0":              "train_size",
		", merge: train, train_wait_minutes: 100000": "train_wait_minutes",
	} {
		if _, _, err := loadPolicy(t, keys); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", keys, err, want)
		}
	}
}
