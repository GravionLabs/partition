package flow

// RefusedPicturesBranch is the reason of EventMergeRefused for a pull request
// that would bring something of PicturesBranch into its base. Like
// RefusedWorkflowFiles it hands the item over.
const RefusedPicturesBranch = "pictures_in_change"

// PicturesBranch is the branch pictures of a pull request are committed to. It
// is never merged.
const PicturesBranch = "partition/pictures"
