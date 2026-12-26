package worker

import (
	"context"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// listTimeout bounds one listing of the processes.
	listTimeout = 5 * time.Second
	// maxListings bounds the search for processes started while it ran.
	maxListings = 10
)

// relative is one line of the listing of the processes.
type relative struct{ pid, parent, group int }

// killTree sends SIGKILL to the process group of root and to every process
// descended from root, with its group: a harness may start each command in a
// group of its own (Claude Code does), which the signal to its group alone
// leaves running. Each process found is stopped first, so it starts nothing
// more while the rest is looked for. A process whose parent ended before, in a
// group none of the others is in, is not found; its mark ends it (leftovers.go).
func killTree(root int) {
	pids, groups := map[int]bool{root: true}, map[int]bool{root: true}
	_ = signalGroup(root, syscall.SIGSTOP)
	own := syscall.Getpgrp()
	for range maxListings {
		list, err := relatives()
		if err != nil {
			break
		}
		found := false
		for _, p := range list {
			if pids[p.pid] || !(pids[p.parent] || groups[p.group]) {
				continue
			}
			pids[p.pid], found = true, true
			_ = syscall.Kill(p.pid, syscall.SIGSTOP)
			if p.group > 1 && p.group != own && !groups[p.group] {
				groups[p.group] = true
				_ = signalGroup(p.group, syscall.SIGSTOP)
			}
		}
		if !found {
			break
		}
	}
	for group := range groups {
		_ = signalGroup(group, syscall.SIGKILL)
	}
	for pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// relatives lists the processes of the machine with parent and group, in a form procps and BSD ps
// both take.
func relatives() ([]relative, error) {
	out, err := tool(context.Background(), listTimeout, "", "ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "pgid=")
	if err != nil {
		return nil, err
	}
	var list []relative
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		group, err3 := strconv.Atoi(f[2])
		if err1 == nil && err2 == nil && err3 == nil && pid > 1 {
			list = append(list, relative{pid, parent, group})
		}
	}
	return list, nil
}
