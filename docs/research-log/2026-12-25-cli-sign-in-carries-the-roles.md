## 2026-12-25 The sign-in of the command line carries every role of a person

- Hypothesis: baseline
- Source: #715; `deploy/keycloak/realm-partition.json` (the clients `partition-web` and `partition-cli`) and `internal/webauth` at the branch of #715
- Observation: `partition login` keeps a sign-in in a file on the machine, and its access tokens carry the roles of the person. A session runs with the login of its worker, so where a person signed in on that machine it could read the file and write with those roles.
- Consequence: a change of a prompt is refused for a token that names another client than the web app. The other writes of a person are unchanged and take the sign-in of the command line, as the MCP server needs them. A provider that names no client in its tokens gets no such refusal. Not tried against a running Keycloak.
- Issues: #715
