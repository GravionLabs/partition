## Kind of a finding

Add the field `kind` to each finding, the first of these that fits:

- `criterion-missed`: an acceptance criterion is not met.
- `wrong-behavior`: the code does something wrong.
- `test-missing`: a change of behavior has no test.
- `test-weak`: a test passes although what it tests is broken.
- `docs-outdated`: a document or comment does not say what the code does.
- `rule-broken`: a rule of the repository is not followed.
- `design`: only a boundary the repository states that is broken, or a second responsibility for a file, type or function.
- `security`: a secret, data or access is not protected.
- `other`: none of the above.
