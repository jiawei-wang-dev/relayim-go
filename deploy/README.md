# Deployment assets

`compose/docker-compose.yml` is the complete local RelayIM stack: application
processes, MySQL, Redis, Kafka, etcd, MinIO, Canal, Prometheus, Grafana, and the
Kafka/Redis exporters. Images are pinned; no service uses `latest`.

Prometheus configuration and Grafana provisioning live under `observability/`.
They are bind-mounted read-only so the datasource and both RelayIM dashboards
are recreated deterministically. Prometheus and Grafana data use named volumes.

Copy `.env.example` to `.env`, replace every `CHANGE_ME`, then use:

```sh
make observability-up
make observability-health
make observability-down
```

The `observability-up` target starts the complete Compose stack because healthy
dashboards require real application, broker, and datastore targets. `down`
stops the Compose project but preserves named volumes. `make compose-reset`
is the explicit destructive reset that removes this project's local volumes.
