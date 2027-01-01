package main

// Keys of partition settings repo that need more than a flag of the standard
// library and an assignment.

import (
	"errors"
	"flag"

	"github.com/GravionLabs/partition/internal/config"
)

// onOff is the value of a flag that is on or off.
type onOff struct{ on bool }

func (f *onOff) String() string {
	if f != nil && f.on {
		return "on"
	}
	return "off"
}

// Set reads on or off.
func (f *onOff) Set(value string) error {
	if value != "on" && value != "off" {
		return errors.New("is on or off")
	}
	f.on = value == "on"
	return nil
}

// inheritKeys takes the named keys of r from the instance or the default again.
func inheritKeys(r *config.Repo, keys []string) {
	for _, key := range keys {
		switch key {
		case "accept-label":
			r.AcceptLabel = nil
		case "skip-labels":
			r.SkipLabels = nil
		case "breakdown-label":
			r.BreakdownLabel = nil
		case "accepted-label":
			r.AcceptedLabel = nil
		case "plan-label":
			r.PlanLabel = nil
		case "refine-label":
			r.RefineLabel = nil
		case "refine-limit":
			r.RefineLimit = nil
		case "review-proposals-limit":
			r.ReviewProposalsLimit = nil
		case "open-items-limit":
			r.OpenItemsLimit = nil
		case "refine-at":
			r.RefineAt = nil
		}
	}
}

// inheritable are the keys that --inherit takes.
var inheritable = []string{"accept-label", "skip-labels", "accepted-label", "plan-label", "breakdown-label", "refine-label", "refine-limit",
	"refine-at", "review-proposals-limit", "open-items-limit"}

// planningFlags are the keys of the labels that ask for a plan or a breakdown
// or accept an issue.
type planningFlags struct {
	plan, breakdown           *bool
	planLabel, breakdownLabel *string
	byLabel                   *bool
	acceptedLabel             *string
}

func planningFlagsOf(flags *flag.FlagSet) planningFlags {
	return planningFlags{
		breakdown:      flags.Bool("breakdown-issues", false, "write the issues of a done breakdown as proposed sub-issues"),
		breakdownLabel: flags.String("breakdown-label", "", "the label that starts the breakdown of a Feature"),
		plan:           flags.Bool("plan-issues", false, "the plan label starts a planning session"),
		planLabel:      flags.String("plan-label", "", "the plan label"),
		byLabel:        flags.Bool("accept-by-label", true, "a person accepts an issue by setting the accepted label"),
		acceptedLabel:  flags.String("accepted-label", "", "the accepted label"),
	}
}

// set puts the keys that were given into r.
func (f planningFlags) set(r *config.Repo, given map[string]bool) {
	if given["breakdown-issues"] {
		r.BreakdownIssues = *f.breakdown
	}
	if given["breakdown-label"] {
		r.BreakdownLabel = f.breakdownLabel
	}
	if given["plan-issues"] {
		r.PlanIssues = *f.plan
	}
	if given["plan-label"] {
		r.PlanLabel = f.planLabel
	}
	if given["accept-by-label"] {
		r.AcceptByLabel = f.byLabel
	}
	if given["accepted-label"] {
		r.AcceptedLabel = f.acceptedLabel
	}
}
