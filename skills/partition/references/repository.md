# Add a repository

On the machine of the dispatcher, with `PARTITION_DATABASE_URL` set ([repositories and labels](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#repositories-and-labels)). `--by` names the user who makes the change.

## Before

Look, and ask the person for what is open:

```sh
partition settings repo show
partition settings labels
```

- The owner and name of the repository, the branch the work is meant for, and the user of the repository, whose workers take the jobs that [belong to nobody else](https://github.com/GravionLabs/partition/blob/main/docs/items.md#whom-an-item-belongs-to).
- The GitHub App is [installed](https://github.com/GravionLabs/partition/blob/main/docs/github-app.md#create-your-app) on the repository. The person does that on GitHub.
- A worker of that user runs, and the `gh` login of its machine may push to the repository.

## Steps

1. Add it. It starts switched off.

   ```sh
   partition settings repo add <owner/repo> --base <branch> --user <name> --by <user>
   ```

2. Let the workers of the user take its jobs.

   ```sh
   partition user grant <name> <owner/repo>
   ```

3. [Check what it lacks](https://github.com/GravionLabs/partition/blob/main/docs/running.md#check-a-repository); it changes nothing, so it needs no yes. Fix each required line that is not `yes` first, and tell the person the advice.

   ```sh
   partition repo check --config <partition.yaml> <owner/repo>
   ```

   For a missing `AGENTS.md` or gate, `partition task start onboard <owner/repo>` opens a pull request with them, which the person merges ([onboard a repository](https://github.com/GravionLabs/partition/blob/main/docs/tasks.md#onboard-a-repository)); ask first.

4. Switch it on. From now on its accepted issues are delivered and merged without a person.

   ```sh
   partition settings repo on <owner/repo> --by <user>
   ```

5. Check with `partition settings repo show <owner/repo>`. An issue is delivered only once a person [marked it as ready](https://github.com/GravionLabs/partition/blob/main/docs/items.md#mark-an-issue-as-ready).

Change keys with `partition settings repo set <owner/repo> --base <branch> --by <user>`; every key is [listed](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#repositories-and-labels). The labels `partition:auto`, `partition:plan` and `partition:proposal` had names with `agent:`, which count too until `partition labels rename --end <owner/repo> --by <user>`; `partition labels rename <owner/repo> --by <user>` renames them on GitHub first, and `--back` returns ([steps](https://github.com/GravionLabs/partition/blob/main/docs/updating.md#the-old-names-of-the-labels)) ([old names](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#the-old-names-of-the-labels)). A running dispatcher takes a new `--release` section within seconds, without a restart. `partition settings repo off <owner/repo> --by <user>` accepts nothing new and lets items in work go on.

## Remove a repository

For one added by mistake or no longer wanted ([repositories and labels](https://github.com/GravionLabs/partition/blob/main/docs/configuration.md#repositories-and-labels)). Switch it off, wait until nothing of it is in work, then:

```sh
partition settings repo remove <owner/repo> --by <user>
```

A refusal names what is open. The history stays. An admin can also add and remove repositories in the [web app](https://github.com/GravionLabs/partition/blob/main/docs/web-app-settings.md#repositories).

## Link a GitHub login

A link says which user of partition a person on GitHub is ([GitHub logins](https://github.com/GravionLabs/partition/blob/main/docs/running.md#github-logins-of-a-user)). It decides [whom an item belongs to](https://github.com/GravionLabs/partition/blob/main/docs/items.md#whom-an-item-belongs-to): what the login released, by a ready mark or a `/release` line, is delivered by the workers of that user, if they are switched on and have the grant; else by those of the user of the repository. It signs nobody in: that is `partition user link`.

```sh
partition user link-github <user> <login> --by <user>
partition user unlink-github <user> <login> --by <user>
```

## Only after a yes

Adding a repository, the grant, switching on or off, removing, every change of its keys, and linking or unlinking a GitHub login. Show all commands of the steps with their values first.
