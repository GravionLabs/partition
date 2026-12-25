package flow

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// RefusedNoPictures is the reason of EventMergeRefused for a pull request that
// changes a path of Policy.Pictures and links no picture. From DefaultV12 on
// it counts as a review that asks for changes.
const RefusedNoPictures = "no_pictures"

// PicturesBranch is the branch pictures of a pull request are committed to. It
// is never merged.
const PicturesBranch = "partition/pictures"

// maxPictureFiles is how many of the changed paths a reason names.
const maxPictureFiles = 3

// PolicyPictures is implemented by a flow a policy may name paths to whose
// change needs pictures, see Policy.Pictures. A flow without it does not know
// the key.
type PolicyPictures interface {
	PolicyPictures()
}

// DefaultV12 is the flow "default" v12. Its merge carries the paths of the
// Touches: line of the accepted text, so the dispatcher leaves a protected path
// the line does not cover to a person. Else it decides like v11, unless the
// policy names paths whose change needs pictures: then every merge is asked for with
// these paths, and a pull request that changes one of them and links no picture
// is not merged but sent back to a fix session with that reason, like after a
// review that asks for changes.
type DefaultV12 struct{ DefaultV11 }

// Version implements Flow.
func (DefaultV12) Version() int { return 12 }

// Decide implements Flow.
func (f DefaultV12) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

// PolicyPictures implements PolicyPictures.
func (DefaultV12) PolicyPictures() {}

// pictures are the paths the merge asks pictures for.
func (d *decider) pictures() []string {
	if d.version < 12 {
		return nil
	}
	return slices.Clone(d.policy.Pictures)
}

// withoutPictures follows a merge refused for missing pictures: the approval
// does not hold, and a fix session is told why. It counts against the budget,
// which also ends a session that never adds them.
func (d *decider) withoutPictures(why string) Decision {
	d.st.Approved, d.st.Settled = "", ""
	dec := d.fix("- " + why + ". Take pictures of what the change shows, commit them to the branch " + PicturesBranch +
		", which is never merged, and never to the branch of the pull request, and link them in the description of the pull request by the name of that branch. " +
		"When nothing else is to change, push nothing to the branch of the pull request and name its head in your result\n")
	if h := dec.Handover(); h != nil {
		h.Reason += "; " + why
	}
	return dec
}

// NeedsPictures reports whether a changed file is one of the paths of
// Policy.Pictures: a path that ends in a slash holds every file below it, any
// other one the file of that name and, as a folder, every file below it.
func NeedsPictures(paths []string, file string) bool {
	return slices.ContainsFunc(paths, func(path string) bool {
		path = strings.TrimSuffix(path, "/")
		return path != "" && (file == path || strings.HasPrefix(file, path+"/"))
	})
}

// htmlComment is what the description of a pull request does not show.
var htmlComment = regexp.MustCompile(`(?s)<!--.*?(-->|$)`)

// LinksPicture reports whether the description of a pull request of repo links
// a picture on PicturesBranch of that repository. A link in a comment of HTML
// does not count.
func LinksPicture(repo, body string) bool {
	name := regexp.QuoteMeta(repo)
	link := regexp.MustCompile(`(?i)https://(github\.com/` + name + `/(blob|raw)|raw\.githubusercontent\.com/` + name + `)/(refs/heads/)?` +
		PicturesBranch + `/[^\s"'<>()\[\]?#]+\.(png|jpe?g|gif|webp)([\s"'<>()\[\]?#]|[.,;:!](\s|$)|$)`)
	return link.MatchString(htmlComment.ReplaceAllString(body, " "))
}

// MissingPictures says why a pull request of repo lacks pictures, or nothing
// when it does not: changed are the files it changes, a renamed one with both
// names, and body is its description.
func MissingPictures(repo string, number int, paths, changed []string, body string) string {
	var need []string
	for _, file := range changed {
		if NeedsPictures(paths, file) && !slices.Contains(need, file) {
			need = append(need, file)
		}
	}
	if len(need) == 0 || LinksPicture(repo, body) {
		return ""
	}
	more := ""
	if n := len(need) - maxPictureFiles; n > 0 {
		need, more = need[:maxPictureFiles], fmt.Sprintf(" and %d more", n)
	}
	for i, file := range need {
		// The reason becomes a comment and a part of a prompt: as code, and on
		// one line, a name is only text.
		need[i] = "`" + strings.ReplaceAll(strings.Trim(strconv.Quote(file), `"`), "`", "'") + "`"
	}
	return fmt.Sprintf("pull request #%d changes %s%s, which needs pictures, and links none on the branch %s",
		number, strings.Join(need, ", "), more, PicturesBranch)
}
