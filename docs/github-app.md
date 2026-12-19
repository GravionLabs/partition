# GitHub as an event source

`partition dispatch` is the only process of the study that reads GitHub for work, package [`internal/github`](../internal/github/). It reads with installation tokens of the GitHub App `gravionlabs-deliver`. Its only write is the handover of an item ([flow.md](flow.md)). The owner's login is never used.

## Settings of the app

| Setting | Value |
| :-- | :-- |
| Repository permissions, read | Metadata, Contents, Issues, Pull requests, Checks, Actions, Commit statuses |
| Repository permissions, write | Issues, for the handover |
| Subscribed events | Issues, Issue comment, Pull request, Check suite, Check run |
| Webhook URL | `https://<public host>/webhooks/github`, only once an ingress is open (ADR 0004) |
| Webhook content type | `application/json` |
| Webhook secret | the content of `github.webhook_secret_file` |

The app must be installed on every configured repository and on every repository a `Requires:` line names.

A token is limited to one repository and to read permissions, and is replaced 10 minutes before it expires. The handover uses a second token of the repository that may write issues and nothing else. App id and key file come from the machine configuration of the deliver loop, `~/.config/gravionlabs/deliver.json` (`XDG_CONFIG_HOME` is honored):

```json
{ "app": { "appId": "123456", "keyFile": "~/.config/gravionlabs/deliver-app.pem" } }
```

`DELIVER_APP_ID` and `DELIVER_APP_KEY_FILE` come first. A `keyCommand` of the loop is not supported.

## Configuration

```json
{
  "github": {
    "repositories": ["GravionLabs/delivery-sandbox"],
    "webhook_secret_file": "/home/me/.config/gravionlabs/webhook.secret",
    "reconcile": "5m"
  }
}
```

| Field | Meaning |
| :-- | :-- |
| `repositories` | the repositories read; a delivery of another one is acknowledged and ignored |
| `webhook_secret_file` | a file with mode 0600. Without it the dispatcher runs reader-only and serves no webhook endpoint |
| `reconcile` | the interval of the reader, default 5 minutes; set it lower in reader-only operation. `--reconcile` overrides it |

## Events

Source `github` for both paths, so the same change is one event.

| Type | Key | When |
| :-- | :-- | :-- |
| `item.accepted` | `<repo>#<n>/ready/<body sha256>` | open, labeled `ready`, the ready mark holds, no open blocker, every `Requires:` line met |
| `item.withdrawn` | `<repo>#<n>/withdrawn/<body sha256 of the acceptance>` | an accepted item is closed, loses the label or its mark no longer holds the body |
| `pull_request.opened` | `<repo>#<pr>/head/<commit>` | the first head of a pull request the log sees |
| `pull_request.head_changed` | `<repo>#<pr>/head/<commit>` | every later head |
| `pull_request.merged` | `<repo>#<pr>/merged` | |
| `pull_request.closed` | `<repo>#<pr>/closed/<commit>` | closed without a merge |
| `checks.completed` | `<repo>#<pr>/checks/<commit>/<success or failure>` | every check suite of the head with check runs has completed |

- **The ready mark** is checked as `ready-mark.mts verify` of GravionLabs/skills does: the last comment that starts with `<!-- ready: sha256=… -->`, by an owner, member or collaborator with write access, holds the SHA-256 of the body with LF line endings.
- **Required tags** of an item's jobs are its `needs:<tag>` labels, in `required_tags` of `item.accepted`.
- **The item of a pull request** is `Closes #<n>` in its body, else its branch `<type>/<n>-<slug>`. A pull request from a fork belongs to no item.
- A blocker added after the acceptance does not withdraw it.
- The same text accepted again after a withdrawal gives no new event ([research log](research-log.md)).
- Checks are check suites; a commit status alone gives no `checks.completed`. `PullState` returns both.

## The two paths

- **Webhook** `POST /webhooks/github`: the `X-Hub-Signature-256` HMAC is checked first; a wrong or missing one is 401. An item and checks are read again from the API, a pull request event is taken from the payload. A failed read or append is 500. GitHub does not resend a failed delivery by itself; the reader makes up for it.
- **Reader**: once at start and every interval it lists the open issues labeled `ready` and the open pull requests, looks again at accepted items and open pull requests the lists no longer hold, and reads the check suites of each open head. Every read is conditional (ETag per route and token); a 304 costs no quota and uses the cached answer.

A rate limit answer blocks its quota until the reset: nothing is sent before it, and the reader continues then. Every 10 minutes the dispatcher logs the calls and 304s per route and token, and the new and duplicate events per path.

## The handover

`Handover(item, reason)` adds the label `agent:handover` to the issue and one comment with the reason. A label added twice changes nothing, so a retry after a failed comment adds no second label. `Mirror` writes nothing: an issue has no status.

## The code host

`PullState(repo, pr)` returns state, head commit, mergeable state and the check runs and commit statuses in one GraphQL query. It fails when the checks are more than 100 or belong to another commit than the head.
