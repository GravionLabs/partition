package worker

// With a session app every pull request has that app as its author, so it names
// the user of partition its item belongs to (ADR 0015).

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// userLine names the user in the description of a pull request. The backticks
// keep GitHub from notifying a login of the same name.
func userLine(user string) string { return "Partition user: `" + user + "`" }

// nameUser adds the line of the user to the description of the pull request of
// result, when it lacks it. The session is told to write it; this holds also
// when it did not. A failure is logged and costs the session nothing.
func (w *Worker) nameUser(ctx context.Context, repo, user, temp string, result json.RawMessage, log *slog.Logger) {
	var pull struct {
		Number int `json:"number"`
	}
	if user == "" || json.Unmarshal(result, &pull) != nil || pull.Number < 1 {
		return
	}
	path := "repos/" + repo + "/pulls/" + strconv.Itoa(pull.Number)
	line := userLine(user)
	file := filepath.Join(temp, "body.md")
	var err error
	for range eventAttempts {
		var body string
		body, err = tool(ctx, gitTimeout, temp, w.repos.gh, "api", path, "--jq", `.body // ""`)
		if err == nil {
			if strings.Contains(body, line) {
				return
			}
			if err = os.WriteFile(file, []byte(strings.TrimSpace(body+"\n\n"+line)+"\n"), 0o600); err == nil {
				_, err = tool(ctx, gitTimeout, temp, w.repos.gh, "api", "--method", "PATCH", path, "-F", "body=@"+file, "--silent")
			}
		}
		if err == nil || ctx.Err() != nil {
			break
		}
		time.Sleep(w.timing.retry)
	}
	if err != nil {
		log.Warn("the pull request does not name the user of its item", "number", pull.Number, "error", err)
	}
}
