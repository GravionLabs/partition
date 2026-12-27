# Quick start

A checklist from nothing to the first merged issue, with everything on one Linux machine, `server`. Do the steps in their order, in one directory. It explains no option: each step links to the page that does. `acme/shop`, `alice`, `<server name>` (the name of the machine in your network) and `<server LAN address>` stand for your own values.

## A first delivery

- [ ] **1. Have what you need.** A Linux machine with Docker with Compose, `git`, `gh` logged in and `claude` logged in; a repository on GitHub with a branch `main` and a check on its pull requests, since [a pull request without a check is never merged](flow.md#gates); the `partition` binary on your `PATH` and [the files of deploy](running.md#the-files-of-deploy) of the same version, in the directory you stay in.

  ```sh
  partition version
  ```

  Expect one line with the version, and a folder `deploy/` in the directory. Details: [prerequisites](running.md#prerequisites), [install from a release](running.md#install-from-a-release).

- [ ] **2. Create your GitHub App** and install it on the repository: [create your app](github-app.md#create-your-app), steps 1 to 4.

  Expect the App ID, and the private key in `~/.config/partition/app.pem` at mode 0600.

- [ ] **3. Start the database.** Set `POSTGRES_PASSWORD` in `deploy/.env` between the second and the third command, and put the same password into the URL.

  ```sh
  cp deploy/.env.example deploy/.env
  chmod 600 deploy/.env
  docker compose -f deploy/compose.yaml up -d
  export PARTITION_DATABASE_URL='postgres://partition:<password>@127.0.0.1:5432/partition?sslmode=disable'
  partition db migrate
  ```

  Expect the container to start and `db migrate` to print an `Applied migration <n>.` line for each. Set the variable again in each new terminal that runs a command of this page. Details: [database on server](running.md#1-database-on-server).

- [ ] **4. Make the certificate of the dispatcher.**

  ```sh
  partition cert init --host <server name>
  ```

  Expect `dispatcher.crt`, `dispatcher.key` and a fingerprint `sha256:<64 hex>`; keep the fingerprint. Details: [certificate on server](running.md#2-certificate-on-server).

- [ ] **5. Add your user, the repository and the token of the worker.**

  ```sh
  partition user create alice
  partition settings repo add acme/shop --base main --user alice --by alice
  partition user grant alice acme/shop
  partition settings repo on acme/shop --by alice
  (umask 077; partition token create alice server > server.token)
  ```

  Expect `Created user alice.`, the repository `switched off`, the grant, then `switched on`, and the token in `server.token`. Details: [the user, the repository and the tokens](running.md#3-the-user-the-repository-and-the-tokens).

- [ ] **6. Write `partition.yaml`.** Copy the example, set `github.app_id` and `github.app_key_file` of step 2, remove the line `pictures: [web/]`, then check the file and the repository.

  ```sh
  cp deploy/partition.example.yaml partition.yaml
  partition config check partition.yaml
  partition repo check --config partition.yaml acme/shop
  ```

  Expect `partition.yaml passes all checks.` and `yes` on every required line of `repo check`. With the line `pictures: [web/]` left in, every implement, review and fix job, whatever it changes, would wait for a worker with the tag `browser`, which the worker of step 8 does not have ([pictures of a change](flow.md#pictures-of-a-change)). Details: [configuration](running.md#4-configuration), [check a repository](running.md#check-a-repository).

- [ ] **7. Start the dispatcher** in a terminal of its own.

  ```sh
  partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key
  ```

  Expect `Dispatching on https://<server LAN address>:8443; stop with Ctrl-C.`, the command to stay in the foreground, and no `reconcile failed` in its log, which would mean that it cannot read the repository. Details: [start the dispatcher](running.md#5-start-the-dispatcher-on-server).

- [ ] **8. Start a worker** in a second terminal. Between the two commands, set `dispatcher_fingerprint` of step 4 in `worker.yaml`, and the account of your `claude` login in `harnesses[].accounts`.

  ```sh
  cp deploy/worker.example.yaml worker.yaml
  partition worker --dispatcher https://<server name>:8443 --token-file server.token --config worker.yaml
  ```

  Expect `Working for https://<server name>:8443; stop with Ctrl-C` and a log line with `msg=registered`; then it waits for jobs. Details: [start the workers](running.md#6-start-the-workers), [worker.md](worker.md).

- [ ] **9. Mark the first issue as ready,** in a terminal with `PARTITION_DATABASE_URL`. [What partition reads from an issue](issues.md) says how to write it.

  ```sh
  partition issue ready acme/shop#1
  ```

  Expect the text of the issue and a question; after `y`, `acme/shop#1 is marked as ready.` Details: [mark an issue as ready](items.md#mark-an-issue-as-ready).

- [ ] **10. Follow it** with a read token.

  ```sh
  (umask 077; partition token create-read alice > alice.read-token)
  partition status --dispatcher https://<server name>:8443 --token-file alice.read-token --fingerprint sha256:<64 hex>
  ```

  Expect your worker under **Workers**, the issue under **Waiting** or **Running** after the dispatcher has read GitHub, and in the end a merged pull request and the item counted as merged. Details: [read the state](watching.md#read-the-state); when it is handed to you, [what to do](handover.md). To end: [stop](running.md#stop).

## Optional: the web app

The first delivery needs none of this. The binary of a release holds the app.

- [ ] **11. Make the certificates for browsers** and [install the CA on your device](web-setup.md#install-the-ca-on-a-device).

  ```sh
  partition cert ca --host <server name>
  partition cert server --cert web.crt --key web.key
  partition cert server --cert keycloak.crt --key keycloak.key
  ```

  Expect `ca.crt`, `ca.key` and two pairs of certificate and key. Details: [certificates for browsers](web-setup.md#certificates-for-browsers).

- [ ] **12. Start Keycloak.** First set its variables in `deploy/.env` as [the table](web-setup.md#start) says.

  ```sh
  docker compose -f deploy/compose.keycloak.yaml up -d
  ```

  Expect, after about a minute, the discovery document from `curl --cacert ca.crt https://<server name>:8445/realms/partition/.well-known/openid-configuration`. Details: [sign-in](web-setup.md#sign-in-keycloak-on-server).

- [ ] **13. Make your account:** the [first administrator](web-setup.md#first-administrator), then the [first account](web-setup.md#first-account).

  Expect an account with a temporary password and the role `partition-operator`.

- [ ] **14. Serve the web app.** Add the `web` section of [web listener](web-setup.md#web-listener) to `partition.yaml`, stop the dispatcher of step 7 with Ctrl-C and start it with the web flags.

  ```sh
  partition dispatch --listen <server LAN address>:8443 --config partition.yaml --cert dispatcher.crt --key dispatcher.key --web-listen <server LAN address>:8446 --web-cert web.crt --web-key web.key
  ```

  Expect `Serving the web app on https://<server LAN address>:8446.` below the line of step 7. Details: [web listener](web-setup.md#web-listener).

- [ ] **15. Link your account and open the control room.** Open `https://<server name>:8446/` and sign in, setting a password of your own the first time; the app says `Your account is not linked` and shows its id. In a terminal with `PARTITION_DATABASE_URL`, link it, then load the page again.

  ```sh
  partition user link alice <id>
  ```

  Expect `Linked account <id> to user alice.`, then the control room open in your browser. Details: [open the app](web-setup.md#open-the-app), [the control room](web-app.md#the-control-room).
