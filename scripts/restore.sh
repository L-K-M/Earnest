#!/bin/sh
set -eu
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then echo "usage: $0 <dump-file>" >&2; exit 2; fi
# Stop application, notification and backup writers before replacing database state.
docker compose stop earnest backup
docker compose up -d postgres
docker compose exec -T postgres pg_restore --username=earnest --dbname=earnest --clean --if-exists --exit-on-error < "$1"
# Rotate the restored Compose database even when the app normally uses an
# external DSN. Pass the value through the environment, not the command line.
restore_dsn="postgres://earnest:${EARNEST_DB_PASSWORD:-earnest}@postgres:5432/earnest"
# Failure leaves the application stopped, so an unrotated database is not served.
EARNEST_DATABASE_URL="$restore_dsn" docker compose run --rm --no-deps -e EARNEST_DATABASE_URL earnest generation rotate
# Resume backups only after the restored database has a new generation.
docker compose start backup
echo 'Restore and generation rotation complete. Backup restarted; start the application when ready.'
