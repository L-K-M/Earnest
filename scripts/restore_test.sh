#!/bin/sh
set -eu
script_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT HUP INT TERM
mkdir "$scratch/bin"
cat > "$scratch/bin/docker" <<'EOF'
#!/bin/sh
{
    printf 'url=%s' "${EARNEST_DATABASE_URL-}"
    for argument do printf ' %s' "$argument"; done
    printf '\n'
} >> "$DOCKER_LOG"
if [ "${FAKE_DOCKER_FAIL:-}" = pg_restore ]; then
    for argument do
        if [ "$argument" = pg_restore ]; then exit 42; fi
    done
fi
if [ "${FAKE_DOCKER_FAIL:-}" = rotate ]; then
    for argument do
        if [ "$argument" = rotate ]; then exit 42; fi
    done
fi
EOF
chmod +x "$scratch/bin/docker"
export PATH="$scratch/bin:$PATH" DOCKER_LOG="$scratch/docker.log"
printf 'fixture dump' > "$scratch/backup.dump"

run_restore() {
    : > "$DOCKER_LOG"
    EARNEST_DATABASE_URL=postgres://external.invalid/earnest EARNEST_DB_PASSWORD=fixture-password \
        sh "$script_dir/restore.sh" "$scratch/backup.dump" > "$scratch/output" 2>&1
}

run_restore
failed=0
require_log() {
    if ! grep -F -- "$2" "$DOCKER_LOG" >/dev/null; then
        echo "FAIL: $1" >&2
        failed=1
    fi
}
require_log 'restore did not stop the backup writer' 'compose stop earnest backup'
require_log 'rotation did not override the external database URL' 'url=postgres://earnest:fixture-password@postgres:5432/earnest compose run'
require_log 'restore did not restart the backup writer' 'compose start backup'
if [ "$failed" -ne 0 ]; then
    cat "$DOCKER_LOG" >&2
    exit 1
fi

if FAKE_DOCKER_FAIL=pg_restore run_restore; then
    echo 'FAIL: pg_restore failure was reported as success' >&2
    exit 1
fi
if grep -F 'generation rotate' "$DOCKER_LOG" >/dev/null || grep -F 'compose start backup' "$DOCKER_LOG" >/dev/null; then
    echo 'FAIL: pg_restore failure continued to rotation or backup restart' >&2
    exit 1
fi

if FAKE_DOCKER_FAIL=rotate run_restore; then
    echo 'FAIL: rotation failure was reported as success' >&2
    exit 1
fi
if grep -F 'compose start backup' "$DOCKER_LOG" >/dev/null; then
    echo 'FAIL: rotation failure restarted the backup writer' >&2
    exit 1
fi

echo 'PASS: restore targets Compose Postgres and quiesces writers'
