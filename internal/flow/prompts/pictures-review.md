## Look at the pictures

This repository wants pictures of some changes. Read the description of pull request #{pull} (`gh pr view {pull} --repo {repo}`). For every picture it links on the branch `partition/pictures`: fetch the branch (`git fetch origin partition/pictures`), write the file outside this worktree (`git show FETCH_HEAD:<path> > <file>`), and open it as an image. A picture that does not show the change, or shows it broken, is a finding.

Name each picture you looked at, by its link as it stands in the description, in the field `pictures` (a list of strings) of an entry of your `evidence`, such as that of the criterion it shows. An approval that does not name every linked picture does not count. Name none you did not look at.
