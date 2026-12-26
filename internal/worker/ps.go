package worker

import (
	"strconv"
	"strings"
)

// psLine splits a line of ps -o pid=,ppid=,state=,command=.
func psLine(line string) (pid, ppid int, state, command string, ok bool) {
	rest := strings.TrimLeft(line, " ")
	var fields [3]string
	for i := range fields {
		fields[i], rest, ok = strings.Cut(rest, " ")
		if !ok {
			return 0, 0, "", "", false
		}
		rest = strings.TrimLeft(rest, " ")
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, 0, "", "", false
	}
	ppid, err = strconv.Atoi(fields[1])
	return pid, ppid, fields[2], rest, err == nil
}

// parsePS joins the output of ps without and with the environment (-E), which
// follows the command. The environment is what the second has beyond the
// first, so that an argument that names a mark is not taken for one. ps shows
// none of a process that protects it.
func parsePS(plain, withEnv string, cwds map[int]string) []process {
	environments := map[int]string{}
	for line := range strings.SplitSeq(withEnv, "\n") {
		if pid, _, _, command, ok := psLine(line); ok {
			environments[pid] = command
		}
	}
	var all []process
	for line := range strings.SplitSeq(plain, "\n") {
		pid, ppid, state, command, ok := psLine(line)
		if !ok || strings.HasPrefix(state, "Z") {
			continue
		}
		name, _, _ := strings.Cut(command, " ")
		p := process{pid: pid, ppid: ppid, name: programName(name), cwd: cwds[pid]}
		if rest, ok := strings.CutPrefix(environments[pid], command+" "); ok && strings.Contains(rest, "=") {
			p.readable = true
			p.marks = marksIn(strings.Fields(rest))
		}
		all = append(all, p)
	}
	return all
}

// parseCwds reads lsof -Fpn: a line p<pid>, then f<fd> and n<directory>.
func parseCwds(out string) map[int]string {
	cwds := map[int]string{}
	pid := 0
	for line := range strings.SplitSeq(out, "\n") {
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n") && pid > 0:
			cwds[pid] = line[1:]
		}
	}
	return cwds
}
