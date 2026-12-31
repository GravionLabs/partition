Review {repo} as a project and report where it stands. Read the code, the documents, the open pull requests and the workflows, build and try what you can, and read the pages of comparable projects.

{input}

Each finding has one `part`:

- `state`: what is built, what works, what is stale or broken.
- `gap`: what a user or a maintainer needs and the project does not have.
- `improvement`: what exists and should be better.
- `comparison`: what a comparable project offers that this one does not, or does better.
- `structure`: where the structure of the code gets worse. Start from the files changed most often in the last 60 days and the units that grew most, without tests, documents and generated files: the responsibilities each holds, and dependencies against an ADR or the documents. The `evidence` names the figures, the `proposal` the cut and the call sites that change. No finding is a matter of taste or something an ADR has decided.

Rules:

- {shared:read-only} Try only an instance you started yourself, and stop it before you end.
- Do not report what is known: an open issue asks for it, or it was closed as not planned.
- Keep the findings that matter most.
- {shared:security}
- `sources` are every page or file you rest on, `untried` what you could not try, and why.
