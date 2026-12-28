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
var removedRepoKeys = []string{"code_scanning", "secret_scanning"}

// DropRemovedKeys returns a stored repository without the removed keys, so that
// what is handed out can be sent back. A value without one, and one that is no
// object, is returned as it is.
func DropRemovedKeys(value json.RawMessage) json.RawMessage {
	var repo map[string]json.RawMessage
	if json.Unmarshal(value, &repo) != nil {
		return value
	}
	held := len(repo)
	for _, key := range removedRepoKeys {
		delete(repo, key)
	}
	if len(repo) == held {
		return value
	}
	out, err := json.Marshal(repo)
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
		Tasks        map[string]any            `yaml:"tasks"`
		Web          map[string]any            `yaml:"web"`
	}
	// The error is left to the decoder: what has another shape is refused there,
	// and what could be read is still looked at here.
	_ = yaml.Unmarshal(data, &old)
	var keys []string
	for i, r := range old.Repos {
		at := fmt.Sprintf("repos[%d]", i)
		keys = append(keys, removedOfRepo(at, r)...)
		if release, _ := r["release"].(map[string]any); release != nil {
			if _, ok := release["faults"]; ok {
				keys = append(keys, at+".release.faults")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(old.Repositories)) {
		at := "repositories." + name
		keys = append(keys, removedOfRepo(at, old.Repositories[name])...)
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
	if _, ok := old.Tasks["answer"]; ok {
		keys = append(keys, "tasks.answer")
	}
	if _, ok := old.Web["cli_client_id"]; ok {
		keys = append(keys, "web.cli_client_id")
	}
	return keys
}

// removedOfRepo names the removed keys of the repository at.
func removedOfRepo(at string, repo map[string]any) []string {
	var keys []string
	for _, key := range removedRepoKeys {
		if _, ok := repo[key]; ok {
			keys = append(keys, at+"."+key)
		}
	}
	return keys
}
