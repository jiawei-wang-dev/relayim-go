#!/bin/sh
set -eu

tools_dir=${1:-.tools}
goctl_version=1.9.2
protoc_version=29.3
protoc_gen_go_version=1.36.5
protoc_gen_go_grpc_version=1.5.1

mkdir -p "$tools_dir/bin" "$tools_dir/include"
tools_dir=$(cd "$tools_dir" && pwd)

if ! "$tools_dir/bin/goctl" --version 2>/dev/null | grep "version $goctl_version " >/dev/null; then
  GOBIN="$tools_dir/bin" GOTOOLCHAIN=local go install "github.com/zeromicro/go-zero/tools/goctl@v$goctl_version"
fi
if ! "$tools_dir/bin/protoc-gen-go" --version 2>/dev/null | grep "v$protoc_gen_go_version" >/dev/null; then
  GOBIN="$tools_dir/bin" GOTOOLCHAIN=local go install "google.golang.org/protobuf/cmd/protoc-gen-go@v$protoc_gen_go_version"
fi
if ! "$tools_dir/bin/protoc-gen-go-grpc" --version 2>/dev/null | grep "$protoc_gen_go_grpc_version" >/dev/null; then
  GOBIN="$tools_dir/bin" GOTOOLCHAIN=local go install "google.golang.org/grpc/cmd/protoc-gen-go-grpc@v$protoc_gen_go_grpc_version"
fi

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) protoc_asset="osx-aarch_64" ;;
  Darwin-x86_64) protoc_asset="osx-x86_64" ;;
  Linux-aarch64|Linux-arm64) protoc_asset="linux-aarch_64" ;;
  Linux-x86_64) protoc_asset="linux-x86_64" ;;
  *) echo "unsupported protoc platform: $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac

if ! "$tools_dir/bin/protoc" --version 2>/dev/null | grep "libprotoc $protoc_version" >/dev/null; then
  archive="$tools_dir/protoc-$protoc_version-$protoc_asset.zip"
  curl -fsSL "https://github.com/protocolbuffers/protobuf/releases/download/v$protoc_version/protoc-$protoc_version-$protoc_asset.zip" -o "$archive"
  unzip -oq "$archive" -d "$tools_dir"
fi

"$tools_dir/bin/goctl" --version
"$tools_dir/bin/protoc" --version
"$tools_dir/bin/protoc-gen-go" --version
"$tools_dir/bin/protoc-gen-go-grpc" --version
