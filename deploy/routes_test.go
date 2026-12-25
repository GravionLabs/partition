package deploy

import (
	"regexp"
	"strings"
	"testing"
)

// matcherPaths are the paths of the routes that have a matcher in place of a
// path, by its name; the last part stands for any.
var matcherPaths = map[string]string{"taskPages": "tasks", "flowPage": "flows/:name", "settingsPages": "settings/:page"}

var routeEntry = regexp.MustCompile(`\b(path|matcher): *(?:'([^']*)'|([A-Za-z]+))`)

// routesWithoutPicture names the routes of the source that no page of the
// pictures opens.
func routesWithoutPicture(source string, paths []string) []string {
	_, routes, _ := strings.Cut(source, "export const routes")
	var missing []string
	for _, m := range routeEntry.FindAllStringSubmatch(routes, -1) {
		route := m[2]
		if m[1] == "matcher" {
			var known bool
			if route, known = matcherPaths[m[3]]; !known {
				missing = append(missing, "matcher "+m[3])
				continue
			}
		} else if route == "**" {
			continue
		}
		parts := strings.Split(route, "/")
		pattern := "^"
		for _, part := range parts {
			if strings.HasPrefix(part, ":") {
				pattern += "/[^/]+"
			} else {
				pattern += "/" + regexp.QuoteMeta(part)
			}
		}
		matched := false
		for _, path := range paths {
			matched = matched || regexp.MustCompile(pattern+"$").MatchString(path)
		}
		if !matched {
			missing = append(missing, "/"+route)
		}
	}
	return missing
}

func TestEveryRouteHasAPicture(t *testing.T) {
	var paths []string
	for _, p := range picturePages {
		paths = append(paths, p.path)
	}
	source := readFile(t, "../web/src/app/app.routes.ts")
	if missing := routesWithoutPicture(source, paths); len(missing) > 0 {
		t.Errorf("routes without a picture: %v; add them to picturePages and scripts/screenshots.sh", missing)
	}
	// The test sees a new route, also one with a matcher it does not know.
	more := source + "{ path: 'new-page' }, { matcher: newPages }, { path: 'items/:owner' }"
	if got := strings.Join(routesWithoutPicture(more, paths), " "); got != "/new-page matcher newPages /items/:owner" {
		t.Errorf("of added routes: %q", got)
	}
}

// Every picture of the pages is committed.
func TestEveryPictureIsCommitted(t *testing.T) {
	for _, name := range files(t) {
		readFile(t, "../docs/images/"+name)
	}
}
