package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"
)

// removedRepoKeys are the keys of a repository that partition no longer has. A
// stored setting with one of them is read without it.
var removedRepoKeys = []string{"code_scanning", "secret_scanning", "red_base_revert", "red_base_revert_after"}

// removedFlowKeys are the keys of an entry of flows that partition no longer
// has. The setting of a policy held the last two.
var removedFlowKeys = []string{"gates", "steps", "pictures", "reproduction"}

// DropRemovedKeys returns a stored repository without the removed keys, so that
// what is handed out can be sent back. A value without one, and one that is no
// object, is returned as it is.
func DropRemovedKeys(value json.RawMessage) json.RawMessage {
	return withoutKeys(value, removedRepoKeys)
}

// DropRemovedLimits is DropRemovedKeys for the stored limits of a policy.
func DropRemovedLimits(value json.RawMessage) json.RawMessage {
	return withoutKeys(value, removedFlowKeys)
}

func withoutKeys(value json.RawMessage, keys []string) json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal(value, &object) != nil {
		return value
	}
	held := len(object)
	for _, key := range keys {
		delete(object, key)
	}
	if len(object) == held {
		return value
	}
	out, err := json.Marshal(object)
	if err != nil {
		return value
	}
	return out
}

// removedKeys names the keys of data that partition no longer has
// (docs/updating.md, "Removed keys"), also those without a value.
func removedKeys(data []byte) []string {
	var old struct {
		Repos        []map[string]any          `yaml:"repos"`
		Repositories map[string]map[string]any `yaml:"repositories"`
		Flows        map[string]map[string]any `yaml:"flows"`
		Tasks        map[string]any            `yaml:"tasks"`
		Web          map[string]any            `yaml:"web"`
	}
	// The error is left to the decoder: what has another shape is refused there,
	// and what could be read is still looked at here.
	_ = yaml.Unmarshal(data, &old)
	var keys []string
	for i, r := range old.Repos {
		at := fmt.Sprintf("repos[%d]", i)
		keys = append(keys, removedOf(at, r, removedRepoKeys)...)
		if release, _ := r["release"].(map[string]any); release != nil {
			if _, ok := release["faults"]; ok {
				keys = append(keys, at+".release.faults")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(old.Repositories)) {
		at := "repositories." + name
		keys = append(keys, removedOf(at, old.Repositories[name], removedRepoKeys)...)
		// Under repositories the section release held nothing but faults.
		release, ok := old.Repositories[name]["release"]
		if !ok {
			continue
		}
		key := at + ".release"
		if section, _ := release.(map[string]any); section != nil {
			if _, ok := section["faults"]; ok {
				key += ".faults"
			}
		}
		keys = append(keys, key)
	}
	for _, name := range slices.Sorted(maps.Keys(old.Flows)) {
		keys = append(keys, removedOf("flows."+name, old.Flows[name], removedFlowKeys)...)
	}
	if _, ok := old.Tasks["answer"]; ok {
		keys = append(keys, "tasks.answer")
	}
	if _, ok := old.Web["cli_client_id"]; ok {
		keys = append(keys, "web.cli_client_id")
	}
	return keys
}

// removedOf names the keys of removed that the entry at has.
func removedOf(at string, entry map[string]any, removed []string) []string {
	var keys []string
	for _, key := range removed {
		if _, ok := entry[key]; ok {
			keys = append(keys, at+"."+key)
		}
	}
	return keys
}
