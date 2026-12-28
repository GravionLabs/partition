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

// noToolsHarnesses returns the harnesses with which a worker says it runs a
// session without tools.
func noToolsHarnesses(registered []byte) ([]string, error) {
	harnesses, err := registeredHarnesses(registered)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, h := range harnesses {
		if h.NoTools {
			names = append(names, h.Harness)
		}
	}
	return names, nil
}

// runnableHarnesses returns both: those usable now and those for a session
// without tools.
func runnableHarnesses(registered []byte, accounts []protocol.Account) (usable, noTools []string, err error) {
	if usable, err = usableHarnesses(registered, accounts); err != nil {
		return nil, nil, err
	}
	noTools, err = noToolsHarnesses(registered)
	return usable, noTools, err
}

func registeredHarnesses(registered []byte) ([]protocol.Harness, error) {
	var harnesses []protocol.Harness
	if err := json.Unmarshal(registered, &harnesses); err != nil {
		return nil, fmt.Errorf("store: harnesses of a worker: %w", err)
	}
	return harnesses, nil
}

// harnessRegistered holds when a worker with the registered harnesses has that
// of the job j and, for a session without tools, says that it runs one with it.
func harnessRegistered(harnesses string) string {
	return `EXISTS (SELECT 1 FROM jsonb_array_elements(` + harnesses + `) h
		WHERE h->>'harness' = j.args->'session'->>'harness'
			AND (j.args->'session'->'no_tools' IS NULL OR (h->>'no_tools')::boolean))`
}
