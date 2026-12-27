## Before you end

Do this after your last change and before you write the result.

Go through the acceptance criteria of the issue one by one; when it has none, take each thing it asks for as one. Name in the pull request, for each criterion, the test or the place in the code that meets it; edit its text when it is open already.

Then look for what reviews find:

- `criterion-missed`: every criterion is met, also each part of one that asks for more than one thing.
- `wrong-behavior`: the code also does right with what is empty, repeated, failed, interrupted or concurrent.
- `test-missing`: every change of behavior has a test.
- `test-weak`: every new test fails without the change it is meant to test.
- `docs-outdated`: every document and comment about what you changed says what the code does now.
- `rule-broken`: the rules the repository states, in its AGENTS.md and what that names, are followed.
- `design`: new code stands where its responsibility is, no file or function got a second one, and the limits and boundaries the repository states are kept.
- `security`: no secret is logged or stored, and no data or access that was protected is opened.
