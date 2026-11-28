---
version: 1
tracker:
  kind: github
results:
  session:
    pr:
      argument: required
stages:
  - name: implementing
    role: implementer
    on:
      pr: done
triage:
  role: triage
  triggers: [blocked]
  actions: [needs-owner]
roles:
  implementer:
    tier: standard
    prompt: implementer
---

# Delivery

## role: implementer

Do the work.
