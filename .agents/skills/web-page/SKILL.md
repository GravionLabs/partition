---
name: web-page
description: >
  How to change the web app in web/: its rules, the components of Helix and the
  content security policy. Use for any change in web/.
---

## Rules

- Follow [docs/STYLEGUIDE.md](../../../docs/STYLEGUIDE.md) and the base guide it names. When Helix lacks something, say so in the pull request instead of copying it.
- Before a commit, run `npm run lint` and `npm test` in `web/`.
- `go build` embeds the web app only when it was built before (`npm ci && npm run build` in `web/`).
- The `@gravionlabs/helix-*` packages are pinned to one version and updated together.

## Start from Helix

The style guide names the component for each use. Before writing markup or styles, look for a component or a whole view that does it in the [docs](https://gravionlabs.github.io/helix/) and the [demo](https://gravionlabs.github.io/helix/demo/). They show the latest Helix; what the app has is in `web/node_modules/@gravionlabs/` after `npm ci`.

## Keep to the content security policy

The policy is `Policy` in `internal/web/web.go`: no inline script, and styles only from the app's own files or a `<style>` element with the nonce of the response.

- No `style="…"` attribute in a template, and no `setAttribute('style', …)`: use a class in the `styles` of the component. A component that brings static `style` attributes is blocked too.
- `npm start` does not send the policy. `scripts/screenshots.sh <page>` shows a page as the binary serves it.

## Look at it

Look at the changed page, light and dark, wide and at 400 pixels: nothing is cut off or scrolls sideways, and it looks like the pages of Helix or of the app that do the same kind of thing.
