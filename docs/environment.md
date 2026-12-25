# Environment variables

Every variable of partition that starts with `PARTITION_`, with who reads it. The link names a file of the repository that reads it, or, for one a session or a person reads, the one that sets or uses it. A test compares the page with the code, the scripts and `deploy/`.

## The binary

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_DATABASE_URL` | `dispatch` and the commands that use the database: [`store.go`](../cmd/partition/store.go) | the URL of the database; [commands](commands.md) lists who needs it |
| `PARTITION_GITHUB_APP_ID` | `dispatch` and `repo check`: [`config.go`](../internal/config/config.go) | the App ID of the GitHub App; comes before `github.app_id` |
| `PARTITION_GITHUB_APP_KEY_FILE` | `dispatch` and `repo check`: [`config.go`](../internal/config/config.go) | the file of the private key; comes before `github.app_key_file` |
| `PARTITION_SERVICE` | `dispatch` and `worker`: [`service.go`](../internal/restart/service.go) | the service a unit runs them as, set in the [unit files](running.md#run-as-services) |
| `PARTITION_EXCHANGE_STOPPED` | `dispatch`: [`exchange.go`](../cmd/partition/exchange.go) | set by the dispatcher for the process it [exchanges](running.md#exchange-the-running-dispatcher) itself for; not for a person |

## A session of a worker

| Variable | Read by | What it is |
| :-- | :-- | :-- |
| `PARTITION_RESULT` | the session: [`session.go`](../internal/worker/session.go) | the file the session writes its result to; the worker sets it |
| `PARTITION_TIER` | the session and its hooks: [`session.go`](../internal/worker/session.go) | the tier of the job; the worker sets it |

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
| `PARTITION_SCREENSHOTS_DIR` | `screenshots.sh`: [`screenshots.sh`](../scripts/screenshots.sh) | where the pictures go, default `docs/images` |
| `PARTITION_SCREENSHOTS_PROJECT` | `screenshots.sh`: [`screenshots.sh`](../scripts/screenshots.sh) | the Compose project, which must not exist |
| `PARTITION_CHROME` | the browser tests: [`browser.go`](../internal/browsertest/browser.go) | the Chrome to drive, else one on the `PATH` |
| `PARTITION_DEMO_CLOCK` | `demo load`, the dispatcher of a demo and `compose.demo.yaml`: [`clock.go`](../internal/demo/clock.go), [`compose.demo.yaml`](../deploy/compose.demo.yaml) | an RFC 3339 time the clock of a demo stands at; empty, the clock of the machine; `screenshots.sh` sets it |
| `PARTITION_PICTURES_CHROME` | `screenshots.sh` and the picture test of `deploy`: [`screenshots.sh`](../scripts/screenshots.sh), [`screenshots_test.go`](../deploy/screenshots_test.go) | another Chrome than the pinned one, for a look; `--check` ignores it |
| `PARTITION_PICTURES_CLOCK` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the time the clock of the pages starts at; `screenshots.sh` sets it |
| `PARTITION_PICTURES_AGAINST` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the folder whose pictures are compared, none when empty; `screenshots.sh --check` sets it |
| `PARTITION_PICTURES_KEEP` | the picture test of `deploy`: [`screenshots_test.go`](../deploy/screenshots_test.go) | the folder that gets the new pictures that differ; `screenshots.sh --check` sets it |
| `PARTITION_PICTURES_NETWORK` | `pictures-chrome.sh`: [`pictures-chrome.sh`](../scripts/pictures-chrome.sh) | the network of the demo; `screenshots.sh` sets it |
| `PARTITION_PICTURES_PORT` | `pictures-chrome.sh`: [`pictures-chrome.sh`](../scripts/pictures-chrome.sh) | the port the demo is known by; `screenshots.sh` sets it |
| `PARTITION_PICTURES_LABEL` | `pictures-chrome.sh`: [`pictures-chrome.sh`](../scripts/pictures-chrome.sh) | the label of the container of the Chrome; `screenshots.sh` sets it |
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
| `PARTITION_TEST_FULL` | the tests of the flows: [`flow_test.go`](../internal/flow/flow_test.go) | `1` runs the random runs of older versions too |
| `PARTITION_STORETEST_CHILD` | the tests of `storetest`: [`storetest_test.go`](../internal/store/storetest/storetest_test.go) | set by a test for the process it starts |
| `PARTITION_STANDIN` | the sign-in test of `deploy`: [`keycloak_standin_test.go`](../deploy/keycloak_standin_test.go) | `1` runs it against a stand-in provider |
| `PARTITION_SCREENSHOTS` | the browser tests: [`browser.go`](../internal/browsertest/browser.go) | a folder that gets a picture of each page |
| `PARTITION_GATE_SELECTOR` | `verify.sh`: [`verify.sh`](../scripts/verify.sh) | a folder whose selection replaces that of `scripts/`; CI sets it |
| `PARTITION_RELEASE_WITHOUT_APP` | `release-archives.sh`: [`release-archives.sh`](../scripts/release-archives.sh) | `1` allows archives without the web app, for tests |
| `PARTITION_RELEASE_PLATFORMS` | `release-archives.sh`: [`release-archives.sh`](../scripts/release-archives.sh) | other platforms than the four of a release, `os/arch` separated by spaces |
