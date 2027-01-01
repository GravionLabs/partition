package config

import (
	"errors"
	"fmt"
	"maps"
	"math"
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

// CheckWorkerValues checks the settings of one worker or the defaults of all.
// A path, a command and an argument have no key among them.
func CheckWorkerValues(v protocol.WorkerValues) error {
	if v.Slots != nil {
		if *v.Slots < 1 {
			return errors.New("slots must be at least 1")
		}
		if *v.Slots > math.MaxInt32 {
			return errors.New("slots is too large")
		}
	}
	// lend may stand alone: the shares may be those of the defaults.
	if v.Shares != nil {
		if err := CheckShares(*v.Shares, v.Slots); err != nil {
			return err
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
	if after := v.RemoveKeptAfter; after != nil && *after != protocol.KeptOff {
		if parsed, err := time.ParseDuration(*after); err != nil || parsed <= 0 {
			return fmt.Errorf("remove_kept_after: %q is not a positive duration such as 168h, or off", *after)
		}
	}
	return checkTiers(v.Tiers)
}

// The bounds of the names in the settings of tiers.
const (
	MaxTierNameLength = 64
	MaxModelLength    = 200
)

// modelToken is one plain word: it has no space, and no dash in front that a
// harness would read as an option.
var modelToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]*$`)

// CheckModel reports whether name can be the model of a tier in the settings.
func CheckModel(name string) bool {
	return len(name) <= MaxModelLength && modelToken.MatchString(name)
}

// harnessEfforts are the efforts each registered kind of harness knows, the
// lowest first.
var harnessEfforts = map[string][]string{"claude": {"low", "medium", "high", "xhigh", "max"}}

// HarnessEfforts returns the efforts the harness knows; none for one that is not
// registered.
func HarnessEfforts(harness string) []string { return slices.Clone(harnessEfforts[harness]) }

// CheckName checks the name of a harness, a tier, a model or an effort: not
// empty, without control characters and at most limit characters.
func CheckName(name string, limit int) bool {
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= limit &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

// checkTiers checks the model and effort of the tiers.
func checkTiers(tiers map[string]map[string]protocol.TierValues) error {
	for _, harness := range slices.Sorted(maps.Keys(tiers)) {
		if !CheckName(harness, MaxTierNameLength) || len(tiers[harness]) == 0 {
			return fmt.Errorf("tiers: harness %q needs a name and at least one tier", harness)
		}
		efforts := harnessEfforts[harness]
		if efforts == nil {
			known := strings.Join(slices.Sorted(maps.Keys(harnessEfforts)), ", ")
			return fmt.Errorf("tiers: %q is not a registered harness, known: %s", harness, known)
		}
		for _, tier := range slices.Sorted(maps.Keys(tiers[harness])) {
			v := tiers[harness][tier]
			if !CheckName(tier, MaxTierNameLength) || v == (protocol.TierValues{}) {
				return fmt.Errorf("tiers: tier %q of %s needs a name and a model or an effort", tier, harness)
			}
			if v.Model != "" && !CheckModel(v.Model) {
				return fmt.Errorf("tiers: tier %q of %s: the model %q is not one plain name such as opus: letters, digits and . _ : / @ [ ] -, at most %d", tier, harness, v.Model, MaxModelLength)
			}
			if v.Effort != "" && !slices.Contains(efforts, v.Effort) {
				return fmt.Errorf("tiers: tier %q of %s: the harness does not know the effort %q, known: %s", tier, harness, v.Effort, strings.Join(efforts, ", "))
			}
		}
	}
	return nil
}
