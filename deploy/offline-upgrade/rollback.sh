#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$script_dir/common.sh"
backup="${1:-}"
[[ -n "$backup" && -f "$backup/state.env" && -f "$backup/compose.before.json" ]] || die "Usage: bash rollback.sh /opt/sub2api-backups/costfix-REVISION-TIMESTAMP"
[[ $EUID -eq 0 ]] || die "Run as root."
source "$backup/state.env"
if [[ "${SUB2API_RELEASE_LOCK_HELD:-0}" != 1 ]]; then
  exec 9>/opt/sub2api-release.lock
  flock -n 9 || die "Another deployment or rollback is running."
fi
[[ "$(docker image inspect -f '{{.Id}}' "$rollback_image")" == "$previous_id" ]] || die "Previous image is unavailable or changed."
docker compose --project-name "$project" --project-directory "$deploy_dir" \
  -f "$backup/compose.before.json" -f "$backup/rollback.override.yml" config --quiet
docker compose --project-name "$project" --project-directory "$deploy_dir" \
  -f "$backup/compose.before.json" -f "$backup/rollback.override.yml" \
  up -d --no-deps --no-build --force-recreate --pull never "$service"
wait_healthy "$app_container" || die "Previous image did not become healthy."
[[ "$(docker inspect -f '{{.Image}}' "$app_container")" == "$previous_id" ]] || die "Rollback image mismatch."
docker exec "$app_container" /app/sub2api -version
info "Previous image restored. Database and customer balances were not restored or overwritten."
