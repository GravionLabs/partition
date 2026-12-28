package events

// SyncCommentDropped records that the comment about a SyncStopped is not
// written and never will be. It is of no item and has the key the record of a
// written one would have.
const SyncCommentDropped = "release.sync_comment_dropped"

// Why a comment was dropped: the code of a CommentDropped.
const (
	// DroppedClosed: the pull request is closed or merged, so nobody has to be
	// told.
	DroppedClosed = "closed"
	// DroppedForbidden: the code host refuses it, as for a missing permission.
	DroppedForbidden = "forbidden"
	// DroppedNotFound: the pull request or its repository is not there for the
	// app.
	DroppedNotFound = "not_found"
)

// CommentDropped is the payload of SyncCommentDropped.
type CommentDropped struct {
	Repo string `json:"repo"`
	Pull int    `json:"pull"`
	Code string `json:"code"`
	// Text is what the comment would have said.
	Text string `json:"text"`
}
