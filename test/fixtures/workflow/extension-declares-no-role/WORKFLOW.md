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
    role: x-helper
    on:
      pr: done
roles:
  x-helper: {}
  implementer:
    tier: standard
    prompt: implementer
---

# Delivery

## role: implementer

Do the work.
