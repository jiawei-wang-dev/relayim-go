#!/bin/sh
set -eu

repo_dir=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
target=${1:-all}
tools_dir=${TOOLS_DIR:-$repo_dir/.tools}
goctl_bin="$tools_dir/bin/goctl"
protoc_bin="$tools_dir/bin/protoc"
template_dir=$(mktemp -d "${TMPDIR:-/tmp}/relayim-goctl-templates.XXXXXX")
trap 'rm -rf "$template_dir"' EXIT

"$goctl_bin" template init --home "$template_dir" >/dev/null
cp "$repo_dir/tools/goctl-template/api/logic.tpl" "$template_dir/api/logic.tpl"
cp "$repo_dir/tools/goctl-template/api/handler.tpl" "$template_dir/api/handler.tpl"
cp "$repo_dir/tools/goctl-template/api/context.tpl" "$template_dir/api/context.tpl"
cp "$repo_dir/tools/goctl-template/api/main.tpl" "$template_dir/api/main.tpl"
cp "$repo_dir/tools/goctl-template/rpc/logic.tpl" "$template_dir/rpc/logic.tpl"
cp "$repo_dir/tools/goctl-template/rpc/logic-func.tpl" "$template_dir/rpc/logic-func.tpl"

generate_api() {
	api_work_file="$template_dir/relayim.api"
	cp "$repo_dir/api/relayim.api" "$api_work_file"
	rm -rf "$repo_dir/service/contract/httpgen"
	"$goctl_bin" api go \
		--api "$api_work_file" \
		--dir "$repo_dir/service/contract/httpgen" \
		--home "$template_dir" \
		--style gozero
	cp "$repo_dir/tools/goctl-template/api/runtime.go.tpl" "$repo_dir/service/contract/httpgen/runtime.go"
	find "$repo_dir/service/contract/httpgen" -type f -exec chmod 0644 {} +
}

generate_rpc() {
  rm -rf "$repo_dir/service/user/rpc/generated" "$repo_dir/service/user/rpc/pb"
  (
    cd "$repo_dir/service/user/rpc"
    PATH="$tools_dir/bin:$PATH" "$goctl_bin" rpc protoc user.proto \
      --go_out=pb \
      --go_opt=paths=source_relative \
      --go-grpc_out=pb \
      --go-grpc_opt=paths=source_relative \
      --zrpc_out=generated \
      --home "$template_dir" \
		--style gozero
	)
	find "$repo_dir/service/user/rpc/generated" "$repo_dir/service/user/rpc/pb" -type f -exec chmod 0644 {} +
}

generate_model() {
  rm -rf "$repo_dir/service/model/generated"
  GOTOOLCHAIN=local GOCACHE=${GOCACHE:-/private/tmp/relayim-go-cache} go run "$repo_dir/cmd/relayim-modelgen" \
    -migration "$repo_dir/migrations/000002_create_domain_schema.up.sql" \
    -output "$repo_dir/service/model/generated/models_gen.go"
}

case "$target" in
  api) generate_api ;;
  rpc) generate_rpc ;;
  model) generate_model ;;
  all) generate_api; generate_rpc; generate_model ;;
  *) echo "unknown generation target: $target" >&2; exit 1 ;;
esac

"$protoc_bin" --version >/dev/null
