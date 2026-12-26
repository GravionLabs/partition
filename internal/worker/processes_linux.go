package worker

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// listProcesses reads every process of the machine from /proc.
func listProcesses() ([]process, error) {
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
		if p, ok := readProcess(pid); ok {
			all = append(all, p)
		}
	}
	return all, nil
}

func readProcess(pid int) (process, bool) {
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
