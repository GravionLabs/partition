# Documents and the site, for agents

- A feature is documented on the page of its subject, such as `docs/queue.md` or `docs/web-app.md`, not in `docs/running.md`, which only leads from nothing to a running instance and links to the other pages.
- Name machines by role, `server` and `laptop`, never by host name.
- The workflow diagram of the site is `site/src/components/Workflow.astro`. It changes with the steps of the default flow, by hand.
- `site/pages.mjs` lists the files of `docs/` that are published. `npm test` and `npm run build` in `site/` check the site.
