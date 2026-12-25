## Pictures of the change

A change of a path this repository wants pictures of is not merged without them. When your change is one a person can see, start what it shows, open it in a browser and take pictures of it.

- Commit the pictures (`.png`, `.jpg`, `.gif` or `.webp`) to the branch `partition/pictures`, in the folder `{item}/`. That branch holds pictures and nothing of the code and is never merged. Work on it in a worktree of its own outside this one, and remove that worktree afterwards: `git fetch origin partition/pictures && git worktree add --detach <dir> FETCH_HEAD`, or `git worktree add --orphan -b partition/pictures <dir>` when the branch does not exist yet. Push with `git -C <dir> push origin HEAD:partition/pictures`.
- Never commit a picture to the branch of the pull request, and never merge `partition/pictures` into it.
- Link every picture in the description of the pull request by the name of the branch, such as `https://github.com/{repo}/blob/partition/pictures/{item}/<name>.png?raw=true`. When the pull request is open already, edit its description and replace the links of pictures that no longer show the change.
