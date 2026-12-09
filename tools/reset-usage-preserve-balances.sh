#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

bundle="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
[[ $EUID -eq 0 ]] || { echo 'Run as root in Xshell.' >&2; exit 1; }
cd -- "$bundle"
sha256sum --check SHA256SUMS
docker inspect sub2api sub2api-postgres >/dev/null
[[ "$(docker inspect -f '{{.State.Running}}' sub2api)" == true ]] || {
  echo 'The app must initially be running.' >&2; exit 1;
}
exec 9>/opt/sub2api-release.lock
flock -n 9 || { echo 'Another maintenance operation is running.' >&2; exit 1; }

backup="$(mktemp -d /opt/sub2api-usage-backup-XXXXXXXX)"
chmod 700 "$backup"
cp -- reset-usage-preserve-balances.sql reset-usage-preserve-balances.sh SHA256SUMS "$backup/"
stopped=0
resume_app() {
  local rc=$?
  trap - EXIT
  if (( stopped )); then
    if ! docker start sub2api >/dev/null; then
      echo 'Application restart failed. Run: docker start sub2api' >&2
      rc=1
    fi
  fi
  printf 'Backup directory: %s\n' "$backup"
  exit "$rc"
}
trap resume_app EXIT
stopped=1
docker stop --time 120 sub2api >/dev/null

# Keep payment/settlement tables. Abort if async work is not yet settled.
docker exec -i sub2api-postgres sh -ec '
  export PGPASSWORD="${POSTGRES_PASSWORD:-}"
  exec psql -X -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}"
' <<'SQL'
DO $$
DECLARE n bigint;
BEGIN
  IF to_regclass('public.runway_video_tasks') IS NOT NULL THEN
    EXECUTE 'SELECT count(*) FROM public.runway_video_tasks WHERE settled = false' INTO n;
    IF n > 0 THEN RAISE EXCEPTION '% unsettled Runway tasks; app will restart, wait before retrying', n; END IF;
  END IF;
  IF to_regclass('public.batch_image_jobs') IS NOT NULL THEN
    EXECUTE 'SELECT count(*) FROM public.batch_image_jobs WHERE settled_at IS NULL' INTO n;
    IF n > 0 THEN RAISE EXCEPTION '% unsettled batch image jobs; inspect before retrying', n; END IF;
  END IF;
END $$;
SQL

# Backup before the destructive transaction. Never restore it automatically.
docker exec sub2api-postgres sh -ec '
  export PGPASSWORD="${POSTGRES_PASSWORD:-}"
  exec pg_dump -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}" -Fc
' > "$backup/database.dump"
[[ -s "$backup/database.dump" ]]
docker exec -i sub2api-postgres pg_restore -l < "$backup/database.dump" > "$backup/backup-contents.txt"

docker exec -i sub2api-postgres sh -ec '
  export PGPASSWORD="${POSTGRES_PASSWORD:-}"
  exec psql -X -v ON_ERROR_STOP=1 -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}"
' < reset-usage-preserve-balances.sql > "$backup/cleanup.log" 2>&1 || {
  cat "$backup/cleanup.log" >&2
  echo 'Cleanup transaction failed; it was rolled back.' >&2
  exit 1
}
cat "$backup/cleanup.log"
docker start sub2api >/dev/null
stopped=0

for ((i=0; i<45; i++)); do
  if curl -fsS --max-time 3 http://127.0.0.1:8080/health > "$backup/health.json"; then
    echo 'Done: usage history cleared; protected data verified unchanged.'
    cat "$backup/health.json"
    exit 0
  fi
  sleep 2
done
echo 'Cleanup committed, but health check did not pass. Inspect docker logs sub2api.' >&2
exit 1
