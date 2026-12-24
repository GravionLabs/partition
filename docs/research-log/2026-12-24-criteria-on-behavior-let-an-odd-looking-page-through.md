## 2026-12-24 Criteria on behavior alone let an odd-looking page through

- Hypothesis: baseline
- Source: the page Settings of the web app on `release/next` (`web/src/app/settings/`), looked at by the owner on 2026-12-24
- Observation: the page passed every criterion and test of its issue and still looked like no other settings page of our apps. No criterion and no rule asked for a component of Helix to be looked for, or for the page to be looked at; its styles are its own, and nobody saw it before the merge.
- Consequence: `AGENTS.md` has two rules for work in `web/`, the skill `.agents/skills/web-page/` has the steps, and the pictures of the app now include Settings. A rule is not a check: whether the look is right stays a judgment of a person.
- Issues: #90, #392
