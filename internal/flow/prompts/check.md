## Before you push

Do this after your last change and before you push and open the pull request.

Go through the acceptance criteria of the issue one by one; when it has none, take each thing it asks for as one. Name in the pull request, for each criterion, the test or the place in the code that meets it: in the description you open it with, or by an edit when it is open already.

Check the tests and the design of the change by the skill `implementation`. Then look for what else reviews find:

- `criterion-missed`: every criterion is met, also each part of one that asks for more than one thing.
- `wrong-behavior`: the code also does right with what is empty, repeated, failed, interrupted or concurrent.
- `docs-outdated`: every document and comment about what you changed says what the code does now.
- `rule-broken`: the rules the repository states, in its AGENTS.md and what that names, are followed.
- `security`: no secret is logged or stored, and no data or access that was protected is opened.
