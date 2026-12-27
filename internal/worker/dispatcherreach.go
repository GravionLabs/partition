package worker

// Whether the user of the sessions reaches the dispatcher of its machine: the
// third precondition (ADR 0015). It opens a file only to see whether it holds a
// private key, and says nothing of what it read.

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	osuser "os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/GravionLabs/partition/internal/protocol"
)

// The modes of access(2).
const (
	accessRead    = 4
	accessWrite   = 2
	accessExecute = 1
)

// fileInfo is what the check needs of a file.
type fileInfo struct {
	mode  fs.FileMode
	owner uint32
}

// system is what the check asks the machine; tests give their own.
type system struct {
	uid    uint32
	stat   func(path string) (fileInfo, error)
	access func(path string, mode uint32) error
	// resolve follows the symlinks of a path.
	resolve func(path string) (string, error)
	home    func(uid uint32) (string, error)
	// names lists a directory, read returns the start of a file.
	names func(dir string) ([]string, error)
	read  func(path string) ([]byte, error)
}

func hostSystem() system {
	return system{
		uid: uint32(os.Geteuid()),
		stat: func(path string) (fileInfo, error) {
			info, err := os.Stat(path)
			if err != nil {
				return fileInfo{}, err
			}
			out := fileInfo{mode: info.Mode()}
			if s, ok := info.Sys().(*syscall.Stat_t); ok {
				out.owner = s.Uid
			}
			return out, nil
		},
		access:  syscall.Access,
		resolve: filepath.EvalSymlinks,
		home: func(uid uint32) (string, error) {
			u, err := osuser.LookupId(strconv.FormatUint(uint64(uid), 10))
			if err != nil {
				return "", err
			}
			return u.HomeDir, nil
		},
		names: func(dir string) ([]string, error) {
			entries, err := os.ReadDir(dir)
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			return names, err
		},
		read: func(path string) ([]byte, error) {
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer func() { _ = f.Close() }()
			return io.ReadAll(io.LimitReader(f, 64<<10))
		},
	}
}

// reach is what the user can do with a path.
type reach struct {
	present bool
	// blocked is set when a directory on the way cannot be searched.
	blocked     bool
	read, write bool
	// failed is set when the path could not be judged.
	failed bool
}

// reach walks to path. write is also set when a directory on the way lets the
// user put another file in the place of path.
func (s system) reach(path string) reach {
	out := s.walk(path)
	// A link leads elsewhere, and the directories there count too.
	if target, err := s.resolve(path); err == nil && target != path {
		t := s.walk(target)
		out.read, out.write, out.failed = out.read || t.read, out.write || t.write, out.failed || t.failed
	}
	return out
}

func (s system) walk(path string) reach {
	var chain []string
	for p := path; ; p = filepath.Dir(p) {
		chain = append([]string{p}, chain...)
		if filepath.Dir(p) == p {
			break
		}
	}
	var out reach
	parent, err := s.stat(chain[0])
	if err != nil {
		out.failed = true
		return out
	}
	for i := 1; i < len(chain); i++ {
		dir, child := chain[i-1], chain[i]
		// Its owner may give themselves every right.
		mine := parent.owner == s.uid
		info, err := s.stat(child)
		switch {
		case errors.Is(err, fs.ErrPermission):
			out.blocked = !mine
			out.read, out.write = out.read || mine, out.write || mine
			return out
		case errors.Is(err, fs.ErrNotExist):
			return out
		case err != nil:
			out.failed = true
			return out
		}
		// In a sticky directory only the owner of an entry replaces it.
		sticky := parent.mode&fs.ModeSticky != 0 && !mine && info.owner != s.uid
		if mine || !sticky && s.access(dir, accessWrite|accessExecute) == nil {
			out.write = true
		}
		parent = info
	}
	out.present = true
	mine := parent.owner == s.uid
	out.read = out.read || mine || s.access(path, accessRead) == nil
	out.write = out.write || mine || s.access(path, accessWrite) == nil
	return out
}

// ownerHome returns the home directory of the user who owns path or, when that
// cannot be seen, of the directory that stops the way. It is empty for root.
func (s system) ownerHome(path string) string {
	for p := path; ; p = filepath.Dir(p) {
		if info, err := s.stat(p); err == nil {
			if info.owner == 0 {
				return ""
			}
			home, err := s.home(info.owner)
			if err != nil {
				return ""
			}
			return home
		}
		if filepath.Dir(p) == p {
			return ""
		}
	}
}

// enters reports whether the user can open a file in dir by its name, at once or
// after giving themselves the right.
func (s system) enters(dir string) bool {
	info, err := s.stat(dir)
	return err == nil && (info.owner == s.uid || s.access(dir, accessExecute) == nil)
}

// keyNames are the names the documents give to files with a private key. They
// are looked at also where the directory cannot be listed.
var keyNames = []string{"app.pem", "ca.key", "dispatcher.key", "keycloak.key", "seq.key", "server.key", "session-app.pem", "web.key"}

// databaseVariables hold the address of the database or its password.
var databaseVariables = []string{"PARTITION_DATABASE_URL", "POSTGRES_PASSWORD"}

// checkDispatcher makes the third check for the dispatcher of dir, laid out as
// the guide to run it says (docs/running.md, docs/services.md).
func checkDispatcher(s system, dir string, lookup func(string) (string, bool)) protocol.Precondition {
	result := func(result, reason string) protocol.Precondition {
		return precondition(protocol.PreconditionDispatcher, result, reason)
	}
	if dir == "" {
		return result(protocol.HoldsUnknown, "no --dispatcher-dir names the directory of the dispatcher")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return result(protocol.HoldsUnknown, "the directory of --dispatcher-dir cannot be resolved")
	}
	// A session can read the environment of its worker.
	for _, name := range databaseVariables {
		if value, ok := lookup(name); ok && value != "" {
			return result(protocol.HoldsNo, name+" is in the environment of the worker, which a session can read")
		}
	}
	home := s.ownerHome(dir)
	type secret struct {
		path, what string
		// ifKey counts the file only when it holds a private key.
		ifKey bool
	}
	secrets := []secret{
		{path: filepath.Join(dir, "partition.yaml"), what: "partition.yaml"},
		{path: filepath.Join(dir, "deploy", ".env"), what: "the database password"},
		{path: filepath.Join(dir, "dispatcher.key"), what: "a key of the dispatcher"},
		{path: filepath.Join(dir, "web.key"), what: "a key of the dispatcher"},
	}
	unlisted := false
	keys := func(in string) {
		names, err := s.names(in)
		// A directory that can be entered but not listed still gives out a
		// file whose name is known.
		if err != nil && s.enters(in) {
			unlisted = true
		}
		for _, name := range slices.Concat(keyNames, names) {
			if strings.HasSuffix(name, ".key") || strings.HasSuffix(name, ".pem") {
				secrets = append(secrets, secret{path: filepath.Join(in, name), what: "a key of the dispatcher", ifKey: true})
			}
		}
	}
	keys(dir)
	if home != "" {
		config := filepath.Join(home, ".config", "partition")
		secrets = append(secrets, secret{path: filepath.Join(config, "database.env"), what: "the database address"})
		keys(config)
	}
	failed := false
	for _, f := range secrets {
		r := s.reach(f.path)
		failed = failed || r.failed
		if !r.present || !r.read {
			continue
		}
		if f.ifKey {
			// Certificates have the same endings.
			start, err := s.read(f.path)
			if err == nil && !bytes.Contains(start, []byte("PRIVATE KEY")) {
				continue
			}
		}
		return result(protocol.HoldsNo, "the user of the sessions can read "+f.what)
	}

	// The binary of the service, and one that lies beside the files.
	beside := s.reach(filepath.Join(dir, "partition"))
	var installed reach
	if home != "" {
		installed = s.reach(filepath.Join(home, ".local", "bin", "partition"))
	}
	if beside.present && beside.write || (installed.present || installed.blocked) && installed.write {
		return result(protocol.HoldsNo, "the user of the sessions can write the binary of the dispatcher")
	}
	directory, settings := s.reach(dir), s.reach(filepath.Join(dir, "partition.yaml"))
	switch {
	case failed || beside.failed || installed.failed || directory.failed:
		return result(protocol.HoldsUnknown, "the files of the dispatcher could not be judged")
	case !directory.present && !directory.blocked:
		return result(protocol.HoldsUnknown, "the directory of --dispatcher-dir does not exist")
	case !settings.present && !settings.blocked:
		return result(protocol.HoldsUnknown, "the directory of --dispatcher-dir holds no partition.yaml")
	case !beside.present && !installed.present && !installed.blocked:
		return result(protocol.HoldsUnknown, "the binary of the dispatcher was not found")
	case unlisted:
		return result(protocol.HoldsUnknown, "a directory of the dispatcher cannot be listed, so not every key in it could be looked for")
	}
	return result(protocol.HoldsYes, "the user of the sessions cannot read its files and cannot write its binary")
}
