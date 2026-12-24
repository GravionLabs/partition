# Ports

Every listener of partition and of what the compose files run beside it, with the default and where it is set. A test compares the tables with the compose files of [`deploy/`](../deploy/).

## Published by the compose files

"required" says that the file does not start without the variable. The variables of Compose are read from `deploy/.env`.

| Listener | Compose file | Service | Default address | Default port | Port in the container | Set with |
| :-- | :-- | :-- | :-- | :-- | :-- | :-- |
| the dispatcher, for workers, the read side and the webhooks | `compose.dispatcher.yaml` | `dispatcher` | `127.0.0.1` | `8443` | `8443` | `PARTITION_BIND_ADDRESS`, `PARTITION_PORT` |
| the [web app](running.md#web-app) of the dispatcher | `compose.dispatcher.web.yaml` | `dispatcher` | `127.0.0.1` | `8444` | `8444` | `PARTITION_BIND_ADDRESS`, `PARTITION_WEB_PORT` |
| Postgres of the dispatcher | `compose.yaml` | `postgres` | `127.0.0.1` | `5432` | `5432` | fixed |
| the sign-in, Keycloak behind its proxy | `compose.keycloak.yaml` | `proxy` | required | `8445` | `8443` | `KEYCLOAK_BIND_ADDRESS`, `KEYCLOAK_PORT` |
| the log viewer, UI and API | `compose.logs.yaml` | `seq` | required | `8444` | `443` | `SEQ_BIND_ADDRESS` |
| the log viewer, ingestion only | `compose.logs.yaml` | `seq` | required | `45341` | `45341` | `SEQ_BIND_ADDRESS` |
| the [demo](running.md#a-demo) | `compose.demo.yaml` | `proxy` | `127.0.0.1` | `8449` | `8443` | `PARTITION_DEMO_PORT` |
| Postgres of the tests | `compose.test.yaml` | `postgres` | `127.0.0.1` | a free one | `5432` | fixed |
| the stand-in provider of the tests | `compose.standin.yaml` | `keycloak` | `127.0.0.1` | `18480` | `18480` | `STANDIN_PORT` |

The web app and the log viewer have the same default port: on one address, give the web app another with `PARTITION_WEB_PORT`.

## Of the binary

Without a compose file the dispatcher listens where its flags say. They have no default, and an address of every interface is refused. The [user units](running.md#run-as-services) take `--listen` from `PARTITION_LISTEN` of their environment file.

| Flag of `partition dispatch` | Serves | Default |
| :-- | :-- | :-- |
| `--listen` | workers, the read side and the webhooks | none |
| `--web-listen` | the web app; without it there is none | none |
