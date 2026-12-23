## 2026-12-23 An account of a provider could keep its role with a password of its own

- Hypothesis: baseline
- Source: issue #185, `deploy/keycloak_standin_test.go` with Keycloak 26.8.4
- Observation: Keycloak gives and takes the role of a group only at a sign-in through the provider. An account made by such a sign-in can get a password, and a sign-in with it would not ask the provider again. The criterion "who has left the group has the role no longer after the next sign-in" would then not hold.
- Consequence: the provider step marks these accounts with a role and denies them the password form; the sign-in against the stand-in tests it.
- Issues: #185
