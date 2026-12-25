package worker

// What the worker kept stays until a person removes it. Here it is listed and
// removed, from the names alone: a kept worktree has no marker any more.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// keptBranchPattern and keptWorktreePattern are the names partition gives,
	// with the ids of the dispatcher. Anything else is not partition's.
	keptBranchPattern   = regexp.MustCompile(`^` + keptPrefix + `(job-[0-9]+-lease-[0-9]+)(?:-[0-9]+)?$`)
	keptWorktreePattern = regexp.MustCompile(`^` + worktreePrefix + `(job-[0-9]+-lease-[0-9]+)$`)
)

// Kept is what partition kept of one session in one clone: its kept branches
// and, when it still exists, its worktree.
type Kept struct {
	// Name is <job>-<lease>.
	Name  string `json:"name"`
	Repo  string `json:"repo"`
	Clone string `json:"clone"`
	// Branches is empty for a worktree whose commits needed no kept branch.
	Branches []KeptBranch  `json:"branches"`
	Worktree *KeptWorktree `json:"worktree,omitempty"`
	// InUse is set while the marker of the worktree names a live process.
	InUse bool `json:"in_use"`

	// entry is the worktree as git has it, also when its directory is gone.
	entry *gitWorktree
	// markers are where a marker of this session could be.
	markers []string
	// unlisted is set for the worktree of a session with nothing kept.
	unlisted bool
	// pending is set while a marker says that the worktree is that of a session
	// or of a cleanup to come.
	pending bool
}

// KeptBranch is one kept branch and its last commit.
type KeptBranch struct {
	Name        string    `json:"name"`
	Commit      string    `json:"commit"`
	CommittedAt time.Time `json:"committed_at"`
	// AgeSeconds is the age of the commit when it was listed.
	AgeSeconds int64 `json:"age_seconds"`
}

// KeptWorktree is a kept worktree that exists.
type KeptWorktree struct {
	Path string `json:"path"`
	// Size is that of its files in bytes; a listing for a removal leaves it 0.
	Size int64 `json:"size_bytes"`
	// Head is its commit.
	Head        string    `json:"head"`
	CommittedAt time.Time `json:"committed_at"`
}

// LastCommit is when the newest commit of k was made, zero when it has none.
func (k Kept) LastCommit() time.Time {
	var last time.Time
	for _, b := range k.Branches {
		if b.CommittedAt.After(last) {
			last = b.CommittedAt
		}
	}
	if k.Worktree != nil && k.Worktree.CommittedAt.After(last) {
		last = k.Worktree.CommittedAt
	}
	return last
}

// gitWorktree is one entry of git worktree list.
type gitWorktree struct{ path, head, branch string }

func gitRepositories() *repositories { return &repositories{git: "git", timeout: gitTimeout} }

func (r *repositories) worktreeList(ctx context.Context, clone string) ([]gitWorktree, error) {
	out, err := r.in(ctx, clone, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var all []gitWorktree
	for entry := range strings.SplitSeq(out, "\n\n") {
		var w gitWorktree
		for line := range strings.SplitSeq(entry, "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "worktree":
				w.path = value
			case "HEAD":
				// A branch without a commit has zeros for one.
				if strings.Trim(value, "0") != "" {
					w.head = value
				}
			case "branch":
				w.branch = strings.TrimPrefix(value, "refs/heads/")
			}
		}
		all = append(all, w)
	}
	return all, nil
}

// ListKept lists what partition kept in every clone at the paths of the
// configuration and at those recorded beside it, sorted by repository and
// name. It also returns sessions that run and have a worktree but nothing kept,
// with InUse set and Listed false, so a removal can say why it refuses them.
// With sizes the files of the worktrees are added up. What could not be read
// is in the error; the rest is returned beside it.
func ListKept(ctx context.Context, config Config, sizes bool) ([]Kept, error) {
	return gitRepositories().listKept(ctx, config, nil, sizes)
}

// listKept is ListKept, also at the paths of more. It takes no lock of a clone.
func (r *repositories) listKept(ctx context.Context, config Config, more []places, sizes bool) ([]Kept, error) {
	var failed []error
	recorded, err := readRecord(config.source)
	if err != nil {
		failed = append(failed, fmt.Errorf("former paths not read: %w", err))
	}
	all := append(append([]places{config.fromFile().places}, more...), recorded...)
	var dirs []string
	for _, p := range all {
		dirs = append(dirs, p.WorktreeDir)
	}
	slices.Sort(dirs)
	dirs = slices.Compact(dirs)

	// Two paths may lead to one repository, as may a linked worktree a person
	// made beside its clone.
	var repos []string
	folders := map[string][]keptFolder{}
	for _, p := range all {
		for _, clone := range existingClones(p.Repositories) {
			common, linked, err := r.commonDir(ctx, clone)
			if err != nil {
				failed = append(failed, fmt.Errorf("clone %s not read: %w", clone, err))
				continue
			}
			if folders[common] == nil {
				repos = append(repos, common)
			}
			folders[common] = append(folders[common], keptFolder{clone, p.Repositories, linked})
		}
	}
	var out []Kept
	for _, common := range repos {
		of := folders[common]
		// The main worktree is the clone, when it is at the paths.
		slices.SortStableFunc(of, func(a, b keptFolder) int {
			switch {
			case a.linked == b.linked:
				return 0
			case a.linked:
				return 1
			}
			return -1
		})
		var markerDirs []string
		for _, f := range of {
			for _, dir := range dirs {
				markerDirs = append(markerDirs, filepath.Join(f.path, dir))
			}
		}
		found, err := r.keptIn(ctx, of[0].path, repoOf(of[0].pattern, of[0].path), markerDirs, sizes)
		if err != nil {
			failed = append(failed, fmt.Errorf("clone %s not read: %w", of[0].path, err))
		}
		out = append(out, found...)
	}
	slices.SortFunc(out, func(a, b Kept) int {
		if c := strings.Compare(a.Repo, b.Repo); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, errors.Join(failed...)
}

// keptFolder is a folder at the paths of a pattern that leads to a repository.
type keptFolder struct {
	path, pattern string
	// linked is set for a linked worktree.
	linked bool
}

// commonDir returns the common git directory of the worktree at path and
// whether it is a linked worktree.
func (r *repositories) commonDir(ctx context.Context, path string) (common string, linked bool, err error) {
	out, err := r.in(ctx, path, "rev-parse", "--git-dir", "--git-common-dir")
	if err != nil {
		return "", false, err
	}
	dirs := strings.Split(out, "\n")
	if len(dirs) != 2 {
		return "", false, fmt.Errorf("unexpected answer about the worktree %s", path)
	}
	for i, dir := range dirs {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(path, dir)
		}
		if dirs[i], err = filepath.EvalSymlinks(dir); err != nil {
			return "", false, err
		}
	}
	return dirs[1], dirs[0] != dirs[1], nil
}

// repoOf is owner/repo of the clone at a path of pattern.
func repoOf(pattern, clone string) string {
	expr := regexp.QuoteMeta(filepath.Clean(pattern))
	for _, name := range []string{"owner", "repo"} {
		placeholder := `\{` + name + `\}`
		expr = strings.Replace(expr, placeholder, `(?P<`+name+`>[^/]+)`, 1)
		expr = strings.ReplaceAll(expr, placeholder, `[^/]+`)
	}
	re, err := regexp.Compile("^" + expr + "$")
	if err != nil {
		return filepath.Base(clone)
	}
	m := re.FindStringSubmatch(filepath.Clean(clone))
	if m == nil {
		return filepath.Base(clone)
	}
	return m[re.SubexpIndex("owner")] + "/" + m[re.SubexpIndex("repo")]
}

func (r *repositories) keptIn(ctx context.Context, clone, repo string, markerDirs []string, sizes bool) ([]Kept, error) {
	refs, err := r.in(ctx, clone, "for-each-ref", "--format=%(refname) %(objectname) %(committerdate:unix)",
		"refs/heads/"+strings.TrimSuffix(keptPrefix, "/"))
	if err != nil {
		return nil, err
	}
	worktrees, err := r.worktreeList(ctx, clone)
	if err != nil {
		return nil, err
	}
	found := map[string]*Kept{}
	get := func(name string) *Kept {
		if found[name] == nil {
			found[name] = &Kept{Name: name, Repo: repo, Clone: clone, Branches: []KeptBranch{}}
		}
		return found[name]
	}
	for line := range strings.SplitSeq(refs, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		branch := strings.TrimPrefix(fields[0], "refs/heads/")
		m := keptBranchPattern.FindStringSubmatch(branch)
		if m == nil {
			continue
		}
		seconds, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			return nil, err
		}
		k := get(m[1])
		at := time.Unix(seconds, 0).UTC()
		k.Branches = append(k.Branches, KeptBranch{
			Name: branch, Commit: fields[1], CommittedAt: at, AgeSeconds: int64(time.Since(at).Seconds()),
		})
	}
	for _, w := range worktrees {
		m := keptWorktreePattern.FindStringSubmatch(filepath.Base(w.path))
		if m == nil {
			continue
		}
		k := get(m[1])
		k.entry = &w
	}

	var out []Kept
	for name, k := range found {
		for _, dir := range markerDirs {
			k.markers = append(k.markers, filepath.Join(dir, worktreePrefix+name)+markerSuffix)
		}
		if k.entry != nil {
			k.markers = append(k.markers, k.entry.path+markerSuffix)
		}
		var marker *worktree
		k.InUse, marker = readMarkers(k.markers)
		// A marker that does not say kept is that of a session or of a cleanup
		// to come, not of a kept worktree.
		pending := marker != nil && !marker.Kept
		if len(k.Branches) == 0 && (k.entry == nil || pending && !k.InUse) {
			continue
		}
		if k.entry != nil {
			if _, err := os.Stat(k.entry.path); err == nil {
				k.Worktree = &KeptWorktree{Path: k.entry.path, Head: k.entry.head}
				if k.entry.head != "" {
					if k.Worktree.CommittedAt, err = r.committedAt(ctx, clone, k.entry.head); err != nil {
						return nil, err
					}
				}
				if sizes {
					k.Worktree.Size = size(ctx, k.entry.path)
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			} else if len(k.Branches) == 0 {
				// Removed by hand: nothing is left to name.
				continue
			}
		}
		k.unlisted, k.pending = len(k.Branches) == 0 && pending, pending
		out = append(out, *k)
	}
	return out, nil
}

func (r *repositories) committedAt(ctx context.Context, clone, commit string) (time.Time, error) {
	out, err := r.in(ctx, clone, "show", "--no-patch", "--no-show-signature", "--format=%ct", commit)
	if err != nil {
		return time.Time{}, err
	}
	seconds, err := strconv.ParseInt(out, 10, 64)
	return time.Unix(seconds, 0).UTC(), err
}

// Listed reports whether k holds something partition kept, and not only the
// worktree of a session that runs.
func (k Kept) Listed() bool { return !k.unlisted }

// size adds up the files below path. Links are not followed, and a file that
// cannot be read counts nothing. It stops when ctx ends.
func size(ctx context.Context, path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// readMarkers reports whether one of the markers names a live process, and
// returns a marker that is there. One that cannot be read counts as live.
func readMarkers(paths []string) (live bool, found *worktree) {
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		w := &worktree{}
		if err != nil || json.Unmarshal(data, w) != nil {
			return true, w
		}
		found = w
		if w.inUse() {
			return true, w
		}
	}
	return false, found
}

// ErrKeptInUse is the refusal to remove what a running process uses.
var ErrKeptInUse = errors.New("its .cleanup marker names a live process")

// KeptLoss is what a removal of one Kept deletes.
type KeptLoss struct {
	// Commits is the number of commits no remote has.
	Commits int
	// Changes is set when the worktree has uncommitted changes.
	Changes bool
}

// Loss says what removing k deletes. It fails with ErrKeptInUse, and for a
// directory that is no worktree any more, which git cannot remove.
func (k Kept) Loss(ctx context.Context) (KeptLoss, error) {
	var loss KeptLoss
	if live, _ := readMarkers(k.markers); live {
		return loss, ErrKeptInUse
	}
	r := gitRepositories()
	if k.Worktree != nil {
		// Without this check git would answer for the clone around it.
		if _, err := r.operations(ctx, k.Worktree.Path); err != nil {
			return loss, err
		}
		status, err := r.in(ctx, k.Worktree.Path, "status", "--porcelain", "--untracked-files=normal")
		if err != nil {
			return loss, err
		}
		loss.Changes = status != ""
	}
	var tips []string
	for _, b := range k.Branches {
		tips = append(tips, b.Commit)
	}
	if k.entry != nil && k.entry.head != "" {
		tips = append(tips, k.entry.head)
	}
	if len(tips) == 0 {
		return loss, nil
	}
	count, err := r.in(ctx, k.Clone, append(append([]string{"rev-list", "--count"}, tips...), "--not", "--remotes")...)
	if err != nil {
		return loss, err
	}
	loss.Commits, err = strconv.Atoi(count)
	return loss, err
}

// KeptRemoved is what a removal did.
type KeptRemoved struct {
	// Worktree is the path of the removed worktree, empty without one.
	Worktree string
	Branches []string
	// Left are kept branches that stay, each with the reason.
	Left []string
	// Holders are local branches that still hold removed commits.
	Holders []string
}

// Remove removes the worktree of k and then its kept branches, each only at
// the commit k names. What it did is returned also beside an error.
func (k Kept) Remove(ctx context.Context) (KeptRemoved, error) {
	var out KeptRemoved
	// A worker may have taken it since the listing.
	if live, _ := readMarkers(k.markers); live {
		return out, ErrKeptInUse
	}
	r := gitRepositories()
	var tips []string
	if k.entry != nil {
		now, err := r.worktreeList(ctx, k.Clone)
		if err != nil {
			return out, err
		}
		i := slices.IndexFunc(now, func(w gitWorktree) bool { return w.path == k.entry.path })
		if i >= 0 {
			if now[i].head != k.entry.head {
				return out, fmt.Errorf("the worktree %s moved since it was shown", k.entry.path)
			}
			if _, err := r.in(ctx, k.Clone, "worktree", "remove", "--force", k.entry.path); err != nil {
				return out, err
			}
			if k.Worktree != nil {
				out.Worktree = k.Worktree.Path
			}
			if k.entry.head != "" {
				tips = append(tips, k.entry.head)
			}
		}
	}
	for _, marker := range k.markers {
		for _, path := range []string{marker, marker + ".tmp"} {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return out, err
			}
		}
	}

	worktrees, err := r.worktreeList(ctx, k.Clone)
	if err != nil {
		return out, err
	}
	var failed []error
	for _, b := range k.Branches {
		// update-ref would delete a branch from under a checkout.
		if i := slices.IndexFunc(worktrees, func(w gitWorktree) bool { return w.branch == b.Name }); i >= 0 {
			out.Left = append(out.Left, b.Name+" is checked out in "+worktrees[i].path)
			continue
		}
		ref := "refs/heads/" + b.Name
		if _, err := r.in(ctx, k.Clone, "update-ref", "-d", ref, b.Commit); err != nil {
			switch at, atErr := r.in(ctx, k.Clone, "for-each-ref", "--format=%(objectname)", ref); {
			case atErr != nil || at == b.Commit:
				failed = append(failed, err)
			case at != "":
				out.Left = append(out.Left, b.Name+" moved since it was shown")
			}
			continue
		}
		out.Branches = append(out.Branches, b.Name)
		tips = append(tips, b.Commit)
	}
	out.Holders, err = r.holders(ctx, k.Clone, tips)
	return out, errors.Join(append(failed, err)...)
}

// holders returns the local branches, other than kept ones, that hold one of
// the commits of tips that no remote has.
func (r *repositories) holders(ctx context.Context, clone string, tips []string) ([]string, error) {
	if len(tips) == 0 {
		return nil, nil
	}
	out, err := r.in(ctx, clone, append(append([]string{"rev-list", "--parents"}, tips...), "--not", "--remotes")...)
	if err != nil || out == "" {
		return nil, err
	}
	lines := strings.Split(out, "\n")
	loose := map[string]bool{}
	for _, line := range lines {
		commit, _, _ := strings.Cut(line, " ")
		loose[commit] = true
	}
	// Whatever holds one of the commits also holds one of the oldest.
	args := []string{"for-each-ref", "--format=%(refname)"}
	for _, line := range lines {
		ids := strings.Fields(line)
		if !slices.ContainsFunc(ids[1:], func(parent string) bool { return loose[parent] }) {
			args = append(args, "--contains="+ids[0])
		}
	}
	refs, err := r.in(ctx, clone, append(args, "refs/heads")...)
	if err != nil {
		return nil, err
	}
	var holders []string
	for _, ref := range strings.Fields(refs) {
		if branch := strings.TrimPrefix(ref, "refs/heads/"); !strings.HasPrefix(branch, keptPrefix) {
			holders = append(holders, branch)
		}
	}
	return holders, nil
}
