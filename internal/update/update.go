// Package update replaces a partition binary by one of a public release and
// keeps the one before beside it. It needs no token. The SHA-256 file of a
// release comes from the same place as its archive: it shows that a download
// is complete. Its signature shows who built it; Install checks both. Back
// checks neither and needs no network. Install and Back restart nothing;
// Rollout exchanges the running processes.
package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/GravionLabs/partition/internal/restart"
)

// DefaultReleases is the releases of partition in the API of GitHub.
const DefaultReleases = "https://api.github.com/repos/GravionLabs/partition/releases"

const (
	devVersion     = "dev"
	previousSuffix = ".previous"
	binaryName     = "partition"
	mode           = 0o755

	maxAnswer  = 4 << 20
	maxSumFile = 4 << 10
	// maxAttestation is far above the bundle of a release, some 20 kB.
	maxAttestation = 1 << 20
	// maxArchive and maxBinary are far above what a release holds.
	maxArchive = 128 << 20
	maxBinary  = 256 << 20

	httpTimeout  = 5 * time.Minute
	trialTimeout = 30 * time.Second
	busyPause    = 10 * time.Millisecond
)

// firstSigned is the first release that carries a signature. The tests of the
// command set it when they link a binary.
var firstSigned = "0.17.0"

var versionForm = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// Updater updates one binary.
type Updater struct {
	// Path is the binary to replace; a symlink is followed.
	Path string
	// Installed is the version of that binary, "dev" for a build of its own.
	Installed string
	// Releases is DefaultReleases when empty.
	Releases string
	// OS and Arch name the archive.
	OS, Arch string
	// HTTP is a client with a timeout of its own when nil.
	HTTP *http.Client
	// Signature checks what a release holds; the zero value as released.
	Signature Signature
	// Unsigned installs a release from before the first signed one, which has
	// no signature to check. It changes nothing for a later release.
	Unsigned bool

	// The tests set these; the zero value is the limit of the constants and
	// os.Rename.
	maxArchive, maxBinary int64
	rename                func(from, to string) error
}

// Release is a release on the server.
type Release struct {
	Version string
	// Withdrawn says that the release is marked as faulty, Reason why; see
	// Withdrawal.
	Withdrawn bool
	Reason    string
	assets    map[string]string // name to download URL
}

// Signed reports whether the release carries the signature Install asks for.
// Whether it holds is checked at the install, before anything is run.
func (r Release) Signed() bool {
	return !beforeSigning(r.Version) && r.assets[bundlesOf(r.Version)] != ""
}

// bundlesOf names the file with the signatures of a release.
func bundlesOf(version string) string { return "partition-" + version + ".sigstore.jsonl" }

// ParseVersion returns a version without the "v" of its tag.
func ParseVersion(text string) (string, error) {
	v := strings.TrimPrefix(text, "v")
	if !versionForm.MatchString(v) {
		return "", errors.New("a version looks like 1.2.3 or 1.2.3-rc.1")
	}
	return v, nil
}

// Find returns the release of a version, or the latest one, which is no
// pre-release, when version is empty.
func (u *Updater) Find(ctx context.Context, version string) (Release, error) {
	releases := u.Releases
	if releases == "" {
		releases = DefaultReleases
	}
	what, address := "a latest release", releases+"/latest"
	if version != "" {
		what, address = "a release v"+version, releases+"/tags/"+url.PathEscape("v"+version)
	}
	body, err := u.get(ctx, address, maxAnswer)
	if errors.Is(err, errNotThere) {
		return Release{}, fmt.Errorf("there is no %s", strings.TrimPrefix(what, "a "))
	}
	if err != nil {
		return Release{}, fmt.Errorf("asking for %s: %w", what, err)
	}
	var answer struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return Release{}, fmt.Errorf("asking for %s: the answer is no release: %w", what, err)
	}
	found, err := ParseVersion(answer.Tag)
	if err != nil || (version != "" && found != version) {
		return Release{}, fmt.Errorf("asking for %s: the answer names the tag %q", what, answer.Tag)
	}
	release := Release{Version: found, assets: map[string]string{}}
	release.Reason, release.Withdrawn = Withdrawal(answer.Body)
	for _, a := range answer.Assets {
		release.assets[a.Name] = a.URL
	}
	return release, nil
}

// Install puts the binary of a release in the place of the one of u.Path and
// keeps that one beside it. It returns the path it replaced. On an error
// nothing is changed. force replaces a build of its own; nothing installs a
// withdrawn release, or one whose signature is missing, wrong or cannot be
// checked, except as u.Unsigned says.
func (u *Updater) Install(ctx context.Context, release Release, force bool) (string, error) {
	if release.Withdrawn {
		return "", fmt.Errorf("release v%s is withdrawn", release.Version)
	}
	path, err := resolve(u.Path)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(path, previousSuffix) {
		return "", fmt.Errorf("cannot replace %s: it is the kept version; run the binary beside it, or partition update --back", path)
	}
	if u.Installed == devVersion && !force {
		return "", fmt.Errorf("cannot replace %s: it is a build of its own without a version; --force replaces it", path)
	}
	if beforeSigning(release.Version) && !u.Unsigned {
		return "", fmt.Errorf("release v%s is from before the first signed release, v%s, so nothing shows who built it; "+
			"--allow-unsigned installs it all the same", release.Version, firstSigned)
	}
	// Before the download: without the right nothing is worth fetching.
	staged, err := stage(path)
	if err != nil {
		return "", err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()

	binary, err := u.fetch(ctx, release)
	if err != nil {
		return "", err
	}
	if _, err := staged.Write(binary); err != nil {
		return "", fmt.Errorf("writing the new binary: %w", err)
	}
	if err := errors.Join(staged.Chmod(mode), staged.Sync(), staged.Close()); err != nil {
		return "", fmt.Errorf("writing the new binary: %w", err)
	}
	got, err := versionOf(ctx, staged.Name())
	if err != nil {
		return "", fmt.Errorf("the new binary does not run: %w", err)
	}
	if got != release.Version {
		return "", fmt.Errorf("the new binary names the version %q, not %q", got, release.Version)
	}

	kept, err := keep(path)
	if err != nil {
		return "", err
	}
	// The binary first: a refused rename onto it leaves the version kept
	// before as it is.
	rename := u.rename
	if rename == nil {
		rename = os.Rename
	}
	if err := rename(staged.Name(), path); err != nil {
		_ = os.Remove(kept)
		return "", fmt.Errorf("cannot replace %s: %w", path, err)
	}
	if err := rename(kept, path+previousSuffix); err != nil {
		if undo := rename(kept, path); undo != nil {
			return "", fmt.Errorf("%s is replaced, but the binary before is left at %s: %w", path, kept, errors.Join(err, undo))
		}
		return "", fmt.Errorf("keeping the binary before: %w", err)
	}
	return path, nil
}

// Back exchanges the binary and the one kept beside it. It returns the path and
// the version that is now there. u.Path may also name the kept one, for when
// the version installed does not know this command.
func (u *Updater) Back(ctx context.Context) (path, version string, err error) {
	path, previous, err := u.kept()
	if err != nil {
		return "", "", err
	}
	version, err = versionOf(ctx, previous)
	if err != nil {
		return "", "", fmt.Errorf("%s does not run: %w", previous, err)
	}
	kept, err := keep(path)
	if err != nil {
		return "", "", err
	}
	if err := os.Rename(previous, path); err != nil {
		_ = os.Remove(kept)
		return "", "", fmt.Errorf("cannot replace %s: %w", path, err)
	}
	if err := os.Rename(kept, previous); err != nil {
		return "", "", fmt.Errorf("%s is back, but the one it replaced is left at %s: %w", path, kept, err)
	}
	return path, version, nil
}

// kept returns the binary and the one kept beside it, which has to be there.
func (u *Updater) kept() (path, previous string, err error) {
	path, err = resolve(u.Path)
	if err != nil {
		return "", "", err
	}
	path = strings.TrimSuffix(path, previousSuffix)
	previous = path + previousSuffix
	info, err := os.Lstat(previous)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return "", "", fmt.Errorf("there is no version before: %s is missing", previous)
	}
	if err != nil {
		return "", "", err
	}
	return path, previous, nil
}

// Unrunnable asks the kept binary which migrations of the database it cannot
// run on: those it does not know and that are not marked compatible with it. It needs a
// database in the environment and changes nothing.
func (u *Updater) Unrunnable(ctx context.Context) ([]string, error) {
	_, previous, err := u.kept()
	if err != nil {
		return nil, err
	}
	out, err := restart.Call(ctx, trialTimeout, previous, "db", "pending")
	if err != nil {
		return nil, fmt.Errorf("%s cannot tell whether it runs on the database: %w", previous, err)
	}
	var unknown []string
	for line := range strings.Lines(out) {
		switch kind, migration, _ := strings.Cut(strings.TrimSpace(line), " "); kind {
		case "unknown":
			unknown = append(unknown, migration)
		case "missing":
		default:
			return nil, fmt.Errorf("%s cannot tell whether it runs on the database: its answer to db pending is not the one of partition", previous)
		}
	}
	return unknown, nil
}

// resolve returns the file a path stands for.
func resolve(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("cannot replace %s: %w", path, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("cannot replace %s: %w", real, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("cannot replace %s: it is no file", real)
	}
	return real, nil
}

// stage makes a new file beside path, on the same file system, so that a rename
// onto path is atomic.
func stage(path string) (*os.File, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".partition-update-*")
	if err != nil {
		return nil, fmt.Errorf("cannot replace %s: no file can be made beside it: %w", path, err)
	}
	return f, nil
}

// keep copies the file of path to a new name beside it. A copy and no hard
// link: it belongs to the one who updates, so it can be removed again, also in
// a sticky directory where the binary is of another owner.
func keep(path string) (string, error) {
	out, err := stage(path)
	if err != nil {
		return "", err
	}
	if err := copyInto(out, path); err != nil {
		_ = os.Remove(out.Name())
		return "", fmt.Errorf("keeping the binary before: %w", err)
	}
	return out.Name(), nil
}

// copyInto writes the file of from into out, with the mode of a binary, and
// closes out.
func copyInto(out *os.File, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return errors.Join(err, out.Close())
	}
	defer in.Close()
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Chmod(mode), out.Sync(), out.Close())
}

// Versions returns the version of the binary at path and of the one kept beside
// it, empty when none is kept that runs.
func Versions(ctx context.Context, path string) (installed, before string, err error) {
	if path, err = resolve(path); err != nil {
		return "", "", err
	}
	if installed, err = versionOf(ctx, path); err != nil {
		return "", "", fmt.Errorf("%s does not run: %w", path, err)
	}
	before, _ = versionOf(ctx, path+previousSuffix)
	return installed, before, nil
}

// versionOf runs "version" of a binary and returns what it names.
func versionOf(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, trialTimeout)
	defer cancel()
	var out []byte
	for {
		cmd := exec.CommandContext(ctx, path, "version")
		cmd.WaitDelay = time.Second
		var err error
		if out, err = cmd.Output(); err == nil {
			break
		}
		// A process forked while the file was written holds it open until its
		// own exec, and so long Linux refuses to run it (golang/go#22315).
		if !errors.Is(err, syscall.ETXTBSY) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", err
		case <-time.After(busyPause):
		}
	}
	version, ok := strings.CutPrefix(strings.TrimSuffix(string(out), "\n"), "partition ")
	if !ok || strings.Contains(version, "\n") {
		return "", errors.New("its answer to version is not the one of partition")
	}
	return version, nil
}

// beforeSigning reports whether a version is older than the first signed one.
// A pre-release counts as its version: it has to be signed like it.
func beforeSigning(version string) bool {
	core, _, _ := strings.Cut(version, "-")
	return Compare(core, firstSigned) < 0
}

// signed checks the archive of a release against the attestation the release
// carries.
func (u *Updater) signed(ctx context.Context, release Release, name string, archive []byte) error {
	if beforeSigning(release.Version) {
		return nil // Install asked for u.Unsigned
	}
	attestation, err := u.Attestation(ctx, release)
	if err != nil {
		return fmt.Errorf("the signature of %s cannot be checked, so nothing is installed: %w", name, err)
	}
	sum := sha256.Sum256(archive)
	if err := u.Signature.check(sum[:], attestation, releaseSigner); err != nil {
		return fmt.Errorf("the signature of %s does not hold, so nothing is installed: %w", name, err)
	}
	return nil
}

// Attestation downloads the signatures of a release: of its archives and of the
// binary in each, for Signature.CheckFile.
func (u *Updater) Attestation(ctx context.Context, release Release) ([]byte, error) {
	bundles := bundlesOf(release.Version)
	address := release.assets[bundles]
	if address == "" {
		return nil, fmt.Errorf("release v%s has no signature (%s)", release.Version, bundles)
	}
	attestation, err := u.get(ctx, address, maxAttestation)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", bundles, err)
	}
	return attestation, nil
}

// fetch downloads the archive of a release for this system, checks it against
// its SHA-256 file and its signature and returns the binary in it.
func (u *Updater) fetch(ctx context.Context, release Release) ([]byte, error) {
	name := fmt.Sprintf("partition-%s-%s-%s.tar.gz", release.Version, u.OS, u.Arch)
	archiveURL, sumURL := release.assets[name], release.assets[name+".sha256"]
	if archiveURL == "" || sumURL == "" {
		return nil, fmt.Errorf("release v%s has no %s with its SHA-256 file", release.Version, name)
	}
	sumFile, err := u.get(ctx, sumURL, maxSumFile)
	if err != nil {
		return nil, fmt.Errorf("downloading %s.sha256: %w", name, err)
	}
	fields := strings.Fields(string(sumFile))
	if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
		return nil, fmt.Errorf("%s.sha256 is not the SHA-256 file of %s", name, name)
	}
	archive, err := u.get(ctx, archiveURL, limit(u.maxArchive, maxArchive))
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", name, err)
	}
	sum := sha256.Sum256(archive)
	if !strings.EqualFold(fields[0], hex.EncodeToString(sum[:])) {
		return nil, fmt.Errorf("%s does not match its SHA-256 file", name)
	}
	// Before anything in the archive is read or run.
	if err := u.signed(ctx, release, name, archive); err != nil {
		return nil, err
	}
	binary, err := binaryOf(archive, limit(u.maxBinary, maxBinary))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return binary, nil
}

func limit(set, fallback int64) int64 {
	if set > 0 {
		return set
	}
	return fallback
}

// binaryOf reads the whole archive and returns its binary. An entry outside the
// archive, or more unpacked bytes than max, refuses all of it.
func binaryOf(archive []byte, max int64) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	var binary []byte
	var total int64
	for r := tar.NewReader(zr); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if !filepath.IsLocal(h.Name) {
			return nil, fmt.Errorf("the path %q leads outside the archive", h.Name)
		}
		if h.Size > max-total {
			return nil, errors.New("a file in it is too big")
		}
		total += h.Size
		if filepath.Clean(h.Name) != binaryName {
			continue
		}
		if h.Typeflag != tar.TypeReg || binary != nil {
			return nil, errors.New("partition in it is not one file")
		}
		if binary, err = io.ReadAll(r); err != nil {
			return nil, err
		}
	}
	if binary == nil {
		return nil, errors.New("it holds no partition")
	}
	return binary, nil
}

var errNotThere = errors.New("the server answered 404")

// get reads at most max bytes of an address; more is an error.
func (u *Updater) get(ctx context.Context, address string, max int64) ([]byte, error) {
	client := u.HTTP
	if client == nil {
		client = &http.Client{Timeout: httpTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "partition")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, errNotThere
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("the server answered %d; without a token GitHub allows few requests an hour, try again later", res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the server answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, errors.New("it is too big")
	}
	return body, nil
}
