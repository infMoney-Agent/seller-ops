#!/usr/bin/env bash
set -euo pipefail

# Invoked only as the forced command for the GitHub Actions production deployment key.
command=${SSH_ORIGINAL_COMMAND:-}
if [[ $command =~ ^deploy\ ([a-f0-9]{40})$ ]]; then
  action=deploy
  revision=${BASH_REMATCH[1]}
elif [[ $command =~ ^upload\ ([a-f0-9]{40})\ (web|auth|backend)\ ([a-f0-9]{64})$ ]]; then
  action=upload
  revision=${BASH_REMATCH[1]}
  service=${BASH_REMATCH[2]}
  archive_digest=${BASH_REMATCH[3]}
elif [[ $command =~ ^(begin|discard)\ ([a-f0-9]{40})\ (web|auth|backend)\ ([a-f0-9]{64})$ ]]; then
  action=${BASH_REMATCH[1]}
  revision=${BASH_REMATCH[2]}
  service=${BASH_REMATCH[3]}
  archive_digest=${BASH_REMATCH[4]}
elif [[ $command =~ ^chunk\ ([a-f0-9]{40})\ (web|auth|backend)\ ([a-f0-9]{64})\ ([0-9]{3})\ ([a-f0-9]{64})$ ]]; then
  action=chunk
  revision=${BASH_REMATCH[1]}
  service=${BASH_REMATCH[2]}
  archive_digest=${BASH_REMATCH[3]}
  chunk_index=${BASH_REMATCH[4]}
  chunk_digest=${BASH_REMATCH[5]}
  (( 10#$chunk_index < 256 )) || exit 2
elif [[ $command =~ ^publish\ ([a-f0-9]{40})\ (web|auth|backend)\ ([a-f0-9]{64})\ ([1-9][0-9]{0,2})$ ]]; then
  action=publish
  revision=${BASH_REMATCH[1]}
  service=${BASH_REMATCH[2]}
  archive_digest=${BASH_REMATCH[3]}
  chunk_count=${BASH_REMATCH[4]}
  (( chunk_count <= 256 )) || exit 2
else
  echo 'Expected a restricted deploy, upload, begin, chunk, publish or discard command' >&2
  exit 2
fi
umask 077
config_dir="$HOME/.config/seller-ops-cd"
# shellcheck source=/dev/null
source "$config_dir/prod.env"
: "${REPO_DIR:?}" "${STATE_DIR:?}" "${COMPOSE_ENV:?}" "${COMPOSE_PROJECT:?}"
HEALTH_HOST=${HEALTH_HOST:-127.0.0.1}
CASDOOR_ADMIN_ADDR=${CASDOOR_ADMIN_ADDR:-127.0.0.1:18000}

mkdir -p "$STATE_DIR/releases"
artifact_dir=""
if [[ $action != deploy ]]; then
  artifact_dir="$STATE_DIR/incoming/$revision/$service/$archive_digest"
fi

if [[ $action == chunk ]]; then
  test -f "$artifact_dir/.ready"
  exec 9>"$artifact_dir/$chunk_index.lock"
  flock -w 60 9
  # A resumed or alternate transport may already have delivered this exact chunk.
  # Hash the cached file before acknowledging it; never trust presence alone.
  if [[ -f "$artifact_dir/$chunk_index.part" ]]; then
    existing_digest=$(sha256sum "$artifact_dir/$chunk_index.part")
    if [[ ${existing_digest%% *} == "$chunk_digest" ]]; then
      echo "Already received $service chunk $chunk_index"
      exit 0
    fi
  fi
  chunk_file=$(mktemp "$artifact_dir/chunk.XXXXXX")
  trap 'rm -f -- "$chunk_file"' EXIT
  # Bound disk use even if a sender accidentally streams the whole image here.
  head -c 4194305 >"$chunk_file"
  chunk_bytes=$(stat -c %s "$chunk_file")
  (( chunk_bytes > 0 && chunk_bytes <= 4194304 )) || exit 2
  actual_digest=$(sha256sum "$chunk_file")
  if [[ ${actual_digest%% *} != "$chunk_digest" ]]; then
    echo 'Chunk checksum mismatch' >&2
    exit 2
  fi
  mv -f -- "$chunk_file" "$artifact_dir/$chunk_index.part"
  echo "Received $service chunk $chunk_index"
  exit 0
fi

lock=deploy
[[ $action == deploy ]] || lock="upload-$service"
exec 9>"$STATE_DIR/$lock.lock"
flock -w 60 9

if [[ $action == discard ]]; then
  rm -rf -- "$artifact_dir"
  exit 0
fi

if [[ -n ${DOCKER_START_SCRIPT:-} ]]; then
  bash "$DOCKER_START_SCRIPT"
fi
if [[ -n ${DOCKER_HOST_FILE:-} ]]; then
  export DOCKER_HOST="$(cat "$DOCKER_HOST_FILE")"
fi
docker info --format 'Deployment engine: {{.ServerVersion}}'

latest_revision=""
if [[ $action != deploy ]] || git -C "$REPO_DIR" cat-file -e "$revision^{commit}" 2>/dev/null; then
  # Verify the live main ref through the API when the exact source is already local.
  # Missing source objects and API failures still take the normal Git fetch path.
  remote=$(git -C "$REPO_DIR" remote get-url origin)
  repository=${remote#https://github.com/}
  repository=${repository#git@github.com:}
  repository=${repository%.git}
  if [[ $repository =~ ^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$ ]]; then
    latest_revision=$(curl -fsS --connect-timeout 5 --max-time 15 --retry 2 --retry-delay 2 \
      "https://api.github.com/repos/$repository/git/ref/heads/main" |
      python3 -c 'import json,sys; print(json.load(sys.stdin)["object"]["sha"])') || latest_revision=""
  fi
fi
if [[ ! $latest_revision =~ ^[a-f0-9]{40}$ ]]; then
  # Source extraction needs Git objects. Private repositories also use this fallback.
  exec 8>"$STATE_DIR/git.lock"
  flock -w 300 8
  fetched=false
  for attempt in 1 2 3; do
    if timeout 90 git -c http.version=HTTP/1.1 -C "$REPO_DIR" fetch --quiet --no-tags origin +refs/heads/main:refs/remotes/origin/main; then
      fetched=true
      break
    fi
    [[ $attempt == 3 ]] || sleep 3
  done
  [[ $fetched == true ]] || exit 1
  latest_revision=$(git -C "$REPO_DIR" rev-parse refs/remotes/origin/main)
  flock -u 8
fi
if [[ $latest_revision != "$revision" ]]; then
  echo "Skipping superseded main revision $revision"
  # Do not report a successful production deployment for an obsolete revision.
  [[ $action != deploy ]] || exit 1
  # Drain a superseded upload so the sender does not fail with a broken pipe.
  [[ $action != upload ]] || cat >/dev/null
  exit 0
fi

if [[ $action == begin ]]; then
  install -d -m 700 "$artifact_dir"
  touch "$artifact_dir/.ready"
  echo "Prepared $service image reception for $revision"
  exit 0
fi

current="$STATE_DIR/current"
previous=""
if [[ $action == deploy && -L "$current" && -f "$current/images.yaml" ]]; then
  previous=$(readlink "$current")
  if [[ "$previous" == "$STATE_DIR/releases/$revision" ]]; then
    echo "Revision $revision is already deployed"
    exit 0
  fi
fi

IFS= read -r registry
IFS= read -r prefix
IFS= read -r reg_user
IFS= read -r reg_pass
test -n "$registry" && test -n "$prefix" && test -n "$reg_user" && test -n "$reg_pass"
if [[ ! $registry =~ ^[a-z0-9][a-z0-9.:-]*$ ]] || [[ ! $prefix =~ ^[a-z0-9][a-z0-9._:/-]*$ ]]; then
  echo 'Invalid image registry or prefix' >&2
  exit 2
fi

export DOCKER_CONFIG="$(mktemp -d "$STATE_DIR/registry.XXXXXX")"
incoming=""
cleanup() {
  case "$incoming" in
    "$STATE_DIR"/upload.*) rm -f -- "$incoming" ;;
  esac
  case "$DOCKER_CONFIG" in
    "$STATE_DIR"/registry.*) rm -rf -- "$DOCKER_CONFIG" ;;
  esac
}
trap cleanup EXIT
printf '%s\n' "$reg_pass" | docker login "$registry" -u "$reg_user" --password-stdin >/dev/null
unset reg_pass

if [[ $action == upload || $action == publish ]]; then
  incoming=$(mktemp "$STATE_DIR/upload.XXXXXX")
  if [[ $action == publish ]]; then
    test -f "$artifact_dir/.ready"
    for (( index=0; index<chunk_count; index++ )); do
      printf -v part '%03d' "$index"
      if [[ ! -f "$artifact_dir/$part.part" ]]; then
        echo "Missing image chunk $part" >&2
        exit 2
      fi
      cat "$artifact_dir/$part.part" >>"$incoming"
    done
  else
    cat >"$incoming"
  fi
  actual_digest=$(sha256sum "$incoming")
  if [[ ${actual_digest%% *} != "$archive_digest" ]]; then
    echo 'Image archive checksum mismatch' >&2
    exit 2
  fi
  image="$prefix-$service:$revision"
  python3 - "$incoming" "$image" "$revision" <<'PY'
import json
import sys
import tarfile

with tarfile.open(sys.argv[1], 'r:gz') as archive:
    manifest = json.load(archive.extractfile('manifest.json'))
    if len(manifest) != 1 or manifest[0].get('RepoTags') != [sys.argv[2]]:
        raise SystemExit('Image archive must contain only the expected image tag')
    config = json.load(archive.extractfile(manifest[0]['Config']))
    labels = config.get('config', {}).get('Labels') or {}
    if config.get('os') != 'linux' or config.get('architecture') != 'amd64':
        raise SystemExit('Expected a linux/amd64 image')
    if labels.get('org.opencontainers.image.revision') != sys.argv[3]:
        raise SystemExit('Image archive revision label mismatch')
PY
  gzip -dc "$incoming" | docker load
  image_revision=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")
  if [[ $image_revision != "$revision" ]]; then
    echo 'Image revision label mismatch' >&2
    exit 2
  fi
  docker push "$image"
  docker image tag "$image" "$prefix-$service:main"
  docker push "$prefix-$service:main"
  if [[ $action == publish ]]; then
    rm -rf -- "$artifact_dir"
  fi
  echo "Published $service image for $revision from production server"
  exit 0
fi

release="$STATE_DIR/releases/$revision"
rm -rf -- "$release"
mkdir -p "$release"
git -C "$REPO_DIR" archive "$revision" | tar --no-same-owner --same-permissions -xf - -C "$release"

# A rollback must use the environment and volume mapping from that release.
install -m 600 "$COMPOSE_ENV" "$release/runtime.env"
if [[ -n ${SERVER_OVERRIDE:-} && -f "$SERVER_OVERRIDE" ]]; then
  install -m 600 "$SERVER_OVERRIDE" "$release/server-override.yaml"
fi
if [[ -f "$config_dir/casdoor-policy.yaml" ]]; then
  install -m 600 "$config_dir/casdoor-policy.yaml" "$release/casdoor-policy.yaml"
fi
touch "$release/.runtime-snapshot"

cat >"$release/images.yaml" <<YAML
services:
  web:
    image: $prefix-web:$revision
  api:
    image: $prefix-auth:$revision
  backend:
    image: $prefix-backend:$revision
  backend-migrate:
    image: $prefix-backend:$revision
YAML

compose() {
  local directory=$1
  shift
  local env_file="$COMPOSE_ENV"
  [[ ! -f "$directory/runtime.env" ]] || env_file="$directory/runtime.env"
  local args=(
    --project-directory "$directory"
    --project-name "$COMPOSE_PROJECT"
    --env-file "$env_file"
    --profile app
    -f "$directory/compose.yaml"
    -f "$directory/apps/auth/casdoor/compose.prod-http.yaml"
  )
  if [[ -f "$directory/.runtime-snapshot" ]]; then
    [[ ! -f "$directory/server-override.yaml" ]] || args+=(-f "$directory/server-override.yaml")
    [[ ! -f "$directory/casdoor-policy.yaml" ]] || args+=(-f "$directory/casdoor-policy.yaml")
  elif [[ -n ${SERVER_OVERRIDE:-} && -f "$SERVER_OVERRIDE" ]]; then
    args+=(-f "$SERVER_OVERRIDE")
  fi
  args+=(-f "$directory/images.yaml")
  docker compose "${args[@]}" "$@"
}

verify_image_versions() {
  local directory=$1 expected=${1##*/} service container image actual
  for service in web api backend; do
    container=$(compose "$directory" ps -q "$service") || return 1
    [[ -n "$container" ]] || return 1
    image=$(docker inspect --format '{{.Image}}' "$container") || return 1
    actual=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image") || return 1
    [[ "$actual" == "$expected" ]] || { echo "Version mismatch: $service" >&2; return 1; }
  done
}

healthy() {
  local directory=$1
  local running
  running=$(compose "$directory" ps --status running --services) || return 1
  for service in proxy casdoor db api web backend ecom-redis; do
    grep -Fxq "$service" <<<"$running" || return 1
  done
  curl -fsS --max-time 4 "http://$HEALTH_HOST/auth/sign-in" -o /dev/null &&
  [[ $(curl -sS --max-time 4 -o /dev/null -w '%{http_code}' "http://$HEALTH_HOST/api/auth/session") == 401 ]] &&
  [[ $(curl -sS --max-time 4 -o /dev/null -w '%{http_code}' "http://$HEALTH_HOST/login") =~ ^(200|302)$ ]] &&
  [[ $(curl -sS --max-time 4 -o /dev/null -w '%{http_code}' "http://$HEALTH_HOST/sellerops.auth.v1.AuthService/GetSession") == 404 ]] &&
  curl -fsS --max-time 4 "http://$CASDOOR_ADMIN_ADDR/.well-known/openid-configuration" -o /dev/null &&
  compose "$directory" exec -T backend seller-backend health &&
  verify_image_versions "$directory"
}

wait_healthy() {
  local directory=$1
  for _ in {1..30}; do
    healthy "$directory" && return 0
    sleep 3
  done
  return 1
}

prune_old_releases() {
  local keep_current=$1
  local keep_previous=$2
  for dir in "$STATE_DIR/releases"/*; do
    [[ -d "$dir" ]] || continue
    if [[ "$dir" == "$keep_current" || ( -n "$keep_previous" && "$dir" == "$keep_previous" ) ]]; then
      continue
    fi
    local old_rev
    old_rev=$(basename "$dir")
    for svc in web auth backend; do
      docker image rm -f "$prefix-$svc:$old_rev" >/dev/null 2>&1 || true
    done
    rm -rf -- "$dir"
  done
  docker image prune -f >/dev/null 2>&1 || true
}

compose "$release" config --quiet
compose "$release" config --format json |
  python3 "$release/.github/scripts/verify-prod-config.py" "$revision" "${PROD_BUSINESS_DATABASE:-seller_screening_prod}"
compose "$release" pull web api backend backend-migrate
compose "$release" pull --policy missing proxy casdoor db ecom-redis screening-storage-init

# Optional, operator-managed one-time data cutover; ordinary releases need no hook.
if [[ -n ${PRE_DEPLOY_SCRIPT:-} ]]; then
  test -f "$PRE_DEPLOY_SCRIPT"
  bash "$PRE_DEPLOY_SCRIPT"
fi

if compose "$release" up -d --no-build --pull never --remove-orphans && wait_healthy "$release"; then
  rm -f "$STATE_DIR/current.next"
  ln -s "$release" "$STATE_DIR/current.next"
  mv -Tf "$STATE_DIR/current.next" "$current"
  prune_old_releases "$release" "$previous"
  echo "Deployed main revision $revision"
else
  echo "Deployment failed for $revision" >&2
  if [[ -n "$previous" ]]; then
    echo "Restoring $(basename "$previous")" >&2
    compose "$previous" up -d --no-build --pull never --remove-orphans && wait_healthy "$previous" ||
      echo 'Rollback did not pass health checks' >&2
  fi
  exit 1
fi
