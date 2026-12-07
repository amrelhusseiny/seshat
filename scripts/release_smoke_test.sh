#!/usr/bin/env bash

# Black-box smoke test for a Memos release image.
#
# By default, the script builds the current worktree as a local Docker image.
# Pass --candidate-image to test an image that has already been built.

set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

candidate_image="${MEMOS_SMOKE_CANDIDATE_IMAGE:-}"
previous_image="${MEMOS_SMOKE_PREVIOUS_IMAGE:-}"
keep_resources="${MEMOS_SMOKE_KEEP_RESOURCES:-0}"

usage() {
  cat <<'EOF'
Usage: ./scripts/release_smoke_test.sh [options]

Runs fresh-install and previous-stable upgrade smoke tests against a Memos
Docker image. With no options, the current worktree is built and tested.

Options:
  --candidate-image IMAGE  Test an existing image instead of building locally.
  --previous-image IMAGE   Image used to seed the upgrade test. By default, the
                           latest supported stable Git tag before HEAD is used.
  --keep-resources         Keep containers and volumes after the test for debugging.
  -h, --help               Show this help text.

Environment equivalents:
  MEMOS_SMOKE_CANDIDATE_IMAGE
  MEMOS_SMOKE_PREVIOUS_IMAGE
  MEMOS_SMOKE_KEEP_RESOURCES=1

Examples:
  ./scripts/release_smoke_test.sh
  ./scripts/release_smoke_test.sh \
    --candidate-image memos-smoke:local \
    --previous-image neosmemo/memos:0.31.0
EOF
}

log() {
  printf '\n==> %s\n' "$*"
}

die() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

while (($# > 0)); do
  case "$1" in
    --candidate-image)
      (($# >= 2)) || die "--candidate-image requires a value"
      candidate_image="$2"
      shift 2
      ;;
    --previous-image)
      (($# >= 2)) || die "--previous-image requires a value"
      previous_image="$2"
      shift 2
      ;;
    --keep-resources)
      keep_resources=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      usage >&2
      die "unknown option: $1"
      ;;
  esac
done

for command_name in curl docker git jq; do
  command -v "$command_name" >/dev/null 2>&1 || die "$command_name is required"
done

docker info >/dev/null 2>&1 || die "Docker is not running"

run_id="${GITHUB_RUN_ID:-local}-$(date +%s)-$$"
fresh_container="memos-smoke-fresh-$run_id"
upgrade_old_container="memos-smoke-upgrade-old-$run_id"
upgrade_new_container="memos-smoke-upgrade-new-$run_id"
fresh_volume="memos-smoke-fresh-$run_id"
upgrade_volume="memos-smoke-upgrade-$run_id"
temp_dir="$(mktemp -d)"
frontend_index="$REPO_ROOT/server/frontend/dist/index.html"
frontend_index_backup="$temp_dir/frontend-index.html"
frontend_index_existed=0
frontend_index_backed_up=0

restore_frontend_index() {
  if [[ "$frontend_index_backed_up" != "1" ]]; then
    return
  fi

  if [[ "$frontend_index_existed" == "1" ]]; then
    cp "$frontend_index_backup" "$frontend_index"
  else
    rm -f "$frontend_index"
  fi
  frontend_index_backed_up=0
}

container_exists() {
  docker container inspect "$1" >/dev/null 2>&1
}

cleanup() {
  local status=$?
  trap - EXIT

  restore_frontend_index

  if ((status != 0)); then
    for container_name in "$fresh_container" "$upgrade_old_container" "$upgrade_new_container"; do
      if container_exists "$container_name"; then
        printf '\n--- docker logs: %s ---\n' "$container_name" >&2
        docker logs "$container_name" >&2 || true
      fi
    done
  fi

  if [[ "$keep_resources" == "1" ]]; then
    printf '\nKept smoke-test resources for debugging:\n'
    printf '  containers: %s %s %s\n' "$fresh_container" "$upgrade_old_container" "$upgrade_new_container"
    printf '  volumes:    %s %s\n' "$fresh_volume" "$upgrade_volume"
  else
    docker rm -f "$fresh_container" "$upgrade_old_container" "$upgrade_new_container" >/dev/null 2>&1 || true
    docker volume rm "$fresh_volume" "$upgrade_volume" >/dev/null 2>&1 || true
  fi

  rm -rf "$temp_dir"
  exit "$status"
}
trap cleanup EXIT

detect_previous_image() {
  bash "$SCRIPT_DIR/release_version.sh" previous-image "$REPO_ROOT"
}

resolve_previous_image() {
  if [[ -n "$previous_image" ]]; then
    return
  fi
  if previous_image="$(detect_previous_image 2>/dev/null)"; then
    return
  fi
  # The first CalVer release has no earlier supported tag. Test the documented
  # baseline upgrade path instead of skipping the job; subsequent releases use
  # the real previous image.
  previous_image="${MEMOS_SMOKE_BASELINE_IMAGE:-neosmemo/memos:0.31.0}"
  log "No supported previous Seshat release; using the v0.31.0 baseline image"
}

build_local_candidate() {
  local commit_sha build_version image_tag
  command -v pnpm >/dev/null 2>&1 || die "pnpm is required to build the local candidate"

  commit_sha="$(git -C "$REPO_ROOT" rev-parse HEAD)"
  build_version="$(bash "$SCRIPT_DIR/release_version.sh" development-version "$REPO_ROOT")"
  image_tag="memos-smoke:${commit_sha:0:12}-${run_id}"

  mkdir -p "$(dirname "$frontend_index")"
  if [[ -f "$frontend_index" ]]; then
    cp "$frontend_index" "$frontend_index_backup"
    frontend_index_existed=1
  fi
  frontend_index_backed_up=1

  log "Building frontend release assets"
  (
    cd "$REPO_ROOT/web"
    pnpm release
  )

  log "Building candidate image $image_tag"
  docker build \
    --file "$REPO_ROOT/scripts/Dockerfile" \
    --build-arg VERSION="$build_version" \
    --build-arg COMMIT="$commit_sha" \
    --tag "$image_tag" \
    "$REPO_ROOT"

  restore_frontend_index
  candidate_image="$image_tag"
}

ensure_image() {
  local image="$1"
  if docker image inspect "$image" >/dev/null 2>&1; then
    return
  fi
  log "Pulling image $image"
  docker pull "$image"
}

wait_until_ready() {
  local container_name="$1"
  local base_url="$2"
  local attempt

  for attempt in $(seq 1 90); do
    if curl --fail --silent --show-error --max-time 2 "$base_url/healthz" >/dev/null 2>&1; then
      return
    fi
    if [[ "$(docker inspect --format '{{.State.Running}}' "$container_name" 2>/dev/null || true)" != "true" ]]; then
      break
    fi
    sleep 2
  done

  docker logs "$container_name" >&2 || true
  die "$container_name did not become ready"
}

current_base_url=""
current_container=""

set_current_base_url() {
  local container_name="$1"
  local port_mapping port

  current_container="$container_name"
  port_mapping="$(docker port "$container_name" 5230/tcp)"
  port="${port_mapping##*:}"
  [[ -n "$port" ]] || die "could not determine the host port for $container_name"
  current_base_url="http://127.0.0.1:$port"
}

# api_url prints the API root of the running container. Older releases serve the
# API under /api/v1; current releases serve it under /api.
api_url() {
  if curl --fail --silent --output /dev/null --max-time 2 "$current_base_url/api/instance/profile"; then
    printf '%s/api\n' "$current_base_url"
  else
    printf '%s/api/v1\n' "$current_base_url"
  fi
}

start_container() {
  local container_name="$1"
  local image="$2"
  local volume="$3"

  docker run --detach \
    --name "$container_name" \
    --label "org.usememos.release-smoke=$run_id" \
    --publish "127.0.0.1::5230" \
    --env MEMOS_MODE=prod \
    --env MEMOS_INSTANCE_URL=http://localhost \
    --mount "type=volume,source=$volume,target=/var/opt/memos" \
    "$image" >/dev/null

  set_current_base_url "$container_name"
  wait_until_ready "$container_name" "$current_base_url"
}

assert_frontend_assets() {
  local html asset_path asset_url
  html="$(curl --fail --silent --show-error "$current_base_url/")"
  grep -q 'id="root"' <<<"$html" || die "frontend root element was not served"

  asset_path="$(grep -o 'src="[^"]*\.js"' <<<"$html" | sed -n '1{s/^src="//;s/"$//;p;}' || true)"
  [[ -n "$asset_path" ]] || die "frontend JavaScript asset was not found"
  case "$asset_path" in
    http://*|https://*) asset_url="$asset_path" ;;
    /*) asset_url="$current_base_url$asset_path" ;;
    *) asset_url="$current_base_url/$asset_path" ;;
  esac
  curl --fail --silent --show-error "$asset_url" >/dev/null
}

create_admin() {
  local payload response
  payload="$(jq -nc '{username:"smoke-admin",password:"smoke-password",email:"smoke@example.test"}')"
  response="$(curl --fail --silent --show-error \
    --header 'Content-Type: application/json' \
    --data "$payload" \
    "$(api_url)/users")"
  jq -e '.username == "smoke-admin" and .role == "ADMIN"' <<<"$response" >/dev/null
}

sign_in() {
  local payload
  payload="$(jq -nc '{passwordCredentials:{username:"smoke-admin",password:"smoke-password"}}')"
  curl --fail --silent --show-error \
    --header 'Content-Type: application/json' \
    --data "$payload" \
    "$(api_url)/auth/signin" | jq -er '.accessToken'
}

create_memo() {
  local token="$1"
  local memo_id="$2"
  local content="$3"
  local payload response
  payload="$(jq -nc --arg content "$content" '{content:$content,visibility:"PRIVATE"}')"
  response="$(curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    --header 'Content-Type: application/json' \
    --data "$payload" \
    "$(api_url)/memos?memoId=$memo_id")"
  jq -e --arg name "memos/$memo_id" --arg content "$content" '.name == $name and .content == $content' <<<"$response" >/dev/null
}

assert_memo() {
  local token="$1"
  local memo_id="$2"
  local content="$3"
  curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    "$(api_url)/memos/$memo_id" |
    jq -e --arg content "$content" '.content == $content' >/dev/null
}

create_attachment() {
  local token="$1"
  local content="$2"
  local payload response encoded uid
  encoded="$(printf '%s' "$content" | base64 | tr -d '\n')"
  # The RPC maps `body: "attachment"`, so the attachment fields are the body
  # itself rather than nested under an "attachment" key.
  payload="$(jq -nc --arg filename "smoke.txt" --arg type "text/plain" --arg content "$encoded" \
    '{filename:$filename,type:$type,content:$content}')"
  response="$(curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    --header 'Content-Type: application/json' \
    --data "$payload" \
    "$(api_url)/attachments")"
  uid="$(jq -er '.name | sub("^attachments/"; "")' <<<"$response")"
  [[ -n "$uid" ]] || die "attachment response did not include a name"
  printf '%s\n' "$uid"
}

assert_attachment() {
  local token="$1"
  local attachment_id="$2"
  local content="$3"
  local expected actual body
  expected="$temp_dir/attachment-expected-$attachment_id"
  actual="$temp_dir/attachment-actual-$attachment_id"
  body="$temp_dir/attachment-body-$attachment_id"
  printf '%s' "$content" >"$expected"
  curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    "$(api_url)/attachments/$attachment_id" >"$body"
  jq -e --arg name "attachments/$attachment_id" \
    --arg size "$(wc -c <"$expected")" \
    '.name == $name and (.size|tostring) == $size' <"$body" >/dev/null
  curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    "$current_base_url/file/attachments/$attachment_id" >"$actual"
  cmp "$expected" "$actual" >/dev/null
}

supports_memory() {
  local token="$1"
  curl --fail --silent --output /dev/null --max-time 2 \
    --header "Authorization: Bearer $token" \
    "$(api_url)/memory/overview"
}

create_memory() {
  local token="$1"
  local payload response
  payload="$(jq -nc '{space:"personal",kind:"MEMORY_KIND_FACT",title:"Upgrade sentinel",content:"memory created before release upgrade",confidence:0.9}')"
  response="$(curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    --header 'Content-Type: application/json' \
    --data "$payload" \
    "$(api_url)/memory/memories")"
  jq -er '.memory.uid' <<<"$response"
}

assert_memory() {
  local token="$1"
  local uid="$2"
  curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    "$(api_url)/memory/memories/$uid" |
    jq -e '.memory.content == "memory created before release upgrade"' >/dev/null
}

store_provider_secret() {
  local token="$1"
  local current payload response
  # The PATCH replaces the whole configuration when no update mask is sent, so
  # round-trip the current defaults and add only the credential.
  current="$(curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    "$(api_url)/memory/providers/embedding")"
  payload="$(jq -c '{provider,baseUrl,model,dimensions,credentialEnv,maxConcurrency,requestsPerMinute,batchSize,timeoutSeconds,maxRetries,workerCount,enabled} + {apiKey:"smoke-provider-secret"}' <<<"$current")"
  response="$(curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    --header 'Content-Type: application/json' \
    --request PATCH \
    --data "$payload" \
    "$(api_url)/memory/providers/embedding")"
  jq -e '.credentialSet == true and .credentialSource == "stored"' <<<"$response" >/dev/null
}

assert_provider_secret() {
  local token="$1"
  curl --fail --silent --show-error \
    --header "Authorization: Bearer $token" \
    "$(api_url)/memory/providers/embedding" |
    jq -e '.credentialSet == true and .credentialSource == "stored"' >/dev/null
}

assert_memory_database() {
  docker exec "$current_container" test -f /var/opt/memos/memory.db ||
    die "memory.db was not created in the data volume"
}

assert_memory_key() {
  docker exec "$current_container" test -f /var/opt/memos/memory.db.key ||
    die "memory.db.key was not created in the data volume"
}

if [[ -z "$candidate_image" ]]; then
  build_local_candidate
else
  ensure_image "$candidate_image"
fi

if [[ -z "$previous_image" ]]; then
  resolve_previous_image
fi
ensure_image "$previous_image"
[[ "$candidate_image" != "$previous_image" ]] || die "candidate and previous images must be different"

log "Candidate image: $candidate_image"
log "Previous image:  $previous_image"

log "Running fresh-install smoke test"
docker volume create "$fresh_volume" >/dev/null
start_container "$fresh_container" "$candidate_image" "$fresh_volume"
assert_frontend_assets
create_admin
fresh_token="$(sign_in)"
create_memo "$fresh_token" "release-smoke" "fresh install smoke sentinel"
fresh_attachment="$(create_attachment "$fresh_token" "fresh install attachment sentinel")"
fresh_memory="$(create_memory "$fresh_token")"
store_provider_secret "$fresh_token"
assert_memory_database
assert_memory_key

docker restart "$fresh_container" >/dev/null
set_current_base_url "$fresh_container"
wait_until_ready "$fresh_container" "$current_base_url"
fresh_token="$(sign_in)"
assert_memo "$fresh_token" "release-smoke" "fresh install smoke sentinel"
assert_attachment "$fresh_token" "$fresh_attachment" "fresh install attachment sentinel"
assert_memory "$fresh_token" "$fresh_memory"
assert_provider_secret "$fresh_token"
docker rm -f "$fresh_container" >/dev/null

log "Running $previous_image to $candidate_image upgrade smoke test"
docker volume create "$upgrade_volume" >/dev/null
start_container "$upgrade_old_container" "$previous_image" "$upgrade_volume"
create_admin
upgrade_token="$(sign_in)"
create_memo "$upgrade_token" "pre-upgrade-smoke" "created before release upgrade"
upgrade_attachment="$(create_attachment "$upgrade_token" "attachment created before release upgrade")"
upgrade_memory_supported=0
upgrade_memory=""
if supports_memory "$upgrade_token"; then
  upgrade_memory_supported=1
  upgrade_memory="$(create_memory "$upgrade_token")"
  store_provider_secret "$upgrade_token"
fi
docker rm -f "$upgrade_old_container" >/dev/null

start_container "$upgrade_new_container" "$candidate_image" "$upgrade_volume"
assert_frontend_assets
upgrade_token="$(sign_in)"
assert_memo "$upgrade_token" "pre-upgrade-smoke" "created before release upgrade"
assert_attachment "$upgrade_token" "$upgrade_attachment" "attachment created before release upgrade"
assert_memory_database
if [[ "$upgrade_memory_supported" == "1" ]]; then
  assert_memory "$upgrade_token" "$upgrade_memory"
  assert_provider_secret "$upgrade_token"
  assert_memory_key
fi
create_memo "$upgrade_token" "post-upgrade-smoke" "created after release upgrade"
assert_memo "$upgrade_token" "post-upgrade-smoke" "created after release upgrade"

log "Release smoke tests passed"
