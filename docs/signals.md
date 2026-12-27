# Signals from operation

An error that only shows while a product runs can become an issue of its repository. partition receives nothing for this and opens no address: a workflow of the product reads a report of its error tracker and writes a [signal issue](../GLOSSARY.md#signal-issue). The issue is not accepted. partition leaves it alone until a person gives it the [ready mark](github-app.md#the-ready-mark), and it is not triaged, since its author is a bot.

The example is in [`deploy/signals/`](../deploy/signals/). It is no workflow of partition, and no product for error tracking is needed for it.

| File | What it is |
| :-- | :-- |
| [`signals.yml`](../deploy/signals/signals.yml) | the workflow, one run a day |
| [`signals.mjs`](../deploy/signals/signals.mjs) | reads the report and writes the issues; Node.js with its standard library |
| [`rules.mjs`](../deploy/signals/rules.mjs) | the rules below |

## Take it over

1. Copy `signals.yml` to `.github/workflows/` of the product, and both `.mjs` files to `.github/signals/`.
2. Adapt the step `Fetch the report`: whatever your tracker offers, write the [report](#the-report) to `$RUNNER_TEMP/report.json`. The example asks an address of the secret `SIGNALS_REPORT_URL` with the token `SIGNALS_REPORT_TOKEN`.
3. Set the variable `SIGNALS_TRACKER_URL` to the `https` address of your tracker. Without it no issue links a report.
4. In a private repository add `contents: read` to the permissions, for the checkout. Keep `issues: write` the only right to write.
5. Read what [personal data](#personal-data) a report can hold, and make the adapter give code identifiers only.

## The report

A JSON file with a list `errors`. `type` and at least one frame with a `file` are needed, everything else may be missing.

```json
{
  "errors": [
    {
      "type": "TypeError",
      "frames": [
        {"file": "src/cart/total.ts", "function": "sum", "line": 42},
        {"file": "src/cart/page.ts", "function": "CartPage.render", "line": 17}
      ],
      "version": "1.4.0",
      "count": 12,
      "first_seen": "2026-12-20T08:00:00Z",
      "last_seen": "2026-12-27T09:30:00Z",
      "link": "https://errors.example.com/reports/8f3a",
      "message": "read for the check for security flaws, never written",
      "security": false
    }
  ]
}
```

`file` is a path in the repository. Build the report from the source, not from a bundle: an absolute path or a URL is left out.

## Rules

- **Fingerprint.** The first line of the issue holds a hash of the type of the error and the places in the code it passed: file and function, and the line only where no function is named, since a line moves with every edit above it.
- **One issue per fingerprint.** While one is open, nothing is written; the issue gets no comment either. Closed as not planned or as a duplicate, the error stays declined. Closed as completed, only a version later than that of the issue opens a new one. Without a version in either, none is opened.
- **Limits.** At most 3 new issues a day, one run a day, and none while 10 signal issues are open. The most frequent errors come first; the others come on a later day.
- **Which issues count.** Those of `github-actions[bot]` with the mark in their first line. A text of anybody else with such a line does not count. Keep that line when you edit an issue.
- **Nothing is released.** The workflow sets no label and no ready mark, and its only right is to write issues. Who accepts the error reads the issue first and adds what a delivery needs.

## Security flaws

An error that looks like a security flaw goes into no public issue: one the report marks with `"security": true`, one whose type, file or function names something like sign-in, permission, injection or cryptography, and one whose message says such a thing. The log of the run only counts them: look in the error tracker. A private repository gets them like other errors. It stays as it is when the repository is made public later: look at these issues before that.

The check is a guess and misses flaws. Mark them in the adapter where your tracker knows.

## Personal data

An error report can hold names, e-mail addresses, user and session identifiers, IP addresses, host names and user names in file paths, URLs with query parameters, request bodies and headers with tokens, values of variables in a stack trace, and an error message that quotes what a user typed. Feedback is free text and can hold any of these, and more about the person or about others.

In a public repository an issue is seen by everybody: it is indexed by search engines, sent by mail to watchers and copied by anyone who reads the API, and editing or deleting it does not reach those copies. In a private repository its collaborators see it, and once it is accepted the sessions read it, so it goes to the provider of the model.

So the issue holds these fields and nothing else: type of the error; file, function and line; version; count; first and last time seen; and the link to the report in the error tracker, which shows it only to who may see it. The message of an error and the text of feedback never go into an issue, and no setting changes this.

A field must also have the shape of what it names, or it is left out: a type and a function are identifiers, a file is a relative path outside a home folder, a version is numbers with an optional pre-release, and a link leads below `SIGNALS_TRACKER_URL` without query or fragment. What looks like a token, an IP address or an e-mail address is left out too.

A shape cannot tell a name from an identifier. An adapter that puts a user's name, a tenant or an identifier of a session into a type, a function or a path publishes it: give the workflow what comes from your code only.
