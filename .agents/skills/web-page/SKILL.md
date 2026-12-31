---
name: web-page
description: >
  How to change a page of the web app in web/: start from the components of
  Helix and keep to the content security policy. Use for any change of markup
  or styles in web/.
---

The rules are in [web.md](../../../docs/agents-md-refs/web.md).

## Start from Helix

[docs/STYLEGUIDE.md](../../../docs/STYLEGUIDE.md) names the component for each use. Before writing markup or styles, look for a component or a whole view that does it in the [docs](https://gravionlabs.github.io/helix/) and the [demo](https://gravionlabs.github.io/helix/demo/). They show the latest Helix; what the app has is in `web/node_modules/@gravionlabs/` after `npm ci`.

A list of records is an `app-grid` (`web/src/app/grid/`): the page gives columns, rows and the templates of cells and filters, and sets no theme, nonce or focus rule itself.

## Keep to the content security policy

The policy is `Policy` in `internal/web/web.go`: no inline script, and styles only from the app's own files or a `<style>` element with the nonce of the response.

- No `style="…"` attribute in a template, and no `setAttribute('style', …)`: use a class in the `styles` of the component. A component that brings static `style` attributes is blocked too.
- `npm start` does not send the policy. `scripts/screenshots.sh <page>` shows a page as the binary serves it.

## Look at it

Look at the changed page, light and dark, wide and at 400 pixels: nothing is cut off or scrolls sideways, and it looks like the pages of Helix or of the app that do the same kind of thing. A new page adds its file `deploy/page_<name>_test.go`.
