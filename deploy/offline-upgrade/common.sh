#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

die() { printf '[ERROR] %s\n' "$*" >&2; exit 1; }
info() { printf '[INFO] %s\n' "$*"; }
wait_healthy() {
  local name="$1" state i
  for ((i=0; i<60; i++)); do
    state="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$name" 2>/dev/null || true)"
    [[ "$state" == healthy ]] && return 0
    [[ "$state" == exited || "$state" == dead ]] && return 1
    sleep 2
  done
  return 1
}

pg_psql() {
  docker exec -i "$db_container" sh -ec \
    'export PGPASSWORD="${POSTGRES_PASSWORD:-}"; exec psql -X -v ON_ERROR_STOP=1 -t -A -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}" -c "$1"' -- "$1"
}

check_pending() {
  local table query count
  for table in runway_video_tasks batch_image_jobs; do
    if [[ "$(pg_psql "SELECT to_regclass('public.${table}') IS NOT NULL;" | tr -d '[:space:]')" == t ]]; then
      case "$table" in
        runway_video_tasks) query="SELECT COUNT(*) FROM public.runway_video_tasks WHERE settled = false;" ;;
        batch_image_jobs) query="SELECT COUNT(*) FROM public.batch_image_jobs WHERE settled_at IS NULL;" ;;
      esac
      count="$(pg_psql "$query" | tr -d '[:space:]')"
      [[ "$count" =~ ^[0-9]+$ ]] || die "invalid pending task count"
      [[ "$count" == 0 ]] || die "Unsettled tasks in ${table}: ${count}; wait for settlement before upgrading."
    fi
  done
}
