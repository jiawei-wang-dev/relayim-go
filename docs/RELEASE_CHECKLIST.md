# Release checklist

Run from a clean checkout with Go 1.24.10 and `GOTOOLCHAIN=local`.

## Code and contracts

- `make generate` twice leaves no generated difference.
- `go mod tidy`, `go mod verify`, `go test ./...`, `go vet ./...`, and
  `go test -race ./...` pass.
- Contract tests report 43 HTTP routes, zero AI routes, six User RPC methods,
  eleven compatibility tables, and two reliability tables.
- `git diff --check` and `git diff --exit-code` pass at the clean boundary.

## Deployment

- `docker compose ... config --quiet`, `make compose-reset`, `make compose-up`,
  `make health`, `make e2e`, and fault recovery pass from empty state.
- Images and generator tools use fixed versions; no `latest` exists.
- Containers run nonroot and `.dockerignore` excludes source-risk material.
- Only the intended RelayIM Compose project/volumes are reset.

## Security and repository hygiene

- `./scripts/check-no-secrets.sh` passes.
- No tracked `.env`, archive, DOCX, reference/course file, runtime data, secret,
  credential, oversized artifact, `.DS_Store`, or old product brand exists.
- Logs/DLQs contain no token, password, verification code, presigned URL, raw
  poison payload, or configured secret.
- Markdown links resolve, scripts are executable, and filename casing works on
  Linux.
- Any externally exposed reference credentials have been rotated by their
  owner.

## Human release decisions

- Review every open item in [known issues](KNOWN_ISSUES.md) and
  [limitations](LIMITATIONS.md).
- Establish source provenance and a real license per
  [source and license](SOURCE_AND_LICENSE.md).
- Replace local placeholders with managed secrets, production TLS/HA/backups,
  resource policy, monitoring, alerting, and a tested restore/runbook.
- Create a tag or GitHub Release only after explicit owner approval. The
  autonomous rebuild intentionally performs neither and never pushes.
