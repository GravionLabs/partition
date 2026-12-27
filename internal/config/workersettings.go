package config

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/GravionLabs/partition/internal/protocol"
)

var shareRepository = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// CheckShares checks the shares of a worker, as worker.yaml has them. slots is
// what their sum must not be above; nil is not known.
func CheckShares(shares []protocol.Share, slots *int) error {
	seen := map[string]bool{}
	left := math.MaxInt32
	if slots != nil {
		left = *slots
	}
	for _, s := range shares {
		_, name, _ := strings.Cut(s.Repo, "/")
		if !shareRepository.MatchString(s.Repo) || name == "." || name == ".." {
			return fmt.Errorf("shares: repo %q is not owner/repo", s.Repo)
		}
		if seen[strings.ToLower(s.Repo)] {
			return fmt.Errorf("shares: repo %q is named twice", s.Repo)
		}
		seen[strings.ToLower(s.Repo)] = true
		if s.Slots < 1 {
			return fmt.Errorf("shares: the share of %s must be at least 1", s.Repo)
		}
		// Counting down cannot overflow as a sum could.
		if s.Slots > left {
			if slots == nil {
				return errors.New("shares: their sum is too large")
			}
			return fmt.Errorf("shares: their sum is above slots, %d", *slots)
		}
		left -= s.Slots
	}
	return nil
}

// CheckWorkerValues checks the settings of one worker, or with defaults those
// of all workers, as worker.yaml checks its keys. A path is relative and has no
// "..".
func CheckWorkerValues(v protocol.WorkerValues, defaults bool) error {
	if v.Slots != nil {
		if *v.Slots < 1 {
			return errors.New("slots must be at least 1")
		}
		if *v.Slots > math.MaxInt32 {
			return errors.New("slots is too large")
		}
	}
	if defaults && v.Shares != nil {
		return errors.New("shares are a setting of one worker, not a default")
	}
	// Defaults have no shares, so their lend is for the workers that have.
	if !defaults {
		if v.Lend != nil && (v.Shares == nil || len(*v.Shares) == 0) {
			return errors.New("lend needs shares")
		}
		if v.Shares != nil {
			if err := CheckShares(*v.Shares, v.Slots); err != nil {
				return err
			}
		}
	}
	for _, d := range []struct {
		key   string
		value *string
	}{{"time_limit", v.TimeLimit}, {"grace", v.Grace}} {
		if d.value == nil {
			continue
		}
		if parsed, err := time.ParseDuration(*d.value); err != nil || parsed <= 0 {
			return fmt.Errorf("%s: %q is not a positive duration such as 30s", d.key, *d.value)
		}
	}
	if p := v.Repositories; p != nil {
		if !relativePath(*p) || !strings.Contains(*p, "{owner}") || !strings.Contains(*p, "{repo}") {
			return errors.New("repositories must be a path relative to the root of the worker, without .., and name {owner} and {repo}")
		}
	}
	if p := v.WorktreeDir; p != nil && !relativePath(*p) {
		return errors.New("worktree_dir must be a relative path inside the clone, without ..")
	}
	return checkTiers(v.Tiers)
}

// The bounds of the names in the settings of tiers.
const (
	MaxTierNameLength = 64
	MaxModelLength    = 200
)

// CheckName checks the name of a harness, a tier, a model or an effort: not
// empty, without control characters and at most limit characters.
func CheckName(name string, limit int) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= limit &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

// checkTiers checks the model and effort of the tiers. Whether a worker takes
// them, it decides itself.
func checkTiers(tiers map[string]map[string]protocol.TierValues) error {
	for _, harness := range slices.Sorted(maps.Keys(tiers)) {
		if !CheckName(harness, MaxTierNameLength) || len(tiers[harness]) == 0 {
			return fmt.Errorf("tiers: harness %q needs a name and at least one tier", harness)
		}
		for _, tier := range slices.Sorted(maps.Keys(tiers[harness])) {
			v := tiers[harness][tier]
			if !CheckName(tier, MaxTierNameLength) || v == (protocol.TierValues{}) {
				return fmt.Errorf("tiers: tier %q of %s needs a name and a model or an effort", tier, harness)
			}
			if v.Model != "" && !CheckName(v.Model, MaxModelLength) || v.Effort != "" && !CheckName(v.Effort, MaxTierNameLength) {
				return fmt.Errorf("tiers: tier %q of %s: a model or effort is a short text without control characters", tier, harness)
			}
		}
	}
	return nil
}

// relativePath reports whether p is a path below the folder it is relative to
// that never goes up.
func relativePath(p string) bool {
	return filepath.IsLocal(p) && !strings.HasPrefix(p, "~") && !strings.ContainsFunc(p, unicode.IsControl) &&
		!slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..")
}
