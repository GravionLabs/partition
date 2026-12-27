package worker

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// preconditionGh answers gh api as the files beside it say and writes down
// every call. api/<path> is the answer of a path; api/<path>.fail is what gh
// writes to stderr, with the exit status in api/<path>.code.
const preconditionGh = `#!/bin/sh
dir=${0%/*}
echo "$*" >> "$dir/calls"
[ -n "$GH_TOKEN" ] && echo "$GH_TOKEN" >> "$dir/token"
file="$dir/api/$4"
if [ -e "$file.fail" ]; then
	cat "$file.fail" >&2
	exit "$(cat "$file.code")"
fi
cat "$file" 2>/dev/null && exit 0
echo "gh: Not Found (HTTP 404)" >&2
exit 1
`

func fakePreconditionGh(t *testing.T, answers map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write("gh", preconditionGh)
	for path, answer := range answers {
		write(filepath.Join("api", path), answer)
	}
	return filepath.Join(dir, "gh"), dir
}

func clonesAt(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(root, name, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return root + "/{owner}/{repo}"
}

const (
	personUser = `{"login":"ann","type":"User"}`
	noRights   = `{"permissions":{"admin":false,"maintain":false,"push":false,"pull":true}}`
	pushRights = `{"permissions":{"admin":false,"push":true}}`
	allRights  = `{"permissions":{"admin":true,"push":true}}`
)

func TestPreconditionsOfTheLogin(t *testing.T) {
	const yes, no, unknown = protocol.HoldsYes, protocol.HoldsNo, protocol.HoldsUnknown
	for name, tc := range map[string]struct {
		answers     map[string]string
		clones      []string
		shares      []Share
		admin, mark string
		why         string
	}{
		"no login":            {answers: map[string]string{"user.fail": "To get started, run: gh auth login", "user.code": "4"}, admin: yes, mark: yes, why: "no login"},
		"an app token":        {answers: map[string]string{"user.fail": "gh: Resource not accessible by integration (HTTP 403)", "user.code": "1"}, admin: yes, mark: yes, why: "app"},
		"a bot":               {answers: map[string]string{"user": `{"login":"x[bot]","type":"Bot"}`}, admin: yes, mark: yes, why: "app"},
		"a refused token":     {answers: map[string]string{"user.fail": "gh: Bad credentials (HTTP 401)", "user.code": "1"}, admin: unknown, mark: unknown, why: "refused the token"},
		"an answer of no one": {answers: map[string]string{"user": `{}`}, admin: unknown, mark: unknown, why: "no login"},
		"no repository":       {answers: map[string]string{"user": personUser}, admin: unknown, mark: unknown, why: "no repository"},
		"no rights":           {answers: map[string]string{"user": personUser, "repos/o/a": noRights}, clones: []string{"o/a", "o/gone"}, admin: yes, mark: yes, why: "2 checked"},
		"write access":        {answers: map[string]string{"user": personUser, "repos/o/a": noRights, "repos/o/b": pushRights}, clones: []string{"o/a", "o/b"}, admin: yes, mark: no, why: "may write to o/b"},
		"an admin":            {answers: map[string]string{"user": personUser, "repos/o/a": allRights}, clones: []string{"o/a"}, admin: no, mark: no, why: "owner or admin of o/a"},
		"a share":             {answers: map[string]string{"user": personUser, "repos/o/s": allRights}, shares: []Share{{Repo: "o/s", Slots: 1}}, admin: no, mark: no, why: "o/s"},
		"one unread":          {answers: map[string]string{"user": personUser, "repos/o/a": noRights, "repos/o/b.fail": "gh: boom (HTTP 502)", "repos/o/b.code": "1"}, clones: []string{"o/a", "o/b"}, admin: unknown, mark: unknown, why: "o/b could not be read"},
		"unread, but admin":   {answers: map[string]string{"user": personUser, "repos/o/a": allRights, "repos/o/b.fail": "gh: boom (HTTP 502)", "repos/o/b.code": "1"}, clones: []string{"o/a", "o/b"}, admin: no, mark: no, why: "o/a"},
	} {
		t.Run(name, func(t *testing.T) {
			gh, dir := fakePreconditionGh(t, tc.answers)
			c := Config{Repositories: clonesAt(t, tc.clones...), Shares: tc.shares}
			got := c.Preconditions(context.Background(), Fence{gh: gh})
			if len(got) != 3 || got[0].Check != protocol.PreconditionLogin || got[1].Check != protocol.PreconditionReadyMark {
				t.Fatalf("%+v", got)
			}
			if got[0].Result != tc.admin || got[1].Result != tc.mark {
				t.Errorf("admin %+v, mark %+v", got[0], got[1])
			}
			if !strings.Contains(got[0].Reason+" / "+got[1].Reason, tc.why) {
				t.Errorf("no %q in %q, %q", tc.why, got[0].Reason, got[1].Reason)
			}
			// Nothing but reads.
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if err != nil {
				t.Fatal(err)
			}
			for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
				if !strings.HasPrefix(call, "api --method GET ") {
					t.Errorf("gh %s", call)
				}
			}
		})
	}
}

// The login is that a session gets: a variable held back from it does not
// count.
func TestPreconditionsAskWithTheEnvironmentOfASession(t *testing.T) {
	t.Setenv("GH_TOKEN", "the-token")
	for _, tc := range []struct {
		inherit Inherit
		sent    bool
	}{{Inherit{}, false}, {Inherit{Names: []string{"GH_TOKEN"}}, true}} {
		gh, dir := fakePreconditionGh(t, map[string]string{"user": personUser})
		c := Config{Repositories: clonesAt(t), Inherit: tc.inherit}
		got := c.Preconditions(context.Background(), Fence{gh: gh})
		for _, p := range got {
			if strings.Contains(p.Reason, "the-token") {
				t.Errorf("the token is named: %q", p.Reason)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "token")); (err == nil) != tc.sent {
			t.Errorf("%v: GH_TOKEN reached gh: %v", tc.inherit.Names, err == nil)
		}
	}
}

func TestPreconditionsWithoutGh(t *testing.T) {
	c := Config{Repositories: clonesAt(t)}
	got := c.Preconditions(context.Background(), Fence{gh: filepath.Join(t.TempDir(), "gh")})
	if got[0].Result != protocol.HoldsUnknown || !strings.Contains(got[0].Reason, "not installed") {
		t.Errorf("%+v", got[0])
	}
}

func TestWorkedOnReadsTheClonesAndShares(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"[x]/o-a.d/.git", "[x]/o-b.d/.git", "[x]/o-none.d", "[x]/other/.git"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	got, err := workedOn(root+"/[x]/{owner}-{repo}.d", []Share{{Repo: "O/A"}, {Repo: "p/q"}})
	// A clone says how its name is written; one repository is named once.
	if want := []string{"o/a", "o/b", "p/q"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%v, %v", got, err)
	}
}

// fakeMachine is a file system of its own: who owns what and who may what.
type fakeMachine struct {
	files map[string]fakeFile
}

type fakeFile struct {
	owner   uint32
	rights  uint32 // of the user of the check
	mode    fs.FileMode
	content string
}

const (
	me    uint32 = 1000
	owner uint32 = 2000
)

func (m fakeMachine) system() system {
	denied := func(path string) bool {
		for p := filepath.Dir(path); ; p = filepath.Dir(p) {
			if f, ok := m.files[p]; ok && f.owner != me && f.rights&accessExecute == 0 {
				return true
			}
			if p == "/" {
				return false
			}
		}
	}
	stat := func(path string) (fileInfo, error) {
		if denied(path) {
			return fileInfo{}, fs.ErrPermission
		}
		f, ok := m.files[path]
		if !ok {
			return fileInfo{}, fs.ErrNotExist
		}
		return fileInfo{mode: f.mode, owner: f.owner}, nil
	}
	return system{
		uid: me, stat: stat,
		access: func(path string, mode uint32) error {
			if denied(path) || m.files[path].rights&mode != mode {
				return fs.ErrPermission
			}
			return nil
		},
		resolve: func(path string) (string, error) { return path, nil },
		home:    func(uint32) (string, error) { return "/home/o", nil },
		names: func(dir string) ([]string, error) {
			if m.files[dir].rights&accessRead == 0 || denied(dir) {
				return nil, fs.ErrPermission
			}
			var names []string
			for path := range m.files {
				if filepath.Dir(path) == dir {
					names = append(names, filepath.Base(path))
				}
			}
			return names, nil
		},
		read: func(path string) ([]byte, error) { return []byte(m.files[path].content), nil },
	}
}

// installed is the layout of the guide, where the user of the check may look
// but not touch.
func installed() fakeMachine {
	const x, r = accessExecute | accessRead, accessRead
	dir := func() fakeFile { return fakeFile{owner: owner, rights: x, mode: fs.ModeDir | 0o755} }
	return fakeMachine{files: map[string]fakeFile{
		"/":                                {rights: x, mode: fs.ModeDir | 0o755},
		"/home":                            {rights: x, mode: fs.ModeDir | 0o755},
		"/home/o":                          dir(),
		"/home/o/partition":                dir(),
		"/home/o/partition/partition.yaml": {owner: owner},
		"/home/o/partition/dispatcher.key": {owner: owner},
		"/home/o/partition/dispatcher.crt": {owner: owner, rights: r},
		"/home/o/.config":                  dir(),
		"/home/o/.config/partition":        dir(),
		"/home/o/.config/partition/ca.pem": {owner: owner, rights: r, content: "-----BEGIN CERTIFICATE-----"},
		"/home/o/.local":                   dir(),
		"/home/o/.local/bin":               dir(),
		"/home/o/.local/bin/partition":     {owner: owner, rights: x},
	}}
}

func TestPreconditionsOfTheDispatcher(t *testing.T) {
	const yes, no, unknown = protocol.HoldsYes, protocol.HoldsNo, protocol.HoldsUnknown
	readable := fakeFile{owner: owner, rights: accessRead, content: "-----BEGIN RSA PRIVATE KEY-----"}
	set := func(path string, f fakeFile) func(fakeMachine) {
		return func(m fakeMachine) { m.files[path] = f }
	}
	writableDir := fakeFile{owner: owner, rights: accessRead | accessWrite | accessExecute, mode: fs.ModeDir | 0o777}
	none := func(fakeMachine) {}
	const config = "/home/o/.config/partition"
	// Entered but not listed, as with mode 0711.
	unlisted := fakeFile{owner: owner, rights: accessExecute, mode: fs.ModeDir | 0o711}
	unlistedWith := func(dir, name string) func(fakeMachine) {
		return func(m fakeMachine) {
			m.files[dir] = unlisted
			m.files[filepath.Join(dir, name)] = readable
		}
	}
	for name, tc := range map[string]struct {
		change func(fakeMachine)
		dir    string
		env    map[string]string
		want   string
		why    string
	}{
		"out of reach":                    {change: none, want: yes, why: "cannot read"},
		"no directory named":              {change: none, dir: "-", want: unknown, why: "--dispatcher-dir"},
		"the home is closed":              {change: set("/home/o", fakeFile{owner: owner, mode: fs.ModeDir | 0o700}), want: yes, why: "cannot read"},
		"a wrong directory":               {change: none, dir: "/home/o/elsewhere", want: unknown, why: "does not exist"},
		"another directory":               {change: none, dir: "/home/o/.config", want: unknown, why: "no partition.yaml"},
		"no binary":                       {change: func(m fakeMachine) { delete(m.files, "/home/o/.local/bin/partition") }, want: unknown, why: "binary of the dispatcher was not found"},
		"the database in the environment": {change: none, env: map[string]string{"PARTITION_DATABASE_URL": "postgres://u:pw@h/db"}, want: no, why: "PARTITION_DATABASE_URL"},
		"partition.yaml":                  {change: set("/home/o/partition/partition.yaml", readable), want: no, why: "partition.yaml"},
		"deploy/.env": {change: func(m fakeMachine) {
			m.files["/home/o/partition/deploy"] = writableDir
			m.files["/home/o/partition/deploy/.env"] = readable
		}, want: no, why: "database password"},
		"database.env":                   {change: set("/home/o/.config/partition/database.env", readable), want: no, why: "database address"},
		"the key of the app":             {change: set("/home/o/.config/partition/app.pem", readable), want: no, why: "a key"},
		"a key of TLS":                   {change: set("/home/o/partition/dispatcher.key", readable), want: no, why: "a key"},
		"files of its own":               {change: set("/home/o/partition/partition.yaml", fakeFile{owner: me}), want: no, why: "partition.yaml"},
		"a writable binary":              {change: set("/home/o/.local/bin/partition", fakeFile{owner: owner, rights: accessWrite}), want: no, why: "write the binary"},
		"a writable bin":                 {change: set("/home/o/.local/bin", writableDir), want: no, why: "write the binary"},
		"a writable home":                {change: set("/home/o", writableDir), want: no, why: "write the binary"},
		"a binary beside":                {change: set("/home/o/partition/partition", fakeFile{owner: me}), want: no, why: "write the binary"},
		"a sticky home":                  {change: set("/home/o", fakeFile{owner: owner, rights: accessRead | accessWrite | accessExecute, mode: fs.ModeDir | fs.ModeSticky | 0o777}), want: yes, why: "cannot read"},
		"the config cannot be listed":    {change: set(config, unlisted), want: unknown, why: "cannot be listed"},
		"the directory cannot be listed": {change: set("/home/o/partition", unlisted), want: unknown, why: "cannot be listed"},
		"the config is closed":           {change: set(config, fakeFile{owner: owner, mode: fs.ModeDir | 0o700}), want: yes, why: "cannot read"},
		"the key of the app unlisted":    {change: unlistedWith(config, "app.pem"), want: no, why: "a key"},
		"the key of the CA unlisted":     {change: unlistedWith("/home/o/partition", "ca.key"), want: no, why: "a key"},
	} {
		t.Run(name, func(t *testing.T) {
			m := installed()
			tc.change(m)
			dir := tc.dir
			switch dir {
			case "":
				dir = "/home/o/partition"
			case "-":
				dir = ""
			}
			got := checkDispatcher(m.system(), dir, func(name string) (string, bool) {
				v, ok := tc.env[name]
				return v, ok
			})
			if got.Check != protocol.PreconditionDispatcher || got.Result != tc.want || !strings.Contains(got.Reason, tc.why) {
				t.Errorf("%+v, want %s with %q", got, tc.want, tc.why)
			}
			// No path of a key and no value.
			for _, secret := range []string{".pem", ".key", "/home", "pw@"} {
				if strings.Contains(got.Reason, secret) {
					t.Errorf("%q in %q", secret, got.Reason)
				}
			}
		})
	}
}

// On the real system a user reaches what is their own.
func TestPreconditionsFindTheFilesOfTheSameUser(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "partition.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	list := func() (out []string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprint(e.Name(), info.Mode(), info.Size(), info.ModTime()))
		}
		return out
	}
	before := list()
	got := checkDispatcher(hostSystem(), dir, func(string) (string, bool) { return "", false })
	// The check writes nothing.
	if after := list(); !slices.Equal(before, after) {
		t.Errorf("before %v, after %v", before, after)
	}
	if got.Result != protocol.HoldsNo || !strings.Contains(got.Reason, "partition.yaml") {
		t.Errorf("%+v", got)
	}
}

func TestAWorkerSendsItsPreconditions(t *testing.T) {
	gh, _ := fakePreconditionGh(t, map[string]string{"user.fail": "gh auth login", "user.code": "4"})
	w, err := New(Options{Dispatcher: "https://x", Token: "t", Config: Config{Repositories: clonesAt(t)}, Fence: &Fence{gh: gh}})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.registration().Preconditions; got != nil {
		t.Errorf("before the checks: %+v", got)
	}
	ready := make(chan struct{})
	close(ready)
	stop := w.startChecking(context.Background(), ready)
	select {
	case <-w.settings.changed:
	case <-time.After(30 * time.Second):
		t.Fatal("no registration was asked for")
	}
	stop()
	got := w.registration().Preconditions
	if len(got) != 3 || got[0].Result != protocol.HoldsYes || got[2].Result != protocol.HoldsUnknown {
		t.Errorf("%+v", got)
	}
}
