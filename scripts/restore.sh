#!/bin/sh
set -eu
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then echo "usage: $0 <dump-file>" >&2; exit 2; fi
# Stop application, notification and backup writers before replacing database state.
docker compose stop earnest backup
docker compose up -d --wait postgres
docker compose exec -T postgres pg_restore --username=earnest --dbname=earnest --clean --if-exists --exit-on-error < "$1"
# Let Compose interpolate its own Postgres credentials, including .env.
# An empty override selects the local default even with an external app DSN.
EARNEST_DATABASE_URL= docker compose run --rm --no-deps earnest generation rotate
# Resume backups only after the restored database has a new generation.
docker compose start backup
echo 'Restore and generation rotation complete. Backup restarted; start the application when ready.'
