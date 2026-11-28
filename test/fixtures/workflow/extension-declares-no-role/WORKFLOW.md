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
    prompt: Implement
---

# Implement

Do the work.
