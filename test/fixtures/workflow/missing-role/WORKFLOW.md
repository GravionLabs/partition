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
    role: reviewer
    on:
      pr: done
roles:
  implementer:
    tier: standard
    prompt: Implement
---

# Implement

Do the work.
