#!/bin/sh
set -eu
richme_platform=${1:-linux/amd64}
richme_version=${2:-$(cat "$(dirname -- "$0")/../server-go/internal/buildinfo/VERSION")}
case "$richme_platform" in linux/amd64|linux/arm64) ;; *) echo "Use linux/amd64 or linux/arm64" >&2; exit 1;; esac
case "$richme_version" in *[!a-zA-Z0-9.-]*|'') echo "Invalid version" >&2; exit 1;; esac
richme_project=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
richme_arch=${richme_platform#linux/}
richme_stage="$richme_project/dist/.stage-$richme_arch"
richme_archive="$richme_project/dist/richme-$richme_version-linux-$richme_arch.tar.gz"
mkdir -p "$richme_project/dist"
if [ -e "$richme_stage" ] || [ -e "$richme_archive" ]; then echo "Release output already exists; choose a new version or output directory." >&2; exit 1; fi
richme_docker() {
 if [ -n "${RICHME_DOCKER_CONFIG:-}" ] && [ -n "${RICHME_DOCKER_HOST:-}" ]; then docker --config "$RICHME_DOCKER_CONFIG" --host "$RICHME_DOCKER_HOST" "$@"
 elif [ -n "${RICHME_DOCKER_CONFIG:-}" ]; then docker --config "$RICHME_DOCKER_CONFIG" "$@"
 else docker "$@"; fi
}
richme_docker buildx build -f "$richme_project/deploy/linux/Dockerfile.cross" --platform "$richme_platform" --target release --build-arg "VERSION=$richme_version" --output "type=local,dest=$richme_stage" "$richme_project"
case "$(tar --version 2>/dev/null)" in
 *bsdtar*) tar --no-xattrs --no-acls --format=ustar --uid 0 --gid 0 --uname root --gname root -C "$richme_stage" -czf "$richme_archive" . ;;
 *) tar --format=ustar --owner=0 --group=0 --numeric-owner -C "$richme_stage" -czf "$richme_archive" . ;;
 esac
richme_filename=$(basename "$richme_archive")
(cd "$richme_project/dist"; if command -v sha256sum >/dev/null 2>&1; then sha256sum "$richme_filename" > "$richme_filename.sha256"; else shasum -a 256 "$richme_filename" > "$richme_filename.sha256"; fi)
echo "$richme_archive"
