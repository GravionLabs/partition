package deploy

import (
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// A page of the web app has a file of its own, page_<name>_test.go, which adds
// it here: its pictures and the check of the demo test. A new page adds such a
// file and changes nothing else; screenshots.sh reads the names from the files.
type demoPage struct {
	// pictures are those scripts/screenshots.sh takes of the page. Each starts a
	// line of its own as {"name", "/path", …, which the script reads.
	pictures []pagePicture
	// check is what the demo test looks for on the page, nil for nothing.
	check func(d demoBrowser)
}

// pagePicture is a picture of a page: its name, the address it is taken at and
// what says that the page shows its data.
type pagePicture struct{ name, path, data string }

var demoPages []demoPage

// addPage is called from the init of a page's file, so the pages are in the
// order of the names of their files.
func addPage(p demoPage) { demoPages = append(demoPages, p) }

// picturePages are the pictures of all pages. Every route of the web app has one.
func picturePages() []pagePicture {
	var pictures []pagePicture
	for _, p := range demoPages {
		pictures = append(pictures, p.pictures...)
	}
	return pictures
}

// demoBrowser is the browser signed in to the demo.
type demoBrowser struct {
	b       *browsertest.Browser
	address string
}

// visit loads a page and waits until the script holds.
func (d demoBrowser) visit(path, what, script string) {
	d.b.Call("Page.navigate", map[string]any{"url": d.address + path})
	d.b.Until(what, script, time.Minute)
}

// keep takes a picture of the page at path, for who reads a failed run.
func (d demoBrowser) keep(path string) {
	name := strings.ReplaceAll(strings.Trim(path, "/"), "/", "-")
	if name == "" {
		name = "control-room"
	}
	d.b.Screenshot("demo-" + name + ".png")
}

// open visits a page and keeps a picture of it.
func (d demoBrowser) open(path, what, script string) {
	d.visit(path, what, script)
	d.keep(path)
}
