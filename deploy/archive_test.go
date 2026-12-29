package deploy

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
)

// archiveVersion is the version of releaseArchive.
const archiveVersion = "9.8.7-test"

// archive is the release archive of this test binary.
var archive struct {
	sync.Once
	dir string
}

func TestMain(m *testing.M) {
	code := m.Run()
	if archive.dir != "" {
		if err := os.RemoveAll(archive.dir); err != nil {
			fmt.Fprintln(os.Stderr, "the release archive is left:", err)
			code = max(code, 1)
		}
	}
	os.Exit(code)
}

// webAppBuilt says whether the web app was built, as verify.sh does first. The
// binary has a stand-in without it.
func webAppBuilt() bool {
	_, err := os.Stat("../internal/web/static/app/index.html")
	return err == nil
}

// releaseArchive returns the folder with the release archive of version
// archiveVersion for linux/<arch>, built with env at the first call. The tests
// make their images from it and only read it.
func releaseArchive(t *testing.T, env []string, arch string) string {
	t.Helper()
	archive.Do(func() {
		dir, err := os.MkdirTemp("", "partition-archive")
		if err != nil {
			t.Fatal(err)
		}
		archive.dir = dir
		withoutApp := ""
		if !webAppBuilt() {
			withoutApp = "1"
		}
		runner(t, append(slices.Clone(env), "PARTITION_RELEASE_PLATFORMS=linux/"+arch,
			"PARTITION_RELEASE_WITHOUT_APP="+withoutApp))("bash", "../scripts/release-archives.sh", archiveVersion, dir)
	})
	if archive.dir == "" {
		t.Fatal("there is no folder for the release archive")
	}
	return archive.dir
}
