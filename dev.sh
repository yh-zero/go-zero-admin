#!/bin/sh
set -eu
command -v go >/dev/null || { echo "开发工具需要 go-zero-admin/go.mod 指定的 Go 版本。免编译运行请参考 README。" >&2; exit 1; }
root=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
export GOZERO_DEV_CALLER="$PWD"
exec go -C "$root/go-zero-admin" run -mod=readonly ./pkg/cmd/dev "$@"
