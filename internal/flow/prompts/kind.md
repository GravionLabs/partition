## Kind of a finding

Add the field `kind` to each finding, also when the shape you were given elsewhere does not name it. Take the first of these that fits:

- `criterion-missed`: an acceptance criterion of the issue is not met.
- `wrong-behavior`: the code does something wrong.
- `test-missing`: a change of behavior has no test.
- `test-weak`: a test passes although what it is meant to test is broken.
- `docs-outdated`: a document or comment does not say what the code does.
- `rule-broken`: a rule of the repository is not followed.
- `design`: one of two cases only: a limit or boundary the repository states is broken, or a file, type or function got a second responsibility.
- `security`: a secret, data or access is not protected.
- `other`: none of the above.
