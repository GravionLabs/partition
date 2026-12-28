package config

import (
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"
)

// removedKeys names the keys of data that partition no longer has
// (docs/updating.md, "Removed keys"), also those without a value.
func removedKeys(data []byte) []string {
	var old struct {
		Repos []struct {
			Release map[string]any `yaml:"release"`
		} `yaml:"repos"`
		Repositories map[string]map[string]any `yaml:"repositories"`
		Tasks        map[string]any            `yaml:"tasks"`
		Web          map[string]any            `yaml:"web"`
	}
	// The error is left to the decoder: what has another shape is refused there,
	// and what could be read is still looked at here.
	_ = yaml.Unmarshal(data, &old)
	var keys []string
	for i, r := range old.Repos {
		if _, ok := r.Release["faults"]; ok {
			keys = append(keys, fmt.Sprintf("repos[%d].release.faults", i))
		}
	}
	// Under repositories the section release held nothing but faults.
	for _, name := range slices.Sorted(maps.Keys(old.Repositories)) {
		release, ok := old.Repositories[name]["release"]
		if !ok {
			continue
		}
		key := "repositories." + name + ".release"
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
