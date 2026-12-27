package main

import (
	"fmt"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// heldRefusal says that config import wrote nothing because the store holds
// some of the moved settings of the file. It names only the keys of those: the
// others are not in the store, and without their import they would be lost.
func heldRefusal(path string, file *config.File, held *store.HeldError, moved int) error {
	var keys []string
	for _, set := range held.Settings {
		keys = append(keys, heldKeys(file, set)...)
	}
	rest := ""
	if len(held.Settings) < moved {
		rest = "; then run the import again for the other settings, which are not in the store yet"
	}
	return fmt.Errorf("nothing is imported: the store holds %s already, and its values count: compare them with `%s`, "+
		"set in the store what you want to keep of the file, and delete only these keys from %s: %s%s",
		strings.Join(held.Names, ", "), settingsShowUsage, path, strings.Join(keys, ", "), rest)
}

// heldKeys are the keys of the file a moved setting comes from. Of a list it is
// the entry, since the others of the list may not be in the store.
func heldKeys(file *config.File, set store.Setting) []string {
	switch {
	case set.Scope.Repo != "":
		return []string{"the entry of " + set.Scope.Repo + " in repos"}
	case set.Scope.Worker != "":
		return []string{"the entry of " + set.Scope.User + "/" + set.Scope.Worker + " in workers"}
	}
	switch set.Name {
	case store.SettingCostLimit:
		return []string{"daily_cost_limit"}
	case dispatcher.SettingAcceptLabel:
		return []string{"github.accept_label"}
	case dispatcher.SettingSkipLabels:
		return []string{"github.skip_labels"}
	}
	section := set.Name // backup
	if policy, ok := protocol.FlowSettingPolicy(set.Name); ok {
		section = "flows." + policy
	} else if kind, ok := protocol.TaskSettingKind(set.Name); ok {
		section = "tasks." + kind
	}
	var keys []string
	for _, key := range file.MovedKeys() {
		if strings.HasPrefix(key, section+".") && !ofLongerPolicy(file, section, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// ofLongerPolicy says whether the key is of a policy whose name goes on after
// that of the section, as a.b does after a.
func ofLongerPolicy(file *config.File, section, key string) bool {
	for policy := range file.Flows {
		other := "flows." + policy + "."
		if strings.HasPrefix(other, section+".") && other != section+"." && strings.HasPrefix(key, other) {
			return true
		}
	}
	return false
}
