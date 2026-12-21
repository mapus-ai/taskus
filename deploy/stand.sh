#!/usr/bin/env bash
# Run a taskus release on a stand of buddy.
#
#   sudo /opt/sites/taskus-t/stand.sh deploy <commit-sha>   # or: deploy main
#   sudo /opt/sites/taskus-t/stand.sh rollback              # back to the previous release
#   sudo /opt/sites/taskus-t/stand.sh status
#
# The stand directory (where this script lives) holds:
#   .env              stand settings, no secrets (deploy/stand.env.example)
#   releases/<sha>/   the release of a commit: binary, deploy bundle, SHA256SUMS
#   current           link to the release that runs
#   previous          the sha that ran before, for rollback
#   secrets/          the app key and, on prod, the webhook secret for the
#                     container (700; the files 600, uid 65532)
#
# The release is downloaded with an installation token of the GitHub App,
# narrowed to Contents: read on mapus-ai/taskus. The key and the tokens never
# reach argv, the log or the terminal: curl reads its auth header from stdin.
# Needs root: the key is /etc/taskus/github-app.pem, root 600.
set -euo pipefail
umask 077

STAND_DIR=$(cd "$(dirname "$(readlink -f "${BASH_SOURCE[0]}")")" && pwd)
REPO=mapus-ai/taskus
API=https://api.github.com
KEY=${TASKUS_APP_KEY:-/etc/taskus/github-app.pem}
HOOK_SECRET=${TASKUS_HOOK_SECRET_FILE:-/etc/taskus/webhook-secret}
ASSETS=(taskus-linux-amd64 deploy.tar.gz SHA256SUMS)
KEEP_RELEASES=5
CONTAINER_UID=65532

die() { echo "stand.sh: $*" >&2; exit 1; }
log() { echo "stand.sh: $*" >&2; }

[[ -r $STAND_DIR/.env ]] || die "$STAND_DIR/.env is missing (see deploy/stand.env.example)"
set -a
# shellcheck disable=SC1091
. "$STAND_DIR/.env"
set +a
: "${COMPOSE_PROJECT_NAME:?}" "${TASKUS_STAND:?}" "${TASKUS_PORT:?}" "${TASKUS_METRICS_PORT:?}"
: "${GITHUB_APP_ID:?}" "${GITHUB_INSTALLATION_ID:?}"
# static/css of the stand's mapus: the shared style sheet (mapus#3311).
if [[ $TASKUS_STAND == prod ]]; then
  MAPUS_CSS=${TASKUS_MAPUS_CSS:-/opt/sites/mapus.ai/www/static/css}
else
  MAPUS_CSS=${TASKUS_MAPUS_CSS:-/opt/sites/mapus.ai/t/static/css}
fi
# The subnet of the stand's network (mapus#3303): the nginx server in front of
# Prometheus and its ufw rule allow exactly these (mapus nginx_buddy
# defaults, nginx_buddy_taskus_subnets). They are the subnets docker gave the
# stands before they were pinned, so pinning recreates the same network.
if [[ $TASKUS_STAND == prod ]]; then
  SUBNET=${TASKUS_SUBNET:-172.24.0.0/16}
else
  SUBNET=${TASKUS_SUBNET:-172.23.0.0/16}
fi

b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }

# App JWT, valid 9 minutes (GitHub allows 10).
app_jwt() {
  local now head body sig
  now=$(date +%s)
  head=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
  body=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((now - 60)) $((now + 540)) "$GITHUB_APP_ID" | b64url)
  sig=$(printf '%s.%s' "$head" "$body" | openssl dgst -sha256 -sign "$KEY" -binary | b64url)
  printf '%s.%s.%s' "$head" "$body" "$sig"
}

# curl with "Authorization: Bearer <secret>" passed on stdin, not argv.
# Exactly one Accept header: with two, GitHub answers an asset request with
# its JSON description instead of the file.
gh_request() {
  local secret=$1 accept=$2
  shift 2
  curl -fsS --proto =https --retry 3 --max-time 120 \
    -H "Accept: $accept" -H "X-GitHub-Api-Version: 2022-11-28" \
    -H "User-Agent: taskus-stand" --config - "$@" <<<"header = \"Authorization: Bearer $secret\""
}

gh_curl() {
  local secret=$1
  shift
  gh_request "$secret" application/vnd.github+json "$@"
}

# A release asset: the API redirects to storage; curl drops the
# Authorization header when the redirect leaves api.github.com.
gh_asset() {
  local secret=$1
  shift
  gh_request "$secret" application/octet-stream -L "$@"
}

TOKEN=
read_token() {
  [[ -n $TOKEN ]] && return
  [[ -r $KEY ]] || die "cannot read the app key $KEY (run with sudo)"
  local jwt
  jwt=$(app_jwt)
  TOKEN=$(gh_curl "$jwt" -X POST \
    -d '{"repositories":["taskus"],"permissions":{"contents":"read"}}' \
    "$API/app/installations/$GITHUB_INSTALLATION_ID/access_tokens" | jq -er .token) ||
    die "no installation token"
}

# Sets SHA: a full commit sha as is, or a branch name resolved on GitHub.
SHA=
resolve_sha() {
  local ref=$1
  if [[ $ref =~ ^[0-9a-f]{40}$ ]]; then
    SHA=$ref
    return
  fi
  [[ $ref =~ ^[A-Za-z0-9._/-]+$ ]] || die "bad ref $ref"
  read_token
  SHA=$(gh_curl "$TOKEN" "$API/repos/$REPO/commits/$ref" | jq -er .sha) || die "cannot resolve $ref"
  [[ $SHA =~ ^[0-9a-f]{40}$ ]] || die "cannot resolve $ref"
}

download() {
  local sha=$1 dir=$STAND_DIR/releases/$1 tmp release id name
  if [[ -f $dir/.verified ]]; then
    log "release $sha is already here"
    return
  fi
  read_token
  rm -rf --one-file-system "$STAND_DIR"/releases/.download.*
  tmp=$(mktemp -d "$STAND_DIR/releases/.download.XXXXXX")
  release=$(gh_curl "$TOKEN" "$API/repos/$REPO/releases/tags/taskus-$sha") ||
    die "no release taskus-$sha (is CI on main green for this commit?)"
  for name in "${ASSETS[@]}"; do
    id=$(jq -er --arg n "$name" '.assets[] | select(.name == $n) | .id' <<<"$release") ||
      die "release taskus-$sha has no $name"
    gh_asset "$TOKEN" -o "$tmp/$name" \
      "$API/repos/$REPO/releases/assets/$id"
  done
  (cd "$tmp" && sha256sum --quiet -c SHA256SUMS) || die "checksum mismatch in release $sha"
  tar -xzf "$tmp/deploy.tar.gz" -C "$tmp" --no-same-owner
  chmod 0555 "$tmp/taskus-linux-amd64"
  chmod 0755 "$tmp"
  chmod 0644 "$tmp"/*.yml "$tmp/Dockerfile"
  touch "$tmp/.verified"
  rm -rf "$dir"
  mv -T "$tmp" "$dir"
  log "release $sha downloaded and verified"
}

install_secrets() {
  install -d -m 0700 -o root -g root "$STAND_DIR/secrets"
  install -m 0600 -o "$CONTAINER_UID" -g "$CONTAINER_UID" "$KEY" "$STAND_DIR/secrets/github-app.pem"
  # The app has one webhook address, prod's (plan 3286, step 3).
  if [[ $TASKUS_STAND == prod && -f $HOOK_SECRET ]]; then
    install -m 0600 -o "$CONTAINER_UID" -g "$CONTAINER_UID" "$HOOK_SECRET" "$STAND_DIR/secrets/webhook-secret"
  else
    rm -f "$STAND_DIR/secrets/webhook-secret"
  fi
}

compose() {
  local sha=$1
  shift
  local hook=
  [[ -f $STAND_DIR/secrets/webhook-secret ]] && hook=$STAND_DIR/secrets/webhook-secret
  TASKUS_SHA=$sha TASKUS_SECRETS=$STAND_DIR/secrets TASKUS_WEBHOOK_SECRET=$hook TASKUS_MAPUS_CSS=$MAPUS_CSS TASKUS_SUBNET=$SUBNET \
    docker compose --project-directory "$STAND_DIR/releases/$sha" \
    -p "$COMPOSE_PROJECT_NAME" --env-file "$STAND_DIR/.env" "$@"
}

current_sha() {
  if [[ -L $STAND_DIR/current ]]; then
    basename "$(readlink "$STAND_DIR/current")"
  fi
}

# The base path a release serves, from its config (/production; releases
# before the rename say /workshop, so a rollback checks the right address).
base_path() {
  local path
  path=$(awk '$1 == "base_path:" { print $2; exit }' "$STAND_DIR/releases/$1/config.$TASKUS_STAND.yml" 2>/dev/null)
  echo "${path:-/workshop}"
}

wait_healthy() {
  local sha=$1 url body
  url="http://127.0.0.1:$TASKUS_PORT$(base_path "$sha")/healthz"
  for _ in $(seq 1 30); do
    if body=$(curl -fsS --max-time 3 "$url" 2>/dev/null) &&
      [[ $(jq -r .version <<<"$body") == "$sha" ]]; then
      log "healthy: $body"
      return 0
    fi
    sleep 2
  done
  return 1
}

run_release() {
  local sha=$1 was
  was=$(current_sha)
  install_secrets
  compose "$sha" up -d --build --remove-orphans
  if ! wait_healthy "$sha"; then
    compose "$sha" logs --tail 50 app >&2 || true
    die "release $sha did not become healthy; previous was ${was:-none} (stand.sh deploy $was)"
  fi
  ln -sfn "releases/$sha" "$STAND_DIR/current.new"
  mv -T "$STAND_DIR/current.new" "$STAND_DIR/current"
  if [[ -n $was && $was != "$sha" ]]; then
    echo "$was" >"$STAND_DIR/previous"
  fi
  # A running bash reads its script lazily: replace by rename, never in place.
  if [[ -f $STAND_DIR/releases/$sha/stand.sh ]]; then
    install -m 0755 "$STAND_DIR/releases/$sha/stand.sh" "$STAND_DIR/.stand.sh.new"
    mv -T "$STAND_DIR/.stand.sh.new" "$STAND_DIR/stand.sh"
  fi
}

prune() {
  local keep cur prev dir sha
  cur=$(current_sha)
  prev=$(cat "$STAND_DIR/previous" 2>/dev/null || true)
  # Newest first by mtime; awk reads everything, so no SIGPIPE under pipefail.
  keep=$(find "$STAND_DIR/releases" -mindepth 1 -maxdepth 1 -type d -printf '%T@ %f\n' |
    sort -rn | awk -v n="$KEEP_RELEASES" 'NR <= n { print $2 }')
  for dir in "$STAND_DIR"/releases/*/; do
    sha=$(basename "$dir")
    [[ $sha == "$cur" || $sha == "$prev" ]] && continue
    grep -qx "$sha" <<<"$keep" && continue
    log "pruning release $sha"
    docker image rm "taskus:$sha" >/dev/null 2>&1 || true
    rm -rf --one-file-system "${STAND_DIR:?}/releases/$sha"
  done
}

cmd=${1:-status}
case $cmd in
  deploy)
    [[ $# -eq 2 ]] || die "usage: stand.sh deploy <commit-sha>|main"
    install -d -m 0755 "$STAND_DIR/releases"
    resolve_sha "$2"
    download "$SHA"
    run_release "$SHA"
    prune
    log "$COMPOSE_PROJECT_NAME runs $SHA"
    ;;
  rollback)
    prev=$(cat "$STAND_DIR/previous" 2>/dev/null) || die "no previous release recorded"
    [[ -f $STAND_DIR/releases/$prev/.verified ]] || die "previous release $prev is not on disk"
    run_release "$prev"
    log "$COMPOSE_PROJECT_NAME rolled back to $prev"
    ;;
  status)
    echo "current:  $(current_sha)"
    echo "previous: $(cat "$STAND_DIR/previous" 2>/dev/null || echo -)"
    docker ps --filter "name=^${COMPOSE_PROJECT_NAME}\$" --format '{{.Names}} {{.Status}} {{.Image}}'
    curl -fsS --max-time 3 "http://127.0.0.1:$TASKUS_PORT$(base_path "$(current_sha)")/healthz" && echo
    ;;
  *)
    die "unknown command $cmd (deploy, rollback, status)"
    ;;
esac
