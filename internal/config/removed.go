package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"go.yaml.in/yaml/v3"
)

// removedKeys are the keys of a repository that partition no longer has. A
// stored setting with one of them is read without it; a file with one is
// refused.
var removedKeys = []string{"code_scanning", "secret_scanning"}

// DropRemovedKeys returns a stored repository without the removed keys, so that
// what is handed out can be sent back. A value without one, and one that is no
// object, is returned as it is.
func DropRemovedKeys(value json.RawMessage) json.RawMessage {
	var repo map[string]json.RawMessage
	if json.Unmarshal(value, &repo) != nil {
		return value
	}
	held := len(repo)
	for _, key := range removedKeys {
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

// checkRemovedKeys refuses a file that names a removed key, with a message that
// says where to read about it. What it cannot read is left to the decoder of the
// file, which says what is wrong.
func checkRemovedKeys(data []byte) error {
	var doc struct {
		Repos   []map[string]yaml.Node          `yaml:"repos"`
		PerRepo map[string]map[string]yaml.Node `yaml:"repositories"`
	}
	if yaml.Unmarshal(data, &doc) != nil {
		return nil
	}
	check := func(at string, repo map[string]yaml.Node) error {
		for _, key := range removedKeys {
			if _, ok := repo[key]; ok {
				return fmt.Errorf("%s.%s: partition no longer has this key; delete it (docs/updating.md)", at, key)
			}
		}
		return nil
	}
	for i, repo := range doc.Repos {
		if err := check(fmt.Sprintf("repos[%d]", i), repo); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(doc.PerRepo)) {
		if err := check("repositories."+name, doc.PerRepo[name]); err != nil {
			return err
		}
	}
	return nil
}
