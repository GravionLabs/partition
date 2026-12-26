package worker

import "path/filepath"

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
