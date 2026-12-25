package flow

import (
	_ "embed" // for the prompts of the pictures
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// RefusedNoPictures is the reason of EventMergeRefused for a pull request that
// changes a path of Policy.Pictures and links no picture. From DefaultV12 on
// it counts as a review that asks for changes.
const RefusedNoPictures = "no_pictures"

// RefusedPicturesUnseen is the reason of EventMergeRefused for a pull request
// that needs pictures and links one the approval does not name. The approval
// does not count.
const RefusedPicturesUnseen = "pictures_unseen"

// RefusedPicturesBranch is the reason of EventMergeRefused for a pull request
// that would bring something of PicturesBranch into its base. Like
// RefusedWorkflowFiles it hands the item over in every version.
const RefusedPicturesBranch = "pictures_in_change"

// BrowserTag is the tag a worker needs for a session that takes or looks at
// pictures.
const BrowserTag = "browser"

// picturesPrompt is added to the prompt of every implement and fix session of
// an item whose policy names paths that need pictures, picturesReview to that
// of its reviews. Like checkPrompt they are no part of the policy.
//
//go:embed prompts/pictures.md
var picturesPrompt string

//go:embed prompts/pictures-review.md
var picturesReview string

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

// DefaultV13 is the flow "default" v13. It decides like v12, unless the policy
// names paths whose change needs pictures: then its implement, review and fix
// jobs require a worker with BrowserTag and are told about the pictures, and an
// approval counts only when it names every picture the pull request links.
type DefaultV13 struct{ DefaultV12 }

// Version implements Flow.
func (DefaultV13) Version() int { return 13 }

// Decide implements Flow.
func (f DefaultV13) Decide(item Item, ev Event, policy Policy) Decision {
	return decideDefault(f.Version(), item, ev, policy)
}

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

// needsPictures says whether the sessions and reviews of the item are about
// pictures: from v13 on, for a policy that names paths whose change needs them.
func (d *decider) needsPictures() bool { return d.version >= 13 && len(d.policy.Pictures) > 0 }

// requiredTags are the tags a worker needs for a session of the role: those of
// the item, and BrowserTag for a session that takes or looks at pictures.
func (d *decider) requiredTags(role string) []string {
	if !d.needsPictures() || (role != RoleImplement && role != RoleReview && role != RoleFix) ||
		slices.Contains(d.st.RequiredTags, BrowserTag) {
		return d.st.RequiredTags
	}
	return append(slices.Clone(d.st.RequiredTags), BrowserTag)
}

// reviewPictures tells a review to look at the pictures and name them, and the
// second one why the first did not count.
func (d *decider) reviewPictures(replace *strings.Replacer) string {
	if !d.needsPictures() {
		return ""
	}
	text := "\n" + replace.Replace(strings.TrimSpace(picturesReview)) + "\n"
	if d.st.Unseen != "" {
		text += "\nA review approved this pull request before, and that did not count: " + d.st.Unseen +
			". If yours does not count either, a person has to look.\n"
	}
	return text
}

// looked are the pictures the merge holds the description of the pull request
// against. Nil asks for no such comparison; an approval that names none gives an
// empty list, which does.
func (d *decider) looked() []string {
	if !d.needsPictures() {
		return nil
	}
	return append([]string{}, d.st.Looked...)
}

// unseenPictures follows a merge refused because the approval did not name
// every picture: it approves nothing, the review runs once more, and the second
// such approval without a verdict changes in between hands the item over.
func (d *decider) unseenPictures(why string) Decision {
	d.st.Approved, d.st.Settled = "", ""
	if first := d.st.Unseen; first != "" {
		return d.handover(CodeCriteriaUnproven, fmt.Sprintf("two reviews approved #%d without naming every picture; first: %s; then: %s",
			d.st.Pull, first, why))
	}
	d.st.Unseen = why
	return d.review()
}

// NamedPictures are the pictures the evidence of a verdict names in the fields
// pictures of its entries, each by its path on PicturesBranch. Evidence of
// another shape names none.
func NamedPictures(evidence json.RawMessage) []string {
	var entries []json.RawMessage
	if json.Unmarshal(evidence, &entries) != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		var e struct {
			Pictures []json.RawMessage `json:"pictures"`
		}
		if json.Unmarshal(entry, &e) != nil {
			continue
		}
		for _, raw := range e.Pictures {
			var link string
			if json.Unmarshal(raw, &link) != nil {
				continue
			}
			if name := picturePath(link); name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// picturesPrefix is what stands before the path of a picture in a link. It is
// searched in the link itself: lowercasing a name can change its length.
var picturesPrefix = regexp.MustCompile(`(?i)` + regexp.QuoteMeta(PicturesBranch+"/"))

// picturePath is the path on PicturesBranch a link, or a path, names.
func picturePath(link string) string {
	link = strings.TrimSpace(link)
	link, _, _ = strings.Cut(link, "?")
	link, _, _ = strings.Cut(link, "#")
	if at := picturesPrefix.FindStringIndex(link); at != nil {
		link = link[at[1]:]
	}
	link = strings.Trim(link, "/<>()`\"'")
	if path, err := url.PathUnescape(link); err == nil {
		return path
	}
	return link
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
func LinksPicture(repo, body string) bool { return len(linkedPictures(repo, body)) > 0 }

// linkedPictures are the pictures LinksPicture looks for, each by its path on
// PicturesBranch.
func linkedPictures(repo, body string) []string {
	name := regexp.QuoteMeta(repo)
	link := regexp.MustCompile(`(?i)https://(?:github\.com/` + name + `/(?:blob|raw)|raw\.githubusercontent\.com/` + name + `)/(?:refs/heads/)?` +
		PicturesBranch + `/([^\s"'<>()\[\]?#]+\.(?:png|jpe?g|gif|webp))(?:[\s"'<>()\[\]?#]|[.,;:!](?:\s|$)|$)`)
	var found []string
	for _, m := range link.FindAllStringSubmatch(htmlComment.ReplaceAllString(body, " "), -1) {
		if path := picturePath(m[1]); !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	return found
}

// MissingPictures says why a pull request of repo may not be merged for its
// pictures, or nothing when it may: changed are the files it changes, a renamed
// one with both names, body is its description and looked are the pictures the
// approval names. The reason is RefusedNoPictures when it links none, else
// RefusedPicturesUnseen when it links one that was not looked at; with looked
// nil that is not asked.
func MissingPictures(repo string, number int, paths, changed []string, body string, looked []string) (reason, why string) {
	var need []string
	for _, file := range changed {
		if NeedsPictures(paths, file) && !slices.Contains(need, file) {
			need = append(need, file)
		}
	}
	if len(need) == 0 {
		return "", ""
	}
	linked := linkedPictures(repo, body)
	if len(linked) == 0 {
		return RefusedNoPictures, fmt.Sprintf("pull request #%d changes %s, which needs pictures, and links none on the branch %s",
			number, quotedFiles(need), PicturesBranch)
	}
	if looked == nil {
		return "", ""
	}
	unseen := slices.DeleteFunc(linked, func(path string) bool { return slices.Contains(looked, path) })
	if len(unseen) == 0 {
		return "", ""
	}
	return RefusedPicturesUnseen, fmt.Sprintf("the approval of pull request #%d names not every picture it links, among them %s",
		number, quotedFiles(unseen))
}

// quotedFiles names up to maxPictureFiles of the files. The text becomes a
// comment and a part of a prompt: as code, and on one line, a name is only text.
func quotedFiles(files []string) string {
	more := ""
	if n := len(files) - maxPictureFiles; n > 0 {
		files, more = files[:maxPictureFiles], fmt.Sprintf(" and %d more", n)
	}
	quoted := make([]string, len(files))
	for i, file := range files {
		quoted[i] = "`" + strings.ReplaceAll(strings.Trim(strconv.Quote(file), `"`), "`", "'") + "`"
	}
	return strings.Join(quoted, ", ") + more
}
