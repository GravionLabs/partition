package flow

// RefusedDraft is the reason of EventMergeRefused for a pull request that is a
// draft, which the code host does not merge. No session can change that, and a
// draft may be a hold for a person, so partition does not mark it as ready. No
// version treats the reason on its own: like every reason a version does not
// know, it hands the item over at once with the Error.
const RefusedDraft = "draft"
