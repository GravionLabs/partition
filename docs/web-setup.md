# Set up the web app

What [the web app](web-app.md#web-app) needs, in the order of the installation: the [certificates for browsers](#certificates-for-browsers), the [sign-in](#sign-in-keycloak-on-server), the [web listener](#web-listener) of the dispatcher, then [open the app](#open-the-app). The store and the dispatcher of [running partition](running.md) come first.

## Certificates for browsers

A browser cannot pin a fingerprint as a worker does. For the web listener and Keycloak on `server`, partition makes a small CA that each device installs once. Today that serves the [sign-in](#sign-in-keycloak-on-server) on Keycloak's account page, the [web app](web-app.md#web-app) and the [read side to a signed-in person](read.md#a-signed-in-person); a setup with workers only needs no CA. The certificate of [step 2](running.md#2-certificate-on-server) and the pins of the workers stay as they are.

**Whoever has `ca.key` can pose as `server` on every device that installed the CA.** It stays on `server`, at mode 0600, outside the repository. Never copy it to a device, a commit or an issue.

### Make

On `server`, outside the repository:

```sh
partition cert ca --host <server name>
partition cert server --cert web.crt --key web.key    # the web listener
```

`<server name>` is the one host name or IP address that browsers will use. The CA is limited to it by name constraints and holds for five years; with a host name, that includes the names below it (`x.<server name>`). `cert ca` writes `ca.crt` and `ca.key` and prints the fingerprint of the CA. `cert server` writes a certificate and key for the same name, signed by the CA, valid for a year and never longer than the CA: `server.crt` and `server.key`, or the files of `--cert` and `--key`. The web listener has `web.crt` and `web.key`, as `compose.dispatcher.web.yaml` expects them. Both keys have mode 0600, and neither command overwrites a file. `--ca-cert`, `--ca-key`, `--cert` and `--key` name other files, for example a second certificate for Keycloak:

```sh
partition cert server --cert keycloak.crt --key keycloak.key
```

### Install the CA on a device

Copy `ca.crt`, never `ca.key`, to the device and compare its fingerprint with the one `cert ca` printed:

```sh
openssl x509 -in ca.crt -noout -fingerprint -sha256
```

`openssl` prints it in upper case with colons and without `sha256:`.

- **macOS** (Safari, Chrome): `security add-trusted-cert -r trustRoot -p ssl -k ~/Library/Keychains/login.keychain-db ca.crt`
- **Linux, Chrome and Chromium** (needs `certutil`, in `libnss3-tools` or `nss-tools`):

  ```sh
  mkdir -p ~/.pki/nssdb
  certutil -d sql:$HOME/.pki/nssdb -A -t C,, -n partition-ca -i ca.crt
  ```

- **Linux, `curl` and other programs** (Debian, Ubuntu): `sudo cp ca.crt /usr/local/share/ca-certificates/partition-ca.crt && sudo update-ca-certificates`
- **Firefox** (macOS and Linux): Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import, then trust it for websites.

Restart the browser afterwards.

### Renew

Before the year ends, on `server`, move the old pair aside and make a new one; do the same for each further pair:

```sh
mv web.crt web.crt.old && mv web.key web.key.old
partition cert server --cert web.crt --key web.key
```

Then restart what serves the certificate. The CA is the same, so no device has to be touched. `openssl x509 -in web.crt -noout -enddate` shows when a certificate ends.

The CA itself ends after five years (`openssl x509 -in ca.crt -noout -enddate`). Then, or for another name, remove it from each device, make a new CA and certificates, and install the CA again.

### Remove the CA

On each device, the way it was installed:

- **macOS:**

  ```sh
  security remove-trusted-cert ca.crt
  security delete-certificate -c "partition CA <server name>" ~/Library/Keychains/login.keychain-db
  ```

- **Linux, Chrome and Chromium:** `certutil -d sql:$HOME/.pki/nssdb -D -n partition-ca`
- **Linux, system store:** `sudo rm /usr/local/share/ca-certificates/partition-ca.crt && sudo update-ca-certificates --fresh`
- **Firefox:** in the same list of authorities, select `partition CA <server name>` and delete it.

On `server`, delete `ca.key`, the server keys and the certificates. If `ca.key` may have leaked, remove the CA from every device at once: no revocation exists.

## Sign-in: Keycloak on server

[Keycloak](https://www.keycloak.org/documentation) is the identity provider of the web app. It runs on `server` beside the store, with the realm `partition` from `deploy/keycloak/realm-partition.json`, in the home LAN only. Dispatcher and workers do not need it: with Keycloak stopped they run as before.

Only the sign-in is reachable: a proxy takes HTTPS and passes `/realms/`, `/resources/` and `/.well-known/`, without the realm `master`. Keycloak publishes no port, no administration console is served, and you administer with `kcadm.sh` inside the container.

### Start

The store of [step 1](running.md#1-database-on-server) has to run. Make the CA and a certificate for Keycloak as under [Certificates for browsers](#certificates-for-browsers), outside the repository:

```sh
partition cert server --cert keycloak.crt --key keycloak.key
```

Set these in `deploy/.env` (mode 0600, made in step 1). `openssl rand -hex 24` makes a password; use a different one for each.

| Variable | Value |
| :-- | :-- |
| `KEYCLOAK_BIND_ADDRESS` | the private IPv4 address of `server` in the home LAN; any other, also `0.0.0.0`, is refused |
| `KEYCLOAK_HOSTNAME` | the name of `server` that browsers use, the one the CA is limited to |
| `KEYCLOAK_CERT_FILE` | the full path of `keycloak.crt` |
| `KEYCLOAK_KEY_FILE` | the full path of `keycloak.key` |
| `KEYCLOAK_DB_PASSWORD` | the password of the database user `keycloak` |
| `KEYCLOAK_ADMIN_PASSWORD` | the password of the first administrator |
| `PARTITION_WEB_URL` | the address of the web app, `https://<server name>:<port>`, without a path; the sign-in returns there and nowhere else |

Optional are `KEYCLOAK_PORT` (8445), `KEYCLOAK_ADMIN_USER` (`partition-bootstrap-admin`) and `PARTITION_NETWORK`, the network of the project of `compose.yaml` (`deploy_default`; `docker network ls` shows it). `KEYCLOAK_BACKUP_DIR` is needed only to [switch the second factor on in a realm that exists](#a-realm-that-exists).

```sh
docker compose -f deploy/compose.keycloak.yaml up -d
docker compose -f deploy/compose.keycloak.yaml logs check keycloak-db keycloak    # when something is wrong
```

Every start first makes the database `keycloak` and its user in the store, if they are missing. That user cannot connect to the database `partition`, and no other user can connect without being granted it. The first start takes about a minute. Then this answers with the issuer `https://<server name>:8445/realms/partition`:

```sh
curl --cacert ca.crt https://<server name>:8445/realms/partition/.well-known/openid-configuration
```

### First administrator

The user of `deploy/.env` is made once, for an empty database. Replace it with a named one. `kcadm.sh` asks for each password, so none goes into the shell history:

```sh
kc() { docker compose -f deploy/compose.keycloak.yaml exec keycloak /opt/keycloak/bin/kcadm.sh "$@"; }
kc config credentials --server http://localhost:8080 --realm master --user partition-bootstrap-admin
kc create users -r master -s username=<admin name> -s enabled=true
kc set-password -r master --username <admin name>
kc add-roles -r master --uusername <admin name> --rolename admin
kc config credentials --server http://localhost:8080 --realm master --user <admin name>
kc get users -r master -q username=partition-bootstrap-admin -q exact=true --fields id
kc delete users/<id of that answer> -r master
```

`KEYCLOAK_ADMIN_PASSWORD` stays in `deploy/.env`, since Compose asks for it; it opens nothing after the user is deleted.

### First account

As the administrator, with `kc` as above. The password is temporary: the person sets their own at the first sign-in, at least 12 characters, and sets up their [second factor](#second-factor).

```sh
kc create users -r partition -s username=alice -s enabled=true \
  -s email=alice@example.com -s firstName=Alice -s lastName=Example
kc set-password -r partition --username alice --temporary
kc add-roles -r partition --uusername alice --rolename partition-operator
```

`partition-operator` may [take an item over](read.md#take-an-item-over); `partition-admin` sees the items of all users; `partition-prompt-editor` [changes prompts](web-app.md#prompts), give it with `--rolename partition-prompt-editor` to who should. An account without a role sees its own items and workers. Five wrong passwords or one-time passwords lock an account for a while, longer each time.

The account page is `https://<server name>:8445/realms/partition/account/`; a person on a device with the [CA](#install-the-ca-on-a-device) signs in there.

End the session of `kcadm.sh` when you are done:

```sh
docker compose -f deploy/compose.keycloak.yaml exec keycloak rm -f /opt/keycloak/.keycloak/kcadm.config
```

### Second factor

Every account of the realm signs in with its password and then a **one-time password** (TOTP: six digits that change every 30 seconds), from an authenticator app on a phone or from a password manager. An account that has none is asked at its next sign-in to set it up: scan the code of the page and enter the first number. It is not locked out. From then on every sign-in asks for one, in the web app, on the account page and with [`partition login`](watching.md#sign-in-at-the-command-line); a session that is signed in asks for nothing until it ends.

The flow `partition browser` of the realm does this. The administrator of the realm `master`, who uses `kcadm.sh`, is not part of it ([security](security.md#sign-in)).

#### A realm that exists

The realm file is imported only while the realm does not exist, so an update of partition changes nothing in a realm that does. Switch it on once. Set `KEYCLOAK_BACKUP_DIR` in `deploy/.env` to the full path of a directory outside the repository, make it, and run, with Keycloak running, as an [administrator](#first-administrator):

```sh
mkdir -m 700 <directory of KEYCLOAK_BACKUP_DIR>
docker compose -f deploy/compose.keycloak.yaml run --rm second-factor <admin name>
```

It first saves the database of Keycloak as `keycloak-<time>-<random>.dump`, mode 0600, into that directory; without the dump it changes nothing. [Restore](#backup-and-restore) reads the file. Then it asks for the password of the administrator and brings the realm to the flow. Accounts, passwords, roles, links and sessions stay, and running it again changes nothing. It works with and without [further identity providers](#further-identity-providers), in either order.

It sets the sign-in of the realm to `partition browser`, so a sign-in flow you chose yourself is no longer used. In that flow it switches off the step of Keycloak that asked for a second factor only of accounts that had one: a security key or recovery codes are not asked for, and an account that used only those sets up a one-time password.

A session from before stays signed in without a second factor. To have everyone sign in again at once, also `partition login`: `kc create logout-all -r partition`.

#### A lost device

An admin of the realm, with `kc` as above, removes the second factor of the account and ends its sessions. Make sure first that it is really the person who asks:

```sh
kc get users -r partition -q username=<name> -q exact=true --fields id
kc get users/<id>/credentials -r partition          # the entry of "type" : "otp"
kc delete users/<id>/credentials/<id of that entry> -r partition
kc create users/<id>/logout -r partition
```

The account is asked to set up a new one at its next sign-in, with its password. If the device may be in other hands, set a new temporary password too (`kc set-password … --temporary`).

#### Accounts of a further identity provider

An account that signs in through a [further identity provider](#further-identity-providers) does not pass this flow: **its second factor is set up and required at the provider**. partition cannot check it: the token it gets says nothing it relies on about how the person signed in there. Require multi-factor sign-in in the provider, in Entra ID with a conditional access policy or the security defaults.

### Further identity providers

People can sign in with the account of their organization: with Microsoft Entra ID, with another OpenID Connect provider, or with both beside the accounts of Keycloak. The provider is an identity provider of the realm: Keycloak goes on issuing the token, so dispatcher and app stay as they are. Without the settings below the realm is as before and the sign-in page has no further button.

**Register partition at the provider** as a confidential web application with the authorization code flow and this redirect address, `<alias>` being `entra` or `oidc`:

```text
https://<server name>:8445/realms/partition/broker/<alias>/endpoint
```

In Entra ID this is an app registration for accounts of your organization only, with a client secret, and under **Token configuration** the groups claim for the ID token. Choose "Groups assigned to the application": above 200 groups Entra ID leaves them out.

**Put the settings in `deploy/.env`** (mode 0600, outside the repository). Leave the set of a provider you do not use empty.

| Entra ID | Another provider | Value |
| :-- | :-- | :-- |
| `ENTRA_TENANT_ID` | `OIDC_ISSUER` | the id of your tenant (a GUID; `common` is refused), or the issuer address, `https` only, exactly as its discovery document names it |
| `ENTRA_CLIENT_ID` | `OIDC_CLIENT_ID` | the client id of the registration |
| `ENTRA_CLIENT_SECRET` | `OIDC_CLIENT_SECRET` | its secret; in single quotes if it has a `$` |
| `ENTRA_ADMIN_GROUP` | `OIDC_ADMIN_GROUP` | optional: the group that gives `partition-admin`, in Entra ID its object id |
| `ENTRA_OPERATOR_GROUP` | `OIDC_OPERATOR_GROUP` | optional: the group that gives `partition-operator` |
| | `OIDC_CLIENT_AUTH_METHOD` | optional: how the secret is sent to the token address, `client_secret_basic` (the default) or `client_secret_post` if the provider or the registration accepts only that; Entra ID always gets `client_secret_post` |
| | `OIDC_GROUPS_CLAIM` | optional: the claim that lists the groups (`groups`) |
| | `OIDC_SCOPES` | optional: what is asked for (`openid profile email`), with a scope for groups if the provider needs one |
| | `OIDC_NAME` | optional: the name on the button (`Organization`) |

**Apply them**, with Keycloak running, as an [administrator](#first-administrator). This works for a new realm and for one in use:

```sh
docker compose -f deploy/compose.keycloak.yaml run --rm provider <admin name>
```

It asks for the password of the administrator. It refuses incomplete settings, adds or updates the providers, and reads each discovery document, so Keycloak must reach the provider. Running it again changes nothing; accounts, links and sessions stay. Run it again after a change of a setting, for example a renewed secret. Besides the providers it puts into the realm:

- the flow `partition first broker login`: the first sign-in through a provider makes a new account. If an account with the same email or user name exists, the sign-in is refused; accounts are never joined by email. To let such a person in, change or remove one of the two accounts, or [link them by hand](#link-an-account-of-a-provider).
- the role `partition-provider-account` and, in the flow `partition browser`, a step that denies it: an account that signs in through a provider has the role and cannot sign in with a password of Keycloak, even if one is set. So nobody keeps a way in after they left the organization. This also holds for a local account whose owner links it to a provider on the account page.

#### Groups and roles

A named group gives its role at each sign-in through the provider, and who is no longer in it loses the role at the next one. A role of such a group given by hand to an account of the provider is taken away the same way. Without a named group nobody gets a role by signing in, and you give roles with `kc add-roles` as for [any account](#first-account). If you empty a group setting and run the step again, the role goes at each person's next sign-in.

Keycloak asks the provider only at a sign-in. A session lasts up to 10 hours, so a change at the provider can take that long. To end it at once, end the sessions of the account: `kc create users/<id>/logout -r partition`.

#### Link an account of a provider

A sign-in makes an account of the realm, and no user of partition and no link: until a person on `server` [links it](configuration.md#web-app), it sees nothing. **After the first sign-in**, the app shows the id to link.

**Before the first sign-in** works if you know the `sub` the provider will send. Make the account, join it with the provider and link its id:

```sh
kc create users -r partition -s username=<name> -s enabled=true \
  -s email=<email> -s firstName=<first> -s lastName=<last>
kc get users -r partition -q username=<name> -q exact=true --fields id
kc create users/<id>/federated-identity/<alias> -r partition -s userId=<sub> -s userName=<name>
kc add-roles -r partition --uusername <name> --rolename partition-provider-account
partition user link <user> <id>
```

The `sub` of Entra ID differs for every application and the portal does not show it, so link those people after their first sign-in.

#### Switch a provider off

Empty its settings in `deploy/.env`, so the step does not switch it on again, then disable it and end all sessions:

```sh
kc update identity-provider/instances/<alias> -r partition -s enabled=false
kc create logout-all -r partition
```

The button is gone and its accounts cannot sign in. The accounts and their links stay; `enabled=true` brings them back. `kc delete identity-provider/instances/<alias> -r partition` removes the provider for good; delete its accounts too with `kc delete users/<id>`.

#### What only a real tenant can show

The sign-in is tested against a stand-in, the realm `entra-stub` of `deploy/standin/`, which is Keycloak itself; the tests of the second factor use the same Keycloak. It starts a Keycloak of its own on `127.0.0.1:18480`, is no part of `scripts/verify.sh`, and is never started with the setup for operation:

```sh
PARTITION_STANDIN=1 go test -count=1 -v -run 'StandIn|Keycloak' ./deploy
```

Check these once with your tenant: the redirect address and the consent screen; that the groups claim arrives with object ids; what happens without an `email` claim (Keycloak asks the person for the missing details); conditional access and multi-factor sign-in; and that someone removed from a group loses the role.

### Backup and restore

The database holds the accounts, their password hashes, the secrets of their one-time passwords and the signing keys of the realm. Keep a backup at mode 0600, outside the repository:

```sh
(umask 077; docker compose -f deploy/compose.yaml exec -T postgres \
  pg_dump -U partition --format=custom keycloak > keycloak.dump)
```

To restore, also onto a new store:

```sh
docker compose -f deploy/compose.keycloak.yaml stop
docker compose -f deploy/compose.yaml exec -T postgres dropdb -U partition --if-exists keycloak
docker compose -f deploy/compose.keycloak.yaml up keycloak-db     # the empty database and its user
docker compose -f deploy/compose.yaml exec -T postgres \
  pg_restore -U partition --dbname=keycloak --no-owner --role=keycloak --exit-on-error < keycloak.dump
docker compose -f deploy/compose.keycloak.yaml up -d
```

### Update

Make a backup, read the [upgrading guide](https://www.keycloak.org/docs/latest/upgrading/), then change the image version in `deploy/compose.keycloak.yaml` (or take the repository's) and run `up -d` again. Keycloak migrates its database at the start; going back needs the backup.

After a [renewed certificate](#renew), or a changed `deploy/keycloak/nginx.conf`:

```sh
docker compose -f deploy/compose.keycloak.yaml restart proxy
```

### Change the realm later

The realm file is imported only while the realm does not exist. [Further identity providers](#further-identity-providers) and the [second factor](#a-realm-that-exists) have steps of their own. A change of the file, or of `PARTITION_WEB_URL`, changes nothing by itself. Make the change with `kc`, for example a new address of the web app:

```sh
kc get clients -r partition -q clientId=partition-web --fields id
kc update clients/<id of that answer> -r partition \
  -s 'redirectUris=["https://<server name>:<port>/"]' -s 'webOrigins=["https://<server name>:<port>"]'
```

A realm made before the role `partition-prompt-editor` existed has it not; make it, then give it to a person as in [First account](#first-account):

```sh
kc create roles -r partition -s name=partition-prompt-editor -s 'description=Changes prompts'
```

Or import the file anew. **This removes every account of the realm**; new accounts also have new ids.

```sh
kc delete realms/partition
docker compose -f deploy/compose.keycloak.yaml up -d --force-recreate keycloak
```

A new `KEYCLOAK_DB_PASSWORD` in `deploy/.env` does not change the database user. Set the same one there with `docker compose -f deploy/compose.yaml exec postgres psql -U partition -c '\password keycloak'`, then run `up -d`.

### Stop and removal of Keycloak

```sh
docker compose -f deploy/compose.keycloak.yaml stop    # accounts stay
docker compose -f deploy/compose.keycloak.yaml down    # containers only, the database stays
```

To remove it for good, after `down` and while the store runs; all accounts are lost:

```sh
docker compose -f deploy/compose.yaml exec -T postgres dropdb -U partition keycloak
docker compose -f deploy/compose.yaml exec -T postgres dropuser -U partition keycloak
```

Compose needs the values of `deploy/.env` for `stop` and `down`, so delete that file afterwards, with `keycloak.crt` and `keycloak.key`. Run `down` before you run `down` on the store, whose network Keycloak uses. After a reboot Keycloak stays stopped until you start it again, unless you added the [restart policies](services.md#run-as-services).

## Web listener

It needs an identity provider, the [`web` section](configuration.md#web-app) of `partition.yaml` and a certificate of the [CA for browsers](#certificates-for-browsers). Make the certificate where `ca.crt` and `ca.key` are, as under [Make](#make), then start the dispatcher with the web flags:

```sh
partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key \
  --web-listen <server LAN address>:8446 --web-cert web.crt --web-key web.key
```

`--web-listen`, `--web-cert` and `--web-key` go together; without them nothing new listens. As `--listen`, `--web-listen` refuses an address with no host or one of every interface. No exchange of workers and no read token exists on this listener, and nothing of the app on the other one. `GET /v1/me` says who is signed in; a new account answers 403 with its `sub`, which `partition user link <user> <sub>` [links to a user](configuration.md#web-app). The log names the reason a token was refused, never the token. The web app has port 8446, here and in the compose file: 8444 is that of the [log viewer](logs.md#logs-seq-on-server), 8445 that of [Keycloak](#sign-in-keycloak-on-server).

For the Keycloak of `deploy/`, with `ca.crt` of `partition cert ca` beside `partition.yaml`:

```yaml
web:
  issuer: https://<server name>:8445/realms/partition
  audience: partition-dispatcher
  client_id: partition-web
  cli_client_id: partition-cli
  keys_url: https://<server name>:8445/realms/partition/protocol/openid-connect/certs
  ca_file: ca.crt
  roles_claim: realm_access.roles
  admin_role: partition-admin
  operator_role: partition-operator
  prompt_editor_role: partition-prompt-editor
```

## Open the app

On a device with the [CA installed](#install-the-ca-on-a-device), open `https://<server name>:8446/`, the address of `--web-listen`, which `PARTITION_WEB_URL` of [Keycloak](#sign-in-keycloak-on-server) has to name. Sign in with your [account](#first-account) and its [second factor](#second-factor); the account needs a [link to a user](configuration.md#web-app). After the sign-in you are at the address you asked for.
