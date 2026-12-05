#!/bin/sh
# Restic encrypts snapshots before writing them to the configured repository.
# Only completed RICHME archives are selected; live SQLite/WAL files are excluded.
set -eu
umask 077
: "${RESTIC_REPOSITORY:?Configure an encrypted backup repository}"
: "${RESTIC_PASSWORD_FILE:?Configure a private restic password file}"
richme_source=${RICHME_BACKUP_SOURCE:-/var/lib/richme/backups}
richme_host=${RICHME_BACKUP_HOST:-richme-production}
command -v restic >/dev/null 2>&1 || { echo 'restic is required' >&2; exit 1; }
[ -f "$RESTIC_PASSWORD_FILE" ] || { echo 'Restic password file is missing' >&2; exit 1; }
restic cat config >/dev/null
set --
for richme_archive in "$richme_source"/richme-backup-*.zip; do
    [ -f "$richme_archive" ] && [ ! -L "$richme_archive" ] || continue
    set -- "$@" "$richme_archive"
done
[ "$#" -gt 0 ] || { echo 'No complete RICHME archive exists; offsite backup was not started' >&2; exit 1; }
restic backup --host "$richme_host" --tag richme -- "$@"
restic check
restic forget --host "$richme_host" --tag richme --keep-daily 30 --keep-weekly 12 --keep-monthly 12 --prune
