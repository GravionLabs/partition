package main

import (
	"context"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
)

func TestSettingsTargetsRefuseWhatMakesNoSense(t *testing.T) {
	for _, args := range [][]string{
		{"settings", "targets", "--by", "a"}, {"settings", "targets", "--clear"},
		{"settings", "targets", "handover-rate", "5%"}, {"settings", "targets", "handover-rate", "--by", "a"},
		{"settings", "targets", "throughput", "5", "--by", "a"},
		{"settings", "targets", "handover-rate", "5%", "--clear", "--by", "a"},
	} {
		ran(t, 2, args, "usage")
	}
	for _, c := range [][3]string{
		{"handover-rate", "101%", "from 0 % to 100 %"}, {"release-success-rate", "95", "from 0 % to 100 %"},
		{"handover-rate", "x", "not a share"}, {"lead-p85", "0s", "positive"}, {"lead-p85", "5", "not a time"},
		{"conflicts-per-item", "x", "not a number"}, {"conflicts-per-item", "NaN", "0 or more"},
	} {
		ran(t, 2, []string{"settings", "targets", c[0], c[1], "--by", "a"}, c[2])
	}
}

func TestSettingsTargetsSetClearAndShow(t *testing.T) {
	s := database(t)
	ran(t, 0, []string{"settings", "targets"}, "lead-p85: no target", "release-success-rate: no target")
	ran(t, 0, []string{"settings", "targets", "handover-rate", "--clear", "--by", "alice"}, "has no target")
	ran(t, 0, []string{"settings", "show"}, "holds no setting")
	ran(t, 1, []string{"settings", "targets", "lead-p85", "36h", "--by", "nobody"}, "nobody")

	ran(t, 0, []string{"settings", "targets", "lead-p85", "36h", "--by", "alice"}, "at most 36h0m0s")
	ran(t, 0, []string{"settings", "targets", "handover-rate", "29%", "--by", "alice"}, "at most 29%")
	ran(t, 0, []string{"settings", "targets", "conflicts-per-item", "0.1", "--by", "alice"}, "at most 0.1")
	ran(t, 0, []string{"settings", "targets", "release-success-rate", "0.95", "--by", "alice"}, "at least 95%")
	ran(t, 0, []string{"settings", "targets", "handover-rate", "0.29", "--by", "alice"}, "is that already")

	got, err := s.Targets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if *got.LeadP85Seconds != 129600 || *got.HandoverRate != 0.29 || *got.ConflictsPerItem != 0.1 ||
		*got.ReleaseSuccessRate != 0.95 {
		t.Fatalf("targets %v %v %v %v", *got.LeadP85Seconds, *got.HandoverRate, *got.ConflictsPerItem, *got.ReleaseSuccessRate)
	}
	ran(t, 0, []string{"settings", "targets"}, "handover-rate: at most 29%, changed by alice at ")
	ran(t, 0, []string{"settings", "show"}, store.SettingTargetHandoverRate+": 0.29, changed by alice")

	ran(t, 0, []string{"settings", "targets", "handover-rate", "--clear", "--by", "alice"}, "Removed")
	ran(t, 0, []string{"settings", "targets", "handover-rate", "--clear", "--by", "alice"}, "has no target")
	ran(t, 0, []string{"settings", "targets"}, "handover-rate: no target, changed by alice")
	if got, err = s.Targets(context.Background()); err != nil || got.HandoverRate != nil {
		t.Fatalf("after clearing: %+v, %v", got, err)
	}
}
