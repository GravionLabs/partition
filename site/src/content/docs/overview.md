---
title: How it works
description: The parts of partition and the way of an issue from ready to merged.
---

## The parts

| Part | What it does |
| :-- | :-- |
| Dispatcher, `partition dispatch` | reads GitHub, runs the flow of each issue, hands out jobs and merges approved commits |
| Store, Postgres | holds the event log, the state of each issue, the jobs and the leases |
| Worker, `partition worker` | takes jobs of its user and runs each as a session of Claude Code in a git worktree |

There is one dispatcher and one store. Workers run on as many machines as you like and reach the dispatcher over HTTPS, each with a token of its own.

## The way of an issue

1. An issue is **accepted** when it has the accept label and a ready mark for its current text, and nothing open blocks it.
2. A worker **implements** it on a branch and opens a pull request.
3. A second session **reviews** the exact commit.
4. When the review finds something, a session **fixes** it, and the new commit is reviewed again.
5. The dispatcher **merges** the approved commit once its checks are green.

When the budget of sessions is used up or something needs a decision, the issue is **handed over** to a person, with the reason as a comment. The person repairs what is needed and gives it back, or merges it.

Which steps run, with which model and which budget, is set per repository or label in the [configuration](/configuration). The rules in full are in [flows](/flow).

## Who gets a job

A worker gets a job only when

- the job belongs to its user, and the user may work on the repository,
- its tags cover the `needs:<tag>` labels of the issue,
- it has a free slot, and its account is not at its limit.

A worker sends a heartbeat every 30 seconds. When it stops answering for two minutes, the lease ends, the session can run on another worker, and a result of the old one is refused.

## Security

- Workers trust only the certificate of the dispatcher whose fingerprint they know.
- Tokens of workers are stored as hashes only and never logged.
- A session runs with the rights of the `gh` and `claude` login of its machine. Use partition only for repositories whose issues you trust.
- No label and no comment on GitHub approves a commit.
