# Contract and Model generation

| Tool | Fixed version |
|---|---:|
| goctl | `v1.9.2`, built with local Go 1.24.10 |
| protoc | `29.3` |
| protoc-gen-go | `v1.36.5` |
| protoc-gen-go-grpc | `v1.5.1` |
| relayim-modelgen | repository source at the current commit |

`make tools` installs external binaries under ignored `.tools/`. The installer
supports Darwin/Linux on arm64 and x86-64 and uses a fixed protoc release URL.

```sh
make generate
make generate-api
make generate-rpc
make generate-model
```

- HTTP: `api/relayim.api` -> `service/contract/httpgen`.
- RPC: `service/user/rpc/user.proto` -> `service/user/rpc/pb` and
  `service/user/rpc/generated`.
- Model: `migrations/000002_create_domain_schema.up.sql` ->
  `service/model/generated/models_gen.go`.

goctl 1.9.2 cannot parse the composite `user_session` primary key in the
multi-table DDL. RelayIM therefore uses checked-in `cmd/relayim-modelgen` for
base row types and table metadata. This deterministic generator reads the
migration directly; migrations remain the only schema source. Custom SQL and
transaction methods live in `service/model/store.go` and are not overwritten.

RelayIM templates replace goctl placeholder Logic bodies with explicit HTTP/RPC
not-implemented errors. Files marked `Code generated` must not be edited by
hand. Re-running `make generate` must leave generated and contract paths clean.
