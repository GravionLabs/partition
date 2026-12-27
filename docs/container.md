# The dispatcher with Docker Compose

The dispatcher and its database from an image, in place of the binary on `server`. The other steps are those of [the guide to run it](running.md).

## The dispatcher in a container

The dispatcher and its Postgres can run with Docker Compose from an image, in place of steps [1](running.md#1-database-on-server) and [5](running.md#5-start-the-dispatcher-on-server) and the binary on `server`. The image holds the binary with the web app, the root certificates and the time zones, and runs as a user without root rights. It holds no configuration, secret or certificate, no shell, no `git`, `gh`, `pinax` or `pg_dump`.

**A worker runs on its machine, not in the image:** it needs the logins of a person and the tools of each repository. **`partition update` and `partition restart` are for the binary**; a container is updated with a [new image](#update-the-image). So leave `backup.command` out of `partition.yaml`, unless you run [`db backup`](updating.md#back-up-the-database) with a binary on a machine and that file, or want [`backup.warn_after`](configuration.md#backup), which stands beside it; the image has no shell to run it, so set no [`backup.at`](configuration.md#the-backup-of-the-day), keep `github.reader` at `rest`, and run `issue ready`, `item revert` and `release withdraw`, which use your `gh` login, with a binary on a machine.

### Get the image of a release

Every [release](running.md#install-from-a-release) publishes the image as [`ghcr.io/gravionlabs/partition`](https://github.com/GravionLabs/partition/pkgs/container/partition) for `linux/amd64` and `linux/arm64`, with the tags `<version>` (such as `0.3.0`, without a `v`) and `latest`; Docker takes the one for its platform. It needs no login:

```sh
version=<version>
docker pull "ghcr.io/gravionlabs/partition:$version"
docker run --rm "ghcr.io/gravionlabs/partition:$version" version
```

Below, `partition:$version` stands for this image as for one you built. Name the version in `PARTITION_IMAGE`, not `latest`, so that a `compose pull` does not change the dispatcher by itself. Candidates and releases from before the first published image have none: build it.

### Build the image

To build it yourself, [`scripts/build-image.sh`](../scripts/build-image.sh) puts the binary of a [release](running.md#install-from-a-release) into the image, for the platform of the Docker daemon (`linux/amd64` or `linux/arm64`); it compiles nothing. In the [source of that version](running.md#the-files-of-deploy):

```sh
version=<version>    # such as 0.3.0
arch=$(docker version --format '{{.Server.Arch}}')
gh release download --repo GravionLabs/partition "v$version" --dir dist --pattern "*-linux-$arch.tar.gz*"
scripts/build-image.sh "$version" dist    # the image partition:<version>
docker run --rm "partition:$version" version
```

For a build of your own, build the web app in `web/` (`npm ci && npm run build`), then take the archive from `PARTITION_RELEASE_PLATFORMS=linux/$arch scripts/release-archives.sh "$version" dist`.

### Run it

Put `partition.yaml` ([step 4](running.md#4-configuration)) and the files it names into one directory outside the repository. It is mounted read-only at `/etc/partition`, so name the files by that path, for example `app_key_file: /etc/partition/app.pem`. The certificate of [step 2](running.md#2-certificate-on-server) goes there too:

```sh
dir=~/.config/partition/container
mkdir -p "$dir"
docker run --rm --user "$(id -u):$(id -g)" --volume "$dir:/etc/partition" "partition:$version" \
  cert init --host <server name> --cert /etc/partition/dispatcher.crt --key /etc/partition/dispatcher.key
```

Then set in `deploy/.env` (mode 0600):

| Variable | Value |
| :-- | :-- |
| `POSTGRES_PASSWORD` | the password of the database; letters and digits only, as it stands in a URL (`openssl rand -hex 24`) |
| `PARTITION_IMAGE` | `ghcr.io/gravionlabs/partition:<version>`, or `partition:<version>` for a built one |
| `PARTITION_UID`, `PARTITION_GID` | `id -u` and `id -g` of the owner of the files: the key files have mode 0600. Never 0 |
| `PARTITION_CONFIG_DIR` | the absolute path of the directory |
| `PARTITION_BIND_ADDRESS` | the LAN address of `server`; without it the ports are bound to loopback only |
| `PARTITION_PORT`, `PARTITION_WEB_PORT` | optional, by default 8443 and 8446 |

The database is one of its own, in the Compose project `partition-dispatcher`, not the one of [step 1](running.md#1-database-on-server), and it publishes no port. Migrate it, make the user and the tokens as in [step 3](running.md#3-the-user-the-repository-and-the-tokens), check the configuration and start:

```sh
compose() { docker compose -f deploy/compose.dispatcher.yaml "$@"; }
compose run --rm dispatcher db migrate
compose run --rm dispatcher user create alice
compose run --rm dispatcher settings repo add acme/shop --base release/next --user alice --by alice
compose run --rm dispatcher user grant alice acme/shop
compose run --rm dispatcher settings repo on acme/shop --by alice
(umask 077; compose run --rm -T dispatcher token create alice server > server.token)
compose run --rm dispatcher config check /etc/partition/partition.yaml
compose up -d
compose logs -f dispatcher
```

The compose file checks the [health](watching.md#health) of the dispatcher every 10 s with `partition health` in the container, as the image has no shell; `compose ps` shows the result.

The [workers](running.md#6-start-the-workers) connect to `https://<server name>:8443` as to the binary. To [read the state](watching.md#read-the-state) from the container, put a read token into the directory:

```sh
(umask 077; compose run --rm -T dispatcher token create-read alice > "$dir/read.token")
compose exec dispatcher partition status --dispatcher https://dispatcher:8443 \
  --token-file /etc/partition/read.token --fingerprint <fingerprint>
```

For the [web app](web-setup.md#web-listener), add `-f deploy/compose.dispatcher.web.yaml` after the first file in `compose()` above; `partition.yaml` needs its `web` section. The compose file expects `web.crt` and `web.key` in the directory. Make them for the name of `server` with the [CA for browsers](web-setup.md#certificates-for-browsers), whose key stays outside that directory:

```sh
partition cert server --cert "$dir/web.crt" --key "$dir/web.key"    # where ca.crt and ca.key are
```

Without a binary on `server`, the image makes both, with a directory of its own for the CA:

```sh
ca=~/.config/partition/ca
mkdir -p "$ca"
cert() { docker run --rm --user "$(id -u):$(id -g)" --volume "$ca:/ca" --volume "$dir:/etc/partition" "partition:$version" cert "$@"; }
cert ca --host <server name> --ca-cert /ca/ca.crt --ca-key /ca/ca.key
cert server --ca-cert /ca/ca.crt --ca-key /ca/ca.key --cert /etc/partition/web.crt --key /etc/partition/web.key
```

The address of the app is `https://<server name>:8446/`. The default port was 8444 before, which the [log viewer](logs.md#logs-seq-on-server) has: to keep it where no log viewer runs, set `PARTITION_WEB_PORT=8444`; else change `PARTITION_WEB_URL` and [the realm](web-setup.md#change-the-realm-later) to the new address.

`compose stop` stops both; `docker stop` ends the dispatcher cleanly. There is no restart policy: after a reboot, start it again. `compose down` keeps the database, `down --volumes` deletes it.

### Update the image

Get or build the image of the new version as above, back up the database, then set `PARTITION_IMAGE` and exchange the container. Update the dispatcher before the workers, as with the binary.

```sh
(umask 077; compose exec -T postgres pg_dump -U partition --format=custom partition > partition.dump)
# set PARTITION_IMAGE to the image of the new version in deploy/.env
compose stop dispatcher
compose run --rm dispatcher db migrate
compose up -d dispatcher
```

For the way back after a migration see [the way back](updating.md#the-way-back).
