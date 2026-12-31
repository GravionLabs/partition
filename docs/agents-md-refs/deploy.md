# The files of `deploy/`, for agents

partition brings example files for services in `deploy/`, but installs and enables nothing, and has no system unit and no timer of the system, such as a systemd timer or cron ([ADR 0011](../adr/0011-dispatcher-and-workers-may-run-as-services-of-a-person.md)). The dispatcher goes by its own clock.
