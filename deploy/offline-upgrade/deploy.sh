#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
bundle="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$bundle/common.sh"
source "$bundle/release.env"
: "${image:?missing image}" "${revision:?missing revision}" "${short_revision:?missing short revision}"
app_container="${APP_CONTAINER:-sub2api}"
db_container="${DB_CONTAINER:-sub2api-postgres}"

[[ $EUID -eq 0 ]] || die "Run as root."
[[ "$(uname -m)" == x86_64 ]] || die "This package is linux/amd64 only."
for bin in docker flock; do command -v "$bin" >/dev/null || die "Missing command: $bin"; done
exec 9>/opt/sub2api-release.lock
flock -n 9 || die "Another deployment is running."
(cd "$bundle" && sha256sum -c SHA256SUMS)

previous_id="$(docker inspect -f '{{.Image}}' "$app_container")"
project="$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' "$app_container")"
service="$(docker inspect -f '{{index .Config.Labels "com.docker.compose.service"}}' "$app_container")"
deploy_dir="$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' "$app_container")"
config_csv="$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project.config_files"}}' "$app_container")"
[[ -n "$project" && -n "$service" && -d "$deploy_dir" && -n "$config_csv" ]] || die "Cannot discover the current Compose deployment; no containers changed."
[[ "$project" != '<no value>' && "$service" != '<no value>' ]] || die "Missing Compose labels."
IFS=',' read -r -a old_files <<< "$config_csv"
compose=(docker compose --project-name "$project" --project-directory "$deploy_dir")
[[ ! -f "$deploy_dir/.env" ]] || compose+=(--env-file "$deploy_dir/.env")
for file in "${old_files[@]}"; do
  [[ -f "$file" ]] || die "Missing existing Compose file: $file"
  compose+=(-f "$file")
done
"${compose[@]}" config --quiet
check_pending
docker load -i "$bundle/image.tar.gz"
next_id="$(docker image inspect -f '{{.Id}}' "$image")"
[[ "$(docker image inspect -f '{{.Architecture}}/{{.Os}}' "$image")" == amd64/linux ]] || die "Image architecture mismatch."
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")" == "$revision" ]] || die "Image revision mismatch."
[[ "$previous_id" != "$next_id" ]] || { info "This image is already running. No upgrade needed."; exit 0; }
docker run --rm --network none --entrypoint /app/sub2api "$image" -version

stamp="$(date -u +%Y%m%dT%H%M%SZ)"
backup="/opt/sub2api-backups/costfix-${short_revision}-${stamp}"
rollback_image="sub2api:rollback-${short_revision}-${stamp}"
mkdir -p "$backup"
docker tag "$previous_id" "$rollback_image"
"${compose[@]}" config --format json > "$backup/compose.before.json"
printf 'services:\n  %s:\n    image: %s\n' "$service" "$rollback_image" > "$backup/rollback.override.yml"
printf 'services:\n  %s:\n    image: %s\n' "$service" "$image" > "$backup/compose.release.yml"
for var in project service deploy_dir app_container db_container previous_id next_id rollback_image image; do
  printf '%s=%q\n' "$var" "${!var}"
done > "$backup/state.env"
cp -- "$bundle/rollback.sh" "$bundle/common.sh" "$backup/"
printf '%s\n' "$backup" > "$bundle/last-backup-path.txt"

changed=false
success=false
on_exit() {
  local rc=$?
  trap - EXIT
  if [[ "$changed" == true && "$success" == false ]]; then
    printf '[WARN] Upgrade failed; switching back to previous image. Database is not restored automatically.\n' >&2
    SUB2API_RELEASE_LOCK_HELD=1 bash "$backup/rollback.sh" "$backup" || printf '[ERROR] Automatic image rollback failed; inspect %s\n' "$backup" >&2
  fi
  exit "$rc"
}
trap on_exit EXIT
info "Stopping only ${app_container} to create a consistent pre-upgrade database backup."
changed=true
docker stop --time 60 "$app_container" >/dev/null
check_pending
docker exec "$db_container" sh -ec \
  'export PGPASSWORD="${POSTGRES_PASSWORD:-}"; exec pg_dump -U "${POSTGRES_USER:-sub2api}" -d "${POSTGRES_DB:-sub2api}" -Fc' \
  > "$backup/database.dump"
[[ -s "$backup/database.dump" ]] || die "Database dump is empty."
docker exec -i "$db_container" pg_restore --list < "$backup/database.dump" > "$backup/database.contents.txt"
(cd "$backup" && sha256sum database.dump > database.dump.sha256)
docker run --rm --network none --volumes-from "${app_container}:ro" --entrypoint tar "$image" \
  -C /app/data -czf - . > "$backup/app-data.tar.gz"
[[ -s "$backup/app-data.tar.gz" ]] || die "Application data backup is empty."
info "Backup complete: ${backup}"
"${compose[@]}" -f "$backup/compose.release.yml" config --quiet
"${compose[@]}" -f "$backup/compose.release.yml" up -d --no-deps --no-build --force-recreate --pull never "$service"
wait_healthy "$app_container" || die "New container did not become healthy."
[[ "$(docker inspect -f '{{.Image}}' "$app_container")" == "$next_id" ]] || die "Running image ID mismatch."
docker exec "$app_container" /app/sub2api -version
docker exec "$app_container" sh -ec 'wget -q -T 10 -O - "http://127.0.0.1:${SERVER_PORT:-8080}/health"'
success=true
trap - EXIT
info "Upgrade successful. Image: ${image}"
info "Rollback: bash ${backup}/rollback.sh ${backup}"
info "Keep this backup directory; the running Compose override is stored there."
