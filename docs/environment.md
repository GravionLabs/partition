# Environment variables

Every variable of partition that starts with `PARTITION_`, with who reads it. The link names a file of the repository that reads it, or, for one a session or a person reads, the one that sets or uses it. A test compares the page with the code, the scripts and `deploy/`.

## The binary

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_DATABASE_URL` | `dispatch` and the commands that use the database: [`store.go`](../cmd/partition/store.go); a worker looks only whether it is set, for the [preconditions of fenced sessions](worker.md#preconditions-of-fenced-sessions): [`dispatcherreach.go`](../internal/worker/dispatcherreach.go) | the URL of the database; [commands](commands.md) lists who needs it |
| `PARTITION_GITHUB_APP_ID` | `dispatch`, `repo check`, `replay check` and `replay start`: [`config.go`](../internal/config/config.go) | the App ID of the GitHub App; comes before `github.app_id` |
| `PARTITION_GITHUB_APP_KEY_FILE` | `dispatch`, `repo check`, `replay check` and `replay start`: [`config.go`](../internal/config/config.go) | the file of the private key; comes before `github.app_key_file` |
| `PARTITION_SERVICE` | `dispatch` and `worker`: [`service.go`](../internal/restart/service.go) | the service a unit runs them as, set in the [unit files](services.md#run-as-services) |
| `PARTITION_WORKER_HELPER` | `worker`: [`helper.go`](../internal/worker/helper.go) | set by a worker for the [helper](worker.md#exchange-for-the-installed-binary) it starts; not for a person |
| `PARTITION_WORKER_EXCHANGE` | `worker`: [`helper.go`](../internal/worker/helper.go) | what a worker hands to the binary it [replaces itself](worker.md#exchange-for-the-installed-binary) with; not for a person |
| `PARTITION_EXCHANGE_STOPPED` | `dispatch`: [`exchange.go`](../cmd/partition/exchange.go) | set by the dispatcher for the process it [exchanges](updating.md#exchange-the-running-dispatcher) itself for; not for a person |
| `PARTITION_UPDATE_STARTED` | `update`: [`updateweb.go`](../cmd/partition/updateweb.go) | set by the dispatcher for the [update it starts](updating.md#update-partition-in-the-web-app) for a person in the web app; not for a person |

## A session of a worker

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_RESULT` | the session: [`session.go`](../internal/worker/session.go) | the file the session writes its result to; the worker sets it |
| `PARTITION_SESSION_MARK` | `worker`: [`leftovers.go`](../internal/worker/leftovers.go) | the [session mark](../GLOSSARY.md#session-mark), by which the worker ends [what a session left](worker.md#what-a-session-leaves-behind); the worker sets it |
| `PARTITION_TIER` | the session and its hooks: [`environment.go`](../internal/worker/environment.go) | the tier of the job; the worker sets it |
| `PARTITION_VERSION` | a [deploy command](worker.md#deployment): [`deploy.go`](../internal/worker/deploy.go) | the version of the release to deploy; the worker sets it, no session gets it |

## The user units

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_LISTEN` | `partition-dispatcher.service`: [`partition-dispatcher.service`](../deploy/partition-dispatcher.service) | the address of `dispatch --listen` |
| `PARTITION_DISPATCH_FLAGS` | `partition-dispatcher.service`: [`partition-dispatcher.service`](../deploy/partition-dispatcher.service) | further flags of `dispatch` |
| `PARTITION_DISPATCHER_URL` | `partition-worker@.service`: [`partition-worker@.service`](../deploy/partition-worker@.service) | the address of `worker --dispatcher` |
| `PARTITION_WORKER_FLAGS` | `partition-worker@.service`: [`partition-worker@.service`](../deploy/partition-worker@.service) | further flags of `worker` |

## The compose files and sign-in

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_IMAGE` | Compose, the dispatcher: [`compose.dispatcher.yaml`](../deploy/compose.dispatcher.yaml) | the image of the dispatcher |
| `PARTITION_UID` | Compose, the dispatcher: [`compose.dispatcher.yaml`](../deploy/compose.dispatcher.yaml) | the user the container runs as |
| `PARTITION_GID` | Compose, the dispatcher: [`compose.dispatcher.yaml`](../deploy/compose.dispatcher.yaml) | the group the container runs as |
| `PARTITION_CONFIG_DIR` | Compose, the dispatcher: [`compose.dispatcher.yaml`](../deploy/compose.dispatcher.yaml) | the folder with `partition.yaml`, mounted read-only |
| `PARTITION_BIND_ADDRESS` | Compose, the dispatcher and web app: [`compose.dispatcher.yaml`](../deploy/compose.dispatcher.yaml), [`compose.dispatcher.web.yaml`](../deploy/compose.dispatcher.web.yaml) | the address the [ports](ports.md) are published on |
| `PARTITION_PORT` | Compose, the dispatcher: [`compose.dispatcher.yaml`](../deploy/compose.dispatcher.yaml) | the port of the worker listener |
| `PARTITION_WEB_PORT` | Compose, the web app: [`compose.dispatcher.web.yaml`](../deploy/compose.dispatcher.web.yaml) | the port of the web listener |
| `PARTITION_NETWORK` | Compose, the sign-in: [`compose.keycloak.yaml`](../deploy/compose.keycloak.yaml) | the network of the database |
| `PARTITION_WEB_URL` | Compose, Keycloak and its check: [`compose.keycloak.yaml`](../deploy/compose.keycloak.yaml), [`check.sh`](../deploy/keycloak/check.sh), [`realm-partition.json`](../deploy/keycloak/realm-partition.json) | the address of the web app, for its redirect |
| `PARTITION_PROVIDER_STANDIN` | `keycloak/check.sh`: [`check.sh`](../deploy/keycloak/check.sh) | only the stand-in of the tests sets it, to allow a provider without TLS |

## The demo and its pictures

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_DEMO_PORT` | `demo.sh` and `compose.demo.yaml`: [`demo.sh`](../scripts/demo.sh), [`compose.demo.yaml`](../deploy/compose.demo.yaml) | the port of the demo, default 8449 |
| `PARTITION_DEMO_PROJECT` | `demo.sh`: [`demo.sh`](../scripts/demo.sh) | the Compose project of the demo, default `partition-demo` |
| `PARTITION_DEMO_IMAGE` | `demo.sh`, `screenshots.sh` and `compose.demo.yaml`: [`demo.sh`](../scripts/demo.sh), [`screenshots.sh`](../scripts/screenshots.sh), [`compose.demo.yaml`](../deploy/compose.demo.yaml) | an image to run instead of building one |
| `PARTITION_DEMO_BUILD_TAG` | `demo.sh`: [`demo.sh`](../scripts/demo.sh) | the name of the image that is built, default `partition-demo:local` |
| `PARTITION_DEMO_SINCE_MIDNIGHT` | `compose.demo.yaml`: [`compose.demo.yaml`](../deploy/compose.demo.yaml) | how long ago the day of the demo began; `demo.sh` sets it |
| `PARTITION_DEMO_CLOCK` | `demo load`, the dispatcher of a demo and `compose.demo.yaml`: [`clock.go`](../internal/demo/clock.go), [`compose.demo.yaml`](../deploy/compose.demo.yaml) | an RFC 3339 time the clock of a demo stands at; empty, the clock of the machine; `screenshots.sh` sets it |
| `PARTITION_SCREENSHOTS_DIR` | `screenshots.sh`: [`screenshots.sh`](../scripts/screenshots.sh) | where the pictures go, default `docs/images` |
| `PARTITION_SCREENSHOTS_PROJECT` | `screenshots.sh`: [`screenshots.sh`](../scripts/screenshots.sh) | the Compose project, which must not exist |
| `PARTITION_CHROME` | `screenshots.sh` and the browser tests: [`screenshots.sh`](../scripts/screenshots.sh), [`browser.go`](../internal/browsertest/browser.go) | the Chrome to drive, else one on the `PATH` |
| `PARTITION_UI_REVIEW_DIR` | `ui-review.mjs`: [`ui-review.mjs`](../scripts/ui-review.mjs) | where the pictures and measurements of a review go, outside the tree; default a new folder below the temporary folder |
| `PARTITION_UI_REVIEW_PAGES` | the list of pages of `deploy` for the review: [`ui_review_pages_test.go`](../deploy/ui_review_pages_test.go) | the file it writes the pages to; `ui-review.mjs` sets it |
| `PARTITION_UI_REVIEW_CLOCK` | the list of pages of `deploy` for the review: [`ui_review_pages_test.go`](../deploy/ui_review_pages_test.go) | the time the clock of the pages starts at; `ui-review.mjs` sets it |
| `PARTITION_PICTURES_CLOCK` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the time the clock of the pages starts at; `screenshots.sh` sets it |
| `PARTITION_PICTURES_ADDRESS` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the address of the demo; `screenshots.sh` sets it |
| `PARTITION_PICTURES_USER` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the user of the demo; `screenshots.sh` sets it |
| `PARTITION_PICTURES_PASSWORD` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the password of the demo, made for one run; `screenshots.sh` sets it |
| `PARTITION_PICTURES_DIR` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | where the test writes; `screenshots.sh` sets it |
| `PARTITION_PICTURES_PAGES` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the pages to take, all when empty; `screenshots.sh` sets it to its arguments |

## Tests, the gate and releases

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_LIVE` | the live tests: [`pinax_live_test.go`](../internal/github/pinax_live_test.go) | `1` runs the tests against GitHub |
| `PARTITION_TEST_DATABASE_URL` | the database tests: [`storetest.go`](../internal/store/storetest/storetest.go) | a Postgres 18 for the tests; `verify.sh` sets it |
| `PARTITION_TEST_FULL` | the tests of the flows: [`flow_test.go`](../internal/flow/flow_test.go) | `1` runs the random runs of the versions before the latest too |
| `PARTITION_STORETEST_CHILD` | the tests of `storetest`: [`storetest_test.go`](../internal/store/storetest/storetest_test.go) | set by a test for the process it starts |
| `PARTITION_GATE_TURN_FILE` | the [turn of the gate](gate.md#one-gate-at-a-time): [`verify.sh`](../scripts/verify.sh) | the file that turn is a lock on, default `/tmp/partition-gate.lock`; for tests |
| `PARTITION_TURN_FILE` | the [heavy tests of `deploy`](gate.md#heavy-tests-take-turns): [`turn.go`](../internal/turn/turn.go), [`screenshots.sh`](../scripts/screenshots.sh) | the file the turn is a lock on, default `/tmp/partition-deploy.lock`; for tests |
| `PARTITION_TURN_HELD` | `screenshots.sh`: [`screenshots.sh`](../scripts/screenshots.sh) | set by a caller that holds the turn, so the script takes none; the demo test sets it |
| `PARTITION_STANDIN` | the sign-in test of `deploy`: [`keycloak_standin_test.go`](../deploy/keycloak_standin_test.go) | `1` runs it against a stand-in provider |
| `PARTITION_SCREENSHOTS` | the browser tests: [`browser.go`](../internal/browsertest/browser.go) | a folder that gets a picture of each page |
| `PARTITION_GATE_SELECTOR` | `verify.sh`: [`verify.sh`](../scripts/verify.sh) | a folder whose selection replaces that of `scripts/`; CI sets it |
| `PARTITION_RELEASE_WITHOUT_APP` | `release-archives.sh`: [`release-archives.sh`](../scripts/release-archives.sh) | `1` allows archives without the web app, for tests |
| `PARTITION_RELEASE_PLATFORMS` | `release-archives.sh`: [`release-archives.sh`](../scripts/release-archives.sh) | other platforms than the four of a release, `os/arch` separated by spaces |
