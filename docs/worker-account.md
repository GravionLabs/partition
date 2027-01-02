# A worker under an account of its own

This guide moves the worker of the dispatcher host, and with it every session, to a user of the system made for it, the **worker account**. A session then has no login of yours, reaches neither your files nor the dispatcher, and cannot release or merge. What it still reaches is in [security](security.md#a-worker-under-an-account-of-its-own). The dispatcher, the database and the sign-in stay with you: never run the dispatcher under the worker account, which would put its database and keys within reach of the sessions.

It is for the dispatcher host (Linux, Debian or Ubuntu) with a dispatcher and a worker that already run [as services of your account](services.md#run-as-services). macOS has no guide. partition installs nothing: every step is yours.

In the commands, `partition-worker` is the worker account, `worker-1-account` the name of its worker, `<you>` your account and `<owner>/<repo>` a repository the worker delivers. Each block says who runs it: **you**, in your own terminal, or **the account**, in a shell of the worker account, which you open with

```sh
sudo machinectl shell partition-worker@
```

`sudo su` and `sudo -u` do not give the account a user session, so `systemctl --user` fails in them.

Do the steps in this order. Your own worker keeps running until [step 9](#9-hand-over-the-repositories).

## 1. Session app

You, on GitHub and on the dispatcher host. The [session app](github-app.md#the-session-app) is a second GitHub App, whose short-lived tokens the sessions use in place of your login.

1. Create it as that section says, with the [repository permissions](github-app.md#the-session-app) it lists, without a webhook.
2. Install it on **every** repository the worker is to deliver. Without it the dispatcher gets no token for a job of that repository, and the job waits.
3. Put its key beside that of the app of partition and name both values in `partition.yaml`:

```sh
install -m 600 <downloaded key>.pem ~/partition/session-app.pem && rm <downloaded key>.pem
```

```yaml
github:
  session_app_id: 234567
  session_app_key_file: ~/partition/session-app.pem
```

The two lines go into the `github` section you have. Then restart the dispatcher:

```sh
systemctl --user restart partition-dispatcher.service
```

## 2. Ruleset

You, with `gh` logged in as an admin of the repository; once per repository. It lets only you and the app of partition create, update and delete `release/next` and `main`; the session app still pushes other branches and opens pull requests. `<app id>` is `github.app_id` of `partition.yaml`, the app of partition and **not** the session app.

```sh
repo=<owner>/<repo>
gh api "repos/$repo/rulesets" --method POST --input - <<EOF
{
  "name": "only the owner and partition",
  "target": "branch",
  "enforcement": "active",
  "conditions": {"ref_name": {"include": ["refs/heads/release/next", "refs/heads/main"], "exclude": []}},
  "bypass_actors": [
    {"actor_type": "Integration", "actor_id": <app id>, "bypass_mode": "always"},
    {"actor_type": "User", "actor_id": $(gh api user --jq .id), "bypass_mode": "always"}
  ],
  "rules": [
    {"type": "creation"},
    {"type": "update", "parameters": {"update_allows_fetch_and_merge": false}},
    {"type": "deletion"}
  ]
}
EOF
gh api "repos/$repo/rulesets" --jq '.[] | "\(.id) \(.name) \(.enforcement)"'
```

Keep it a ruleset of its own: who bypasses it bypasses only its rules, not your required checks. It also holds back everybody else who updates these branches, such as another collaborator or a workflow that pushes to them with its `GITHUB_TOKEN`. GitHub offers rulesets for a private repository only on a paid plan.

## 3. The account

You. No password, no `sudo`, no group but its own, and a home directory only it reads.

```sh
sudo apt-get install -y systemd-container
sudo useradd --create-home --user-group --shell /bin/bash partition-worker
sudo chmod 700 /home/partition-worker
id partition-worker          # only the group partition-worker
sudo -l -U partition-worker  # "is not allowed to run sudo"
chmod 700 ~ ~/partition ~/.config/partition
sudo loginctl enable-linger partition-worker
```

Never add the account to the group `docker`, which has the rights of root, nor to `sudo`, `adm` or `systemd-journal`. The last `chmod` keeps the account out of your home directory, the directory of the dispatcher and your settings.

## 4. Rootless Docker

The account gets a Docker of its own without root, for the containers of the sessions; yours stays as it is. You:

```sh
sudo apt-get install -y uidmap dbus-user-session slirp4netns docker-ce-rootless-extras
grep partition-worker /etc/subuid /etc/subgid
```

Both files need a range of at least 65536 for the account; `useradd` usually adds them. When one is missing, add a range that no other line uses: `sudo usermod --add-subuids 300000-365535 --add-subgids 300000-365535 partition-worker`. `docker-ce-rootless-extras` comes from [Docker's repository](https://docs.docker.com/engine/security/rootless/), with the AppArmor profile Ubuntu 24.04 needs; with Ubuntu's `docker.io` the setup tool is `/usr/share/docker.io/contrib/dockerd-rootless-setuptool.sh`.

The account:

```sh
dockerd-rootless-setuptool.sh install
systemctl --user enable --now docker.service
DOCKER_HOST=unix://$XDG_RUNTIME_DIR/docker.sock docker info | grep -i rootless
DOCKER_HOST=unix://$XDG_RUNTIME_DIR/docker.sock docker compose version
```

When the setup tool says that a rootful daemon is running, add `--force`: that daemon is yours, and the account has no access to its socket. Check that: `docker -H unix:///var/run/docker.sock ps` must fail with *permission denied*.

## 5. Toolchains

The sessions build with what the account finds. What is installed for the whole system it has already; `git`, `gh`, `jq` and the other tools of the system you install, you:

```sh
sudo apt-get install -y git gh jq make build-essential curl procps lsof
```

The rest depends on your repositories. For Go and Node.js, system-wide and with the version each repository names, you, each in a new directory:

```sh
cd "$(mktemp -d)"
version=<version of Go>          # such as the go line of go.mod
curl -fsSLO "https://go.dev/dl/go$version.linux-amd64.tar.gz"
echo "<sha256 from https://go.dev/dl/>  go$version.linux-amd64.tar.gz" | sha256sum -c
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf "go$version.linux-amd64.tar.gz"

cd "$(mktemp -d)"
version=<version of Node.js>     # such as .nvmrc, with all three numbers
curl -fsSLO "https://nodejs.org/dist/v$version/node-v$version-linux-x64.tar.xz"
curl -fsSLO "https://nodejs.org/dist/v$version/SHASUMS256.txt"
sha256sum -c --ignore-missing SHASUMS256.txt
sudo tar -C /usr/local --strip-components=1 -xJf "node-v$version-linux-x64.tar.xz"
```

For browser tests, Chrome:

```sh
cd "$(mktemp -d)"
curl -fsSLO https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb
sudo apt-get install -y ./google-chrome-stable_current_amd64.deb
```

A toolchain that lives in a home directory, such as that of `rustup`, the account installs for itself; one of yours it cannot read.

## 6. Harness, identity and login

The account. The harness has a login of its own, to your subscription:

```sh
curl -fsSL https://claude.ai/install.sh | bash
~/.local/bin/claude auth login     # open the printed URL on any machine and paste the code
~/.local/bin/claude auth status
```

Do not log in `gh` and put no SSH key of yours into the account. Its commits need a name, that of the session app, with `<slug>` the name of the app in its URL:

```sh
git config --global user.name "<slug>[bot]"
git config --global user.email "$(curl -fsSL 'https://api.github.com/users/<slug>%5Bbot%5D' | jq .id)+<slug>[bot]@users.noreply.github.com"
```

Your settings of the harness, such as your own skills and permission rules, do not apply to the account.

## 7. Files, binary and token of the worker

The worker has a binary of its own, which the account may replace, apart from that of the dispatcher, which it cannot reach. You, with the version your dispatcher has:

```sh
W=partition-worker
sudo -u $W mkdir -p /home/$W/.local/bin /home/$W/partition /home/$W/.config/partition /home/$W/.config/systemd/user
cd "$(mktemp -d)"
gh release download --repo GravionLabs/partition v<version> --pattern '*-linux-amd64.tar.gz*'
sha256sum -c ./*.sha256
tar -xzf ./*.tar.gz
sudo install -o $W -g $W -m 755 partition /home/$W/.local/bin/partition
sudo install -o $W -g $W -m 644 ~/partition/deploy/partition-worker@.service /home/$W/.config/systemd/user/
```

Then the token. The name has to be new: the name of a worker you have would replace its token. With `PARTITION_DATABASE_URL` set as for your dispatcher, the token goes straight into the file of the account:

```sh
set -a; . ~/.config/partition/database.env; set +a
partition token create <user> worker-1-account \
  | sudo -u partition-worker sh -c 'umask 077; cat > /home/partition-worker/partition/worker-1-account.token'
```

For the first run the worker takes one slot and only one repository where a trial does no harm. You, with `PARTITION_DATABASE_URL` still set, write this into `trial.yaml`:

```yaml
slots: 1
shares:
  - {repo: <owner>/<trial repo>, slots: 1}
lend: false
```

```sh
partition settings worker <user> worker-1-account trial.yaml --by <user>
```

The account writes `~/partition/worker-1-account.yaml`. `<fingerprint>` and `accounts` are those of your `worker-1.yaml`:

```sh
cat > ~/partition/worker-1-account.yaml <<EOF
name: worker-1-account
tags: [linux]
inherit: [DOCKER_HOST]
repositories: ~/Source/{owner}/{repo}
dispatcher_fingerprint: <fingerprint>
harnesses:
  - harness: claude
    accounts: [personal]
    args: [--permission-mode, auto]
EOF
```

Copy the `tags` you want from your `worker-1.yaml`. The time limit and the models are [settings in the store](worker.md#settings-of-the-dispatcher): look at `partition settings show`.

## 8. Service and check

The account. The service reads the addresses, and `DOCKER_HOST`, from its own `service.env`; systemd expands nothing there, so the shell writes the numbers:

```sh
cat > ~/.config/partition/service.env <<EOF
PATH=$HOME/.local/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin
DOCKER_HOST=unix://$XDG_RUNTIME_DIR/docker.sock
PARTITION_DISPATCHER_URL=https://<dispatcher host>:8443
PARTITION_WORKER_FLAGS=--dispatcher-dir /home/<you>/partition
EOF
```

Check what [fences the sessions](worker.md#preconditions-of-fenced-sessions) before the start. All three lines have to say `yes`:

```sh
cd ~/partition
~/.local/bin/partition worker --check --strict --dispatcher-dir /home/<you>/partition \
  --dispatcher https://<dispatcher host>:8443 --token-file worker-1-account.token --config worker-1-account.yaml
```

The second precondition reads the clones and shares, so with the share above it judges the trial repository at once. Then start the unit:

```sh
systemctl --user daemon-reload
systemctl --user enable --now partition-worker@worker-1-account.service
systemctl --user status partition-worker@worker-1-account.service
```

You can read its journal with `sudo journalctl _UID=$(id -u partition-worker) --since today`. Mark an issue of the trial repository ready and watch it with [`partition status`](watching.md#read-the-state); your own worker may take the job first, so [pause](queue.md#pause) it or wait for one it does not. In that run a session should not be able to set a ready mark that counts, to merge, to read the database address or to write the binary of the dispatcher.

## 9. Hand over the repositories

You, once the first run worked. Stop your worker; it lets its sessions end first:

```sh
systemctl --user disable --now partition-worker@worker-1.service
```

Then give the new worker the settings of yours, which replace those of the trial; it applies them without a restart:

```sh
partition settings worker <user> worker-1 > worker-1-settings.yaml
partition settings worker <user> worker-1-account worker-1-settings.yaml --by <user>
```

When the store holds none of your worker, write a file with its `slots` instead.

Look at the [kept worktrees](worker.md#kept-branches) of your old worker with `partition worker kept list --config ~/partition/worker-1.yaml`: commits a session had not pushed stay there.

## Update the worker

A [`partition update`](updating.md#update-with-one-command) of yours no longer reaches this worker: the two accounts have binaries of their own, and `partition restart` signals only processes of the same user. Update the dispatcher first, as you did, with only its pid file, and then, the account:

```sh
~/.local/bin/partition update --version <version> --restart $XDG_RUNTIME_DIR/partition-worker-worker-1-account/worker.pid
```

`<version>` is the one the dispatcher has; without `--version` it is the latest release. To go back, `~/.local/bin/partition update --back`, then `~/.local/bin/partition restart --pid-file $XDG_RUNTIME_DIR/partition-worker-worker-1-account/worker.pid`. When a release changes the unit, repeat its `sudo install` of [step 7](#7-files-binary-and-token-of-the-worker) and run `systemctl --user daemon-reload` as the account.

The worker can also [follow the version of its dispatcher](worker.md#follow-the-version-of-the-dispatcher): it has the binary of its own that this needs. Then one command [updates it with the dispatcher](updating.md#update-every-machine-with-one-command).

## Back to your own worker

Your worker's files are untouched, so this works at any step. The account first stops its worker, which lets its sessions end:

```sh
systemctl --user disable --now partition-worker@worker-1-account.service
```

Then you start yours and revoke the other token:

```sh
systemctl --user enable --now partition-worker@worker-1.service   # or start it by hand, as before
partition token revoke <user> worker-1-account
```

The session app may stay: your worker then uses the token of the job too. To remove it, delete the two `session_app_` lines of `partition.yaml`, restart the dispatcher and uninstall the app. The ruleset may stay, or goes with `gh api --method DELETE repos/<owner>/<repo>/rulesets/<id>`.

To remove the account, which deletes its clones, look at its kept worktrees first (`~/.local/bin/partition worker kept list --config ~/partition/worker-1-account.yaml`, as the account) and push what you want to keep. Then you:

```sh
sudo loginctl disable-linger partition-worker
sudo loginctl terminate-user partition-worker
sudo userdel --remove partition-worker
```
