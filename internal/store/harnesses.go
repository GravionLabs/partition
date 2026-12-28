// Which harnesses of a registration can run a job. The claim, the reason of a
// waiting job and the notice of a silent worker share these rules.

package store

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/GravionLabs/partition/internal/protocol"
)

// usableHarnesses returns the harnesses of a worker that list no account or
// at least one account not reported at its limit.
func usableHarnesses(registered []byte, accounts []protocol.Account) ([]string, error) {
	harnesses, err := registeredHarnesses(registered)
	if err != nil {
		return nil, err
	}
	type account struct{ harness, name string }
	atLimit := map[account]bool{}
	for _, a := range accounts {
		if a.AtLimit {
			atLimit[account{a.Harness, a.Account}] = true
		}
	}
	usable := []string{}
	for _, h := range harnesses {
		ok := len(h.Accounts) == 0
		for _, a := range h.Accounts {
			if !atLimit[account{h.Harness, a}] {
				ok = true
			}
		}
		if ok && !slices.Contains(usable, h.Harness) {
			usable = append(usable, h.Harness)
		}
	}
	return usable, nil
}

func registeredHarnesses(registered []byte) ([]protocol.Harness, error) {
	var harnesses []protocol.Harness
	if err := json.Unmarshal(registered, &harnesses); err != nil {
		return nil, fmt.Errorf("store: harnesses of a worker: %w", err)
	}
	return harnesses, nil
}
