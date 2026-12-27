# Replay

A replay delivers closed issues of a sandbox repository again, each from the commit it started from. partition marks the repository and checks the set of issues; it does not start a replay yet.

## Mark a sandbox

```sh
partition settings repo set acme/sandbox --sandbox on --by alice    # off ends it
```

The default is `off`. In the web app only an admin changes the mark, in the settings of the repository. No other repository can be in a set.

## The set

A replay set is a YAML file with a name, one repository and 1 to 20 issues:

```yaml
name: first-set
repository: acme/sandbox
issues:
  - number: 12
    commit: 3f786850e387550fdab836ed7e6dc881de23001b
  - number: 15
    commit: 89e6c98d92887913cadf06b2adb97f26cde4849b
```

| Key | Meaning |
| :-- | :-- |
| `name` | the name of the set; required |
| `repository` | `owner/name` of the sandbox; required |
| `issues` | 1 to 20 entries; an issue is named once |
| `issues[].number` | the number of a closed issue |
| `issues[].commit` | the full id, 40 hex digits, of the commit the issue started from |

A file with an unknown key, a short commit or an issue named twice is refused, and the message names the place in it.

## Check a set

```sh
partition replay check set.yaml --config partition.yaml
```

The command needs the database of `PARTITION_DATABASE_URL` and the GitHub App, which `--config` or `PARTITION_GITHUB_APP_ID` and `PARTITION_GITHUB_APP_KEY_FILE` name. It refuses a set whose repository partition does not have or has not marked as a sandbox. It then reads every issue and commit and names each fault: an issue that does not exist, is open or is a pull request, and a commit the repository does not have. It ends with 0 only for a set without a fault. It writes nothing, neither to GitHub nor to the store.
