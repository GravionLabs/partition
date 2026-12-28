package config

import (
	"fmt"
	"maps"
	"slices"

	"github.com/GravionLabs/partition/internal/flow"
)

// PromptFile is a prompt of a role the configuration names by a file.
type PromptFile struct {
	// Key is that of the entry that names it, such as flows.standard.
	Key  string
	Text string
}

// RolePrompts are the prompts the configuration has for a role.
type RolePrompts struct {
	Files []PromptFile
	// Default says that the default of the running version is used too: by an
	// entry that names no file for the role, or because no entry has the role.
	Default bool
}

// PromptFiles gives the prompts of the roles of the flows of r.
func (f *File) PromptFiles(r *flow.Registry) map[string]RolePrompts {
	out := map[string]RolePrompts{}
	add := func(role, key, text string) {
		p := out[role]
		if text == "" {
			p.Default = true
		} else {
			p.Files = append(p.Files, PromptFile{Key: key, Text: text})
		}
		out[role] = p
	}
	for _, name := range slices.Sorted(maps.Keys(f.policies)) {
		entry := f.policies[name]
		version := entry.version
		if version == 0 {
			version = entry.latest
		}
		if fl, ok := r.Get(entry.flow, version); ok {
			for _, role := range fl.Roles() {
				add(role, "flows."+name+".roles."+role, entry.policy.Prompts[role])
			}
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(f.tasks)) {
		add(kind, "tasks."+kind, f.tasks[kind].Prompts[kind])
	}
	for _, role := range flow.PromptRoles(r) {
		if _, ok := out[role]; !ok {
			out[role] = RolePrompts{Default: true}
		}
	}
	return out
}

// PromptKeys says of each key prompt of flows and tasks that it still works and
// where the text is changed instead. It is a warning: the keys go with a later
// release.
func (f *File) PromptKeys() []string {
	var warnings []string
	warn := func(key, role string) {
		warnings = append(warnings, fmt.Sprintf("%s.prompt still works, and a later release no longer reads it: "+
			"store the text as the prompt %s in the web app, Settings, General, Prompts, and take the key out", key, role))
	}
	for _, name := range slices.Sorted(maps.Keys(f.Flows)) {
		roles := f.Flows[name].Roles
		for _, role := range slices.Sorted(maps.Keys(roles)) {
			if roles[role].Prompt != "" {
				warn("flows."+name+".roles."+role, role)
			}
		}
	}
	for _, kind := range slices.Sorted(maps.Keys(f.Tasks)) {
		if f.Tasks[kind].Prompt != "" {
			warn("tasks."+kind, kind)
		}
	}
	return warnings
}
