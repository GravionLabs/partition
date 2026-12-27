package filesize_test

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The files and functions above their limit have one entry each: a file of
// its own that holds their lines. So two branches that change different
// entries merge without a conflict, which lines of one list did not. The
// entries only shrink: none is added and no number is raised.
const (
	// entryDir holds a folder for each list of entries, from the root of the
	// repository. It is an open path: see internal/dispatcher/protected.go.
	entryDir = "scripts/filesize/longer"
	// funcList is the folder of the functions; a kind of files names its own.
	funcList = "funcs"
	// entrySuffix ends the name of an entry, so that none ends like source.
	entrySuffix = ".lines"
)

var (
	typeParams = regexp.MustCompile(`\[[^\]]*\]`)
	receiver   = strings.NewReplacer("(", "", ")", "", "*", "")
)

// place returns the path of the entry of name, a file or "<file> <function>".
// The folder of a list is flat, so that Git sees no folder renamed.
func place(list, name string) string {
	file, fn, ok := strings.Cut(name, " ")
	entry := strings.ReplaceAll(file, "/", "+")
	if ok {
		// (*T[K]).f is T.f: a type has only one method of a name.
		entry += "+" + receiver.Replace(typeParams.ReplaceAllString(fn, ""))
	}
	return path.Join(entryDir, list, entry+entrySuffix)
}

// entries returns the lines of the entries of a list in the repository at
// root, by their place. A file that is no entry is an error, so that none is
// left unread.
func entries(root, list string) (map[string]int, error) {
	dir := path.Join(entryDir, list)
	files, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil && !os.IsNotExist(err) { // Git keeps no empty folder
		return nil, err
	}
	out := map[string]int{}
	for _, f := range files {
		name := path.Join(dir, f.Name())
		if f.IsDir() || !strings.HasSuffix(name, entrySuffix) {
			return nil, fmt.Errorf("%s is no entry: an entry is a file %s/<name>%s", name, dir, entrySuffix)
		}
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return nil, err
		}
		lines, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			return nil, fmt.Errorf("%s holds no number of lines: %w", name, err)
		}
		out[name] = lines
	}
	return out, nil
}

// gone names the entries that no file or function used.
func gone(listed map[string]int, used map[string]bool) []string {
	var out []string
	for _, entry := range slices.Sorted(maps.Keys(listed)) {
		if !used[entry] {
			out = append(out, fmt.Sprintf("%s is the entry of nothing, its file or function is gone: delete it", entry))
		}
	}
	return out
}

func TestThePlaceOfAnEntry(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"internal/a/b.go":                  "internal+a+b.go.lines",
		"internal/a/b.go f":                "internal+a+b.go+f.lines",
		"internal/a/b.go init#2":           "internal+a+b.go+init#2.lines",
		"internal/a/b.go (*T).f":           "internal+a+b.go+T.f.lines",
		"internal/a/b.go (T[K, V]).f":      "internal+a+b.go+T.f.lines",
		"web/src/app/data/read.ts":         "web+src+app+data+read.ts.lines",
		"internal/a/b.go (*Reactor).start": "internal+a+b.go+Reactor.start.lines",
	} {
		if got := place("x", name); got != entryDir+"/x/"+want {
			t.Errorf("place(%q) = %q, want %q", name, got, want)
		}
	}
}

// A folder that no test reads would hold entries that do nothing.
func TestEveryFolderOfEntriesIsRead(t *testing.T) {
	t.Parallel()
	folders, err := os.ReadDir(filepath.Join("../..", entryDir))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, f := range folders {
		if !slices.Contains([]string{goFiles.list, webFiles.list, funcList}, f.Name()) {
			t.Errorf("%s/%s is no list of entries", entryDir, f.Name())
		}
	}
}

// writeFile writes a file below root, with its folders.
func writeFile(t *testing.T, root, name, text string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEntries(t *testing.T) {
	t.Parallel()
	const entry = entryDir + "/go/a.go.lines"
	for _, c := range []struct {
		name, file, text string
		want             map[string]int
		fault            string
	}{
		{name: "no folder", want: map[string]int{}},
		{name: "an entry", file: entry, text: "900\n", want: map[string]int{entry: 900}},
		{name: "no number", file: entry, text: "900\n901\n", fault: "holds no number"},
		{name: "empty", file: entry, fault: "holds no number"},
		{name: "another file", file: entryDir + "/go/a.go", text: "900\n", fault: "is no entry"},
		{name: "a folder", file: entryDir + "/go/a/b.lines", text: "900\n", fault: "is no entry"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if c.file != "" {
				writeFile(t, root, c.file, c.text)
			}
			got, err := entries(root, "go")
			if c.fault != "" {
				if err == nil || !strings.Contains(err.Error(), c.fault) {
					t.Errorf("error %v, want %q", err, c.fault)
				}
			} else if err != nil || !maps.Equal(got, c.want) {
				t.Errorf("entries = %v, %v, want %v", got, err, c.want)
			}
		})
	}
}

// Two branches change different entries of this repository, also neighbors:
// Git merges them.
func TestChangesOfDifferentEntriesMerge(t *testing.T) {
	t.Parallel()
	listed, err := entries("../..", funcList)
	if err != nil {
		t.Fatal(err)
	}
	names := slices.Sorted(maps.Keys(listed))
	if len(names) < 4 {
		// The lists shrink: the test does not depend on what is left of them.
		listed, names = map[string]int{}, nil
		for _, f := range []string{"a.go a", "a.go b", "a.go c", "a.go d"} {
			listed[place(funcList, f)] = 200
			names = append(names, place(funcList, f))
		}
	}
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid"}, args...)...)
		cmd.Dir = root
		// The settings of the machine, such as signing, are not part of the test.
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
	}
	write := func(entry string, lines int) {
		t.Helper()
		writeFile(t, root, entry, strconv.Itoa(lines)+"\n")
	}
	remove := func(entry string) {
		t.Helper()
		if err := os.Remove(filepath.Join(root, entry)); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(message string) {
		t.Helper()
		git("add", "-A")
		git("commit", "-q", "-m", message)
	}
	want := maps.Clone(listed)
	git("init", "-q", "-b", "base")
	for entry, lines := range listed {
		write(entry, lines)
	}
	commit("base")

	// Neighbors: one is lowered here, the next there, then one removed here and
	// the next there, and each side adds one with the number of a removed one.
	ours, theirs := place(funcList, "new.go ours"), place(funcList, "new.go theirs")
	git("switch", "-q", "-c", "ours")
	write(names[0], listed[names[0]]-1)
	remove(names[2])
	write(ours, listed[names[2]])
	commit("ours")
	git("switch", "-q", "-c", "theirs", "base")
	write(names[1], listed[names[1]]-1)
	remove(names[3])
	write(theirs, listed[names[3]])
	commit("theirs")
	git("merge", "-q", "--no-edit", "ours")

	want[names[0]]--
	want[names[1]]--
	want[ours], want[theirs] = listed[names[2]], listed[names[3]]
	delete(want, names[2])
	delete(want, names[3])
	got, err := entries(root, funcList)
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("after the merge: %v, %v, want %v", got, err, want)
	}
}
