package flow

import (
	"encoding/json"

	"github.com/GravionLabs/partition/internal/protocol"
)

// implemented follows the result of an implement session: the pull request it
// names is reviewed. A session that answers that it cannot deliver hands the item
// over at once, also when the item has a pull request: another session would find
// the same. That takes nothing back.
func (d *decider) implemented(r sessionResult) Decision {
	if why, ok := blockedReason(r.Blocked); ok && !d.ignoresBlocked {
		return d.handover(CodeBlocked, "the implement session cannot deliver: "+why)
	}
	if r.Number <= 0 || r.HeadCommit == "" {
		return d.handover(CodeResultUnusable, "the implement session named no pull request")
	}
	d.st.Pull, d.st.Opened = r.Number, nil
	d.moveHead(r.HeadCommit)
	d.takeEarlyChecks()
	return d.review()
}

// blockedReason returns, as data, why a session cannot deliver, and whether the
// result says so.
func blockedReason(raw json.RawMessage) (string, bool) {
	var why string
	if json.Unmarshal(raw, &why) != nil || why == "" {
		return "", false
	}
	if text := dataLine(why, protocol.MaxBlockedReason); text != "" {
		return text, true
	}
	return "it gave no readable reason", true
}
