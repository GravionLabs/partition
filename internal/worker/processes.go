package worker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// process is what the worker reads of a process of the machine.
type process struct {
	pid, ppid int
	// name is that of the program, never its arguments.
	name string
	// cwd is the working directory, "" when it cannot be read.
	cwd string
	// readable says that the environment could be read.
	readable bool
	// marks are those of the sessions in its environment.
	marks []string
}

// programName is the name of the program of a command.
func programName(command string) string { return filepath.Base(command) }

// listProcesses reads every process of the machine.
func listProcesses() ([]process, error) {
	if runtime.GOOS == "linux" {
		return listProc()
	}
	return listPS()
}

// readProcess reads one process; ok is false when it ended.
func readProcess(pid int) (process, bool) {
	if runtime.GOOS == "linux" {
		return readProc(pid)
	}
	return readPS(pid)
}

// listProc reads every process of the machine from /proc.
func listProc() ([]process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var all []process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		// One that ended meanwhile is left out.
		if p, ok := readProc(pid); ok {
			all = append(all, p)
		}
	}
	return all, nil
}

func readProc(pid int) (process, bool) {
	dir := "/proc/" + strconv.Itoa(pid)
	stat, err := os.ReadFile(dir + "/stat")
	if err != nil {
		return process{}, false
	}
	// "pid (name) state ppid ...", and the name may hold spaces and brackets.
	open, end := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	if open < 0 || end < open {
		return process{}, false
	}
	fields := strings.Fields(string(stat[end+1:]))
	// A zombie has ended: nothing is left to remove.
	if len(fields) < 2 || fields[0] == "Z" {
		return process{}, false
	}
	p := process{pid: pid, name: string(stat[open+1 : end])}
	p.ppid, _ = strconv.Atoi(fields[1])
	if environ, err := os.ReadFile(dir + "/environ"); err == nil {
		p.readable = true
		p.marks = marksIn(strings.Split(string(environ), "\x00"))
	}
	if cwd, err := os.Readlink(dir + "/cwd"); err == nil {
		p.cwd = strings.TrimSuffix(cwd, " (deleted)")
	}
	return p, true
}

const psTimeout = 30 * time.Second

// listPS reads every process of the machine with ps and lsof, as macOS has no
// /proc.
func listPS() ([]process, error) {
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

func readPS(pid int) (process, bool) {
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
