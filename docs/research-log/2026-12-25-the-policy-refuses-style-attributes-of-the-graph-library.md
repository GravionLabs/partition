## 2026-12-25 The content security policy refuses two style attributes of the graph library

- Hypothesis: baseline
- Source: the page of an item with `@gravionlabs/helix-flow` 23.18.1 and `@foblex/flow` 19.5 in the demo, Chrome, a `securitypolicyviolation` listener, 2026-12-25; the branch of #378
- Observation: the policy refuses `style-src-attr` in two places of `@foblex/flow`: the static host style `display: none;` of `f-connection-marker-arrow`, and the `style="display: unset"` of the arrow markers it writes through `innerHTML`. The diagram and its arrowheads are drawn as without the refusals. The unit tests in jsdom send no policy and see neither.
- Consequence: the policy stays as it is. The console of the page of an item reports the refusals until the library sets these styles through CSSOM. A browser test that calls `NoPolicyViolation` on a page with a diagram would fail.
- Issues: #378
