package flow

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/protocol"
)

// reported asks for the issues of the faults a repair session reported that are
// not of its change. It holds in every version: a result from before the field
// has none and decides as before.
func (d *decider) reported(raw json.RawMessage) []Action {
	faults := readFaults(raw, d.item.Repo)
	if d.st.Repair == nil || len(faults) == 0 {
		return nil
	}
	a := Action{Kind: ActionFileFaults, Faults: faults}
	if d.st.Repair.Cause == causeBase {
		a.Name = ClaimBase
	}
	return []Action{a}
}

// readFaults reads the faults of a result. The protocol refuses no result for
// them, so an entry that cannot be read or says nothing is left out.
func readFaults(raw json.RawMessage, repo string) []protocol.RepairFault {
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	var out []protocol.RepairFault
	for _, entry := range entries {
		var values struct {
			Title any `json:"title"`
			Check any `json:"check"`
			Run   any `json:"run"`
			Error any `json:"error"`
			Issue any `json:"issue"`
		}
		if json.Unmarshal(entry, &values) != nil {
			continue
		}
		f := protocol.RepairFault{
			Title: textOf(values.Title), Check: textOf(values.Check), Run: textOf(values.Run), Error: textOf(values.Error),
		}
		for _, other := range []string{f.Check, f.Error} {
			if f.Title == "" {
				f.Title = other
			}
		}
		if f.Title == "" {
			continue
		}
		if number, ok := NamedIssue(values.Issue, repo); ok {
			f.Issue = number
		}
		out = append(out, f)
	}
	return out
}

// textOf is a text of a session, or the number it wrote in place of one, such
// as the id of a run.
func textOf(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// NamedIssue reads "#12", "owner/repo#12" or 12 as an issue of repo.
func NamedIssue(value any, repo string) (int, bool) {
	var number int
	switch v := value.(type) {
	case float64:
		if v != float64(int32(v)) {
			return 0, false
		}
		number = int(v)
	case string:
		of, digits, found := strings.Cut(strings.TrimSpace(v), "#")
		if !found {
			of, digits = "", of
		}
		if of != "" && !strings.EqualFold(of, repo) {
			return 0, false
		}
		n, err := strconv.ParseInt(digits, 10, 32)
		if err != nil {
			return 0, false
		}
		number = int(n)
	}
	return number, number > 0
}
