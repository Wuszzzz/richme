#!/bin/sh
set -eu
richme_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
RICHME_VERSION=${RICHME_VERSION:-$(cat "$richme_root/server-go/internal/buildinfo/VERSION")}
export RICHME_VERSION
exec docker compose --project-directory "$richme_root" "$@"
