//go:build !linux

package worker

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const psTimeout = 30 * time.Second

// listProcesses reads every process of the machine with ps and lsof, as macOS
// has no /proc.
func listProcesses() ([]process, error) {
	ctx := context.Background()
	plain, err := tool(ctx, psTimeout, "", "ps", "-A", "-ww", "-o", "pid=,ppid=,state=,command=")
	if err != nil {
		return nil, err
	}
	withEnv, err := tool(ctx, psTimeout, "", "ps", "-A", "-E", "-ww", "-o", "pid=,ppid=,state=,command=")
	if err != nil {
		return nil, err
	}
	// lsof fails when it cannot read some process; what it printed counts.
	// Without the directories nothing is reported, and marks still work.
	cwds := map[int]string{}
	if out, err := tool(ctx, psTimeout, "", "sh", "-c", "lsof -a -d cwd -Fpn 2>/dev/null || true"); err == nil {
		cwds = parseCwds(out)
	}
	return parsePS(plain, withEnv, cwds), nil
}

func readProcess(pid int) (process, bool) {
	ctx := context.Background()
	id := strconv.Itoa(pid)
	plain, err := tool(ctx, psTimeout, "", "ps", fmt.Sprintf("-p%s", id), "-ww", "-o", "pid=,ppid=,state=,command=")
	if err != nil {
		return process{}, false
	}
	withEnv, err := tool(ctx, psTimeout, "", "ps", fmt.Sprintf("-p%s", id), "-E", "-ww", "-o", "pid=,ppid=,state=,command=")
	if err != nil {
		return process{}, false
	}
	all := parsePS(plain, strings.TrimSpace(withEnv), nil)
	if len(all) != 1 {
		return process{}, false
	}
	return all[0], true
}
