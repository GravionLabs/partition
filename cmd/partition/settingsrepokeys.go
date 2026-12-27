package main

// Keys of partition settings repo that need more than a flag of the standard
// library and an assignment.

import (
	"errors"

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
