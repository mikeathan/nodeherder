#!/usr/bin/env bash
set -Eeuo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
INVOCATION_DIR="$PWD"
ACTION=help
STACK=all
DRY_RUN=false
NO_CACHE=false
CONNECTIONS=false
FIX_OWNERSHIP=false
FOLLOW=false
TLS=false
TAIL=100
TAIL_SET=false
COLOR=true
BACKUP_TO="$ROOT_DIR/backups"
BACKUP_TO_SET=false
RESTORE_FROM=""
INCLUDE_KEYS=false
IMAGE_TAG=""
REGISTRY="${NODEHERDER_IMAGE_REGISTRY:-}"
STEP=initializing
START_TIME=$SECONDS

usage() {
  printf '%s\n' \
    'NodeHerder stack manager' \
    'Usage: scripts/manage-stack.sh <action> [all|backend|frontend] [options]' \
    '' \
    '  start      Create/start services (build missing images)' \
    '  stop       Stop services; keep containers and data' \
    '  down       Remove selected containers; keep persistent data' \
    '  restart    Restart existing containers; does not rebuild' \
    '  pull       Refresh external service images without restarting' \
    '  build      Build application images without restarting' \
    '  rebuild    Pull/build first, then replace changed containers' \
    '  backup     Stop the backend, write an archive and restart it' \
    '  restore    Stop the backend, replace data/config from an archive and restart it' \
    '  compact    Stop the backend, compact its databases and restart it' \
    '  tls-ca     Write the internal CA certificate to --to PATH (TLS mode)' \
    '  status     Show selected containers, including stopped ones' \
    '  logs       Show selected logs (last 100 lines per service)' \
    '  validate   Validate Compose configuration without a daemon' \
    '' \
    '  --dry-run    Print commands only; no Docker/config/daemon checks' \
    '  --no-cache   Disable build cache (build/rebuild only)' \
    '  --connections Use a pre-provisioned read-only host keyring instead of managed Docker keys' \
    '  --tls        Add the Caddy HTTPS edge (frontend/all only)' \
    '  --fix-ownership Repair managed data/log and keyring ownership (start/rebuild only)' \
    '  --to PATH    Backup destination (backup) or CA output file (tls-ca)' \
    '  --from FILE  Archive to restore (restore only)' \
    '  --include-keys Include managed keyring volumes in a backup' \
    '  --image-tag TAG Use a published application image tag (start/pull only)' \
    '  --registry HOST[/PATH] Published image registry (with --image-tag)' \
    '  --follow     Follow logs until interrupted (logs only)' \
    '  --tail N     Log lines per service, or all (logs only)' \
    '  --no-color   Disable color (also honors NO_COLOR)' \
    '  -h, --help   Show help without Docker' \
    '' \
    'backend includes backend, mqtt, zigbee2mqtt; frontend includes frontend.' \
    'all uses compose.yml core/ui profiles as one project. Run from any directory.' \
    'start/rebuild/restart check broker/Zigbee2MQTT setup, backend MQTT credentials and' \
    'Z2M_DEVICE before containers; run backend/scripts/setup-backend.sh once on a fresh host.' \
    'Backend 4110 is internal; use the frontend proxy for /api, /mcp and /ws.' \
    'TLS: NODEHERDER_HOSTNAME (default nodeherder.local), TLS_MODE=internal|acme, TLS_EMAIL.' \
    '  --tls moves the public listener to Caddy on 80/443; export the root CA with tls-ca.' \
    'TRUSTED_PROXY_CIDRS defaults to the edge subnet NODEHERDER_EDGE_SUBNET.' \
    'start/rebuild check backend/data and backend/logs ownership on Linux (container UID 65532).' \
    'backup/restore/compact stop the backend; they require an existing stack.' \
    'Ubuntu/Linux: Bash, dirname, sed, stat, Docker Engine + Compose v2; host Node optional.' \
    'APP_VERSION overrides build version; COMPOSE_PROJECT_NAME overrides project.' \
    'Setup and lifecycle details: docs/setup.md'
}

die() { printf 'Error: %s\n' "$*" >&2; exit 2; }
on_error() {
  local code=$?
  printf '\nFailed while %s (exit %s). Later steps were not run.\n' "$STEP" "$code" >&2
  exit "$code"
}
trap on_error ERR
trap 'printf "\nInterrupted; check status before retrying.\n" >&2; exit 130' INT
trap 'printf "\nTerminated; check status before retrying.\n" >&2; exit 143' TERM

if (($#)); then
  case "$1" in
    help|-h|--help) usage; exit 0 ;;
    --*) die "Expected an action first. Use --help." ;;
    *) ACTION=$1; shift ;;
  esac
fi
if (($#)) && [[ "$1" != -* ]]; then STACK=$1; shift; fi
while (($#)); do
  case "$1" in
    --dry-run) DRY_RUN=true ;;
    --no-cache) NO_CACHE=true ;;
    --connections) CONNECTIONS=true ;;
    --tls) TLS=true ;;
    --fix-ownership) FIX_OWNERSHIP=true ;;
    --follow) FOLLOW=true ;;
    --no-color) COLOR=false ;;
    --include-keys) INCLUDE_KEYS=true ;;
    --to)
      (($# >= 2)) || die "--to needs a value."
      BACKUP_TO=$2; BACKUP_TO_SET=true; shift ;;
    --from)
      (($# >= 2)) || die "--from needs an archive path."
      RESTORE_FROM=$2; shift ;;
    --image-tag)
      (($# >= 2)) || die "--image-tag needs a tag."
      IMAGE_TAG=$2; shift ;;
    --registry)
      (($# >= 2)) || die "--registry needs a host or host/path."
      REGISTRY=$2; shift ;;
    --tail)
      (($# >= 2)) || die "--tail needs a nonnegative number or all."
      TAIL=$2; TAIL_SET=true; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "Unknown argument: $1. Use --help." ;;
  esac
  shift
done

case "$ACTION" in
  help) usage; exit 0 ;;
  start|stop|down|restart|pull|build|rebuild|backup|restore|compact|tls-ca|status|logs|validate) ;;
  *) die "Unknown action: $ACTION. Use --help." ;;
esac
case "$STACK" in all|backend|frontend) ;; *) die "Unknown stack: $STACK." ;; esac
if [[ "$ACTION" == tls-ca ]]; then TLS=true; fi
if $TLS && [[ "$STACK" == backend ]]; then
  die "--tls needs frontend or all (Caddy serves the UI and API)."
fi
if $CONNECTIONS && [[ "$STACK" == frontend ]]; then die "--connections needs backend or all."; fi
if $FIX_OWNERSHIP && [[ "$ACTION" != start && "$ACTION" != rebuild ]]; then
  die "--fix-ownership applies only to start/rebuild."
fi
if $NO_CACHE && [[ "$ACTION" != build && "$ACTION" != rebuild ]]; then
  die "--no-cache applies only to build/rebuild."
fi
if { $FOLLOW || $TAIL_SET; } && [[ "$ACTION" != logs ]]; then
  die "--follow and --tail apply only to logs."
fi
if $BACKUP_TO_SET && [[ "$ACTION" != backup && "$ACTION" != tls-ca ]]; then
  die "--to applies only to backup and tls-ca."
fi
if [[ "$ACTION" == tls-ca && "$BACKUP_TO_SET" != true ]]; then
  die "tls-ca needs --to FILE."
fi
if [[ -n "$RESTORE_FROM" && "$ACTION" != restore ]]; then
  die "--from applies only to restore."
fi
if [[ "$ACTION" == restore && -z "$RESTORE_FROM" ]]; then
  die "restore needs --from FILE."
fi
if $INCLUDE_KEYS && [[ "$ACTION" != backup ]]; then
  die "--include-keys applies only to backup."
fi
if [[ -n "$IMAGE_TAG" && "$ACTION" != start && "$ACTION" != pull ]]; then
  die "--image-tag applies only to start/pull."
fi
if [[ -n "$REGISTRY" && -z "$IMAGE_TAG" ]]; then
  die "--registry needs --image-tag."
fi
if [[ "$ACTION" == backup || "$ACTION" == restore || "$ACTION" == compact ]] && [[ "$STACK" == frontend ]]; then
  die "$ACTION needs backend or all."
fi
[[ "$TAIL" == all || "$TAIL" =~ ^[0-9]+$ ]] || die "Invalid --tail: $TAIL."

# Read a setting with shell environment precedence over the root .env, matching Compose.
env_value() {
  local name="$1"
  local value="${!name:-}"
  if [[ -z "$value" && -f "$ROOT_DIR/.env" ]]; then
    value=$(sed -n "s/^${name}=//p" "$ROOT_DIR/.env" | tail -n 1)
  fi
  printf '%s' "$value"
}

# Read a value from a dotenv file without sourcing it or printing it.
env_file_value() {
  local file="$1" name="$2"
  [[ -f "$file" ]] || return 0
  sed -n "s/^${name}=//p" "$file" | tail -n 1
}

# Required before any start/rebuild/restart: the one-time host bootstrap and coordinator
# path. Report all problems together with fixes; never print credential values.
check_stack_prerequisites() {
  $DRY_RUN && return 0
  local data_root device backend_env key value problem path
  local problems=() candidates=()
  local needs_setup=false needs_device=false
  data_root=$(env_value DATA_ROOT)

  if [[ -z "$data_root" ]]; then
    problems+=("DATA_ROOT is not set; set it in .env (see docs/setup.md)")
    needs_setup=true
  else
    if [[ ! -f "$data_root/mqtt/config/mosquitto.conf" ]]; then
      problems+=("Mosquitto configuration is missing: $data_root/mqtt/config/mosquitto.conf")
      needs_setup=true
    fi
    if [[ ! -s "$data_root/mqtt/config/password.txt" ]]; then
      problems+=("Mosquitto password file is missing or empty: $data_root/mqtt/config/password.txt")
      needs_setup=true
    fi
    if [[ ! -f "$data_root/zigbee2mqtt-data/configuration.yaml" ]]; then
      problems+=("Zigbee2MQTT configuration is missing: $data_root/zigbee2mqtt-data/configuration.yaml")
      needs_setup=true
    fi
  fi

  backend_env="$ROOT_DIR/backend/.env"
  if [[ ! -f "$backend_env" ]]; then
    problems+=("backend/.env is missing MQTT credentials")
    needs_setup=true
  else
    for key in MQTT_USER MQTT_PASS MQTT_URL; do
      value=$(env_file_value "$backend_env" "$key")
      if [[ -z "$value" ]]; then
        problems+=("backend/.env is missing a non-empty $key")
        needs_setup=true
      fi
    done
  fi

  device=$(env_value Z2M_DEVICE)
  if [[ -z "$device" ]]; then
    problems+=("Z2M_DEVICE is not set; add the Zigbee coordinator path to .env")
    needs_device=true
  elif [[ "$device" == *your-zigbee-dongle* ]]; then
    problems+=("Z2M_DEVICE is still the example placeholder: $device")
    needs_device=true
  elif [[ ! -e "$device" ]]; then
    problems+=("Z2M_DEVICE does not exist on this host: $device")
    needs_device=true
  fi

  ((${#problems[@]} == 0)) && return 0

  printf '\nError: the stack cannot start yet; host setup is incomplete:\n' >&2
  for problem in "${problems[@]}"; do
    printf '  - %s\n' "$problem" >&2
  done

  if $needs_setup; then
    printf '\nRun the one-time setup from the repository root:\n  ./backend/scripts/setup-backend.sh\n' >&2
    if [[ -n "$data_root" ]]; then
      if [[ -e "$data_root" && ! -w "$data_root" ]] || [[ ! -e "$data_root" && ! -w "$(dirname "$data_root")" ]]; then
        printf 'If DATA_ROOT is not writable by your user, fix ownership first:\n  sudo chown -R %q %q\n' \
          "$(id -un):$(id -gn)" "$data_root" >&2
      fi
    fi
  fi

  if $needs_device; then
    printf '\nSet Z2M_DEVICE in .env to the Zigbee coordinator device, then retry.\n' >&2
    for path in /dev/serial/by-id/*; do
      if [[ -e "$path" ]]; then candidates+=("$path"); fi
    done
    if ((${#candidates[@]})); then
      printf 'Detected serial devices:\n' >&2
      for path in "${candidates[@]}"; do
        printf '  %s\n' "$path" >&2
      done
    else
      printf 'No /dev/serial/by-id devices were found; attach the coordinator or set its device path.\n' >&2
    fi
  fi
  exit 2
}

# Normalise the TLS hostname before Compose renders HTTPS origins. The backend compares
# origins as exact strings, so an uppercase or trailing-dot name would load the UI but
# 403 CSRF-protected writes.
normalize_tls_hostname() {
  local host label old_ifs
  host=$(env_value NODEHERDER_HOSTNAME)
  host="${host:-nodeherder.local}"
  host="${host,,}"
  host="${host%.}"
  [[ ${#host} -le 253 ]] || die "NODEHERDER_HOSTNAME is longer than 253 characters."
  [[ "$host" =~ ^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$ ]] || die \
    "NODEHERDER_HOSTNAME must be a lowercase DNS name without a scheme, port or path."
  [[ "$host" != *..* ]] || die "NODEHERDER_HOSTNAME must not contain empty labels."
  old_ifs=$IFS
  IFS=.
  for label in $host; do
    [[ ${#label} -le 63 && "$label" != -* && "$label" != *- ]] || die \
      "NODEHERDER_HOSTNAME has an invalid DNS label: $label"
  done
  IFS=$old_ifs
  export NODEHERDER_HOSTNAME="$host"
}

# Fail before Compose pulls/builds/starts when the TLS settings cannot work. Caddy also
# re-checks these for manual overlay users, but a manager start must not leave a
# restarting edge behind.
validate_tls_settings() {
  local mode email
  normalize_tls_hostname

  mode=$(env_value TLS_MODE)
  mode="${mode:-internal}"
  case "$mode" in
    internal|acme) ;;
    *) die "TLS_MODE must be internal or acme, got '$mode'." ;;
  esac
  export TLS_MODE="$mode"

  [[ "$mode" == acme ]] || return 0

  case "$NODEHERDER_HOSTNAME" in
    *.*) ;;
    *) die "TLS_MODE=acme needs a public FQDN, got $NODEHERDER_HOSTNAME." ;;
  esac
  case "$NODEHERDER_HOSTNAME" in
    *.local) die "TLS_MODE=acme cannot issue a certificate for a .local hostname." ;;
  esac
  case "$NODEHERDER_HOSTNAME" in
    *[!0-9.]*) ;;
    *) die "TLS_MODE=acme needs a DNS name, not an IP address." ;;
  esac

  email=$(env_value TLS_EMAIL)
  [[ -n "$email" ]] || die "TLS_EMAIL is required when TLS_MODE=acme."
  case "$email" in
    *[!A-Za-z0-9@._+-]*|*@*@*|@*|*@) die "TLS_EMAIL is not a valid email address: $email" ;;
    *@*) ;;
    *) die "TLS_EMAIL is not a valid email address: $email" ;;
  esac
  export TLS_EMAIL="$email"
}

if $TLS; then
  if [[ "$ACTION" == tls-ca ]]; then
    tls_mode=$(env_value TLS_MODE)
    tls_mode="${tls_mode:-internal}"
    [[ "$tls_mode" == internal ]] || die \
      "tls-ca only exports the internal CA (TLS_MODE=$tls_mode)."
  fi
  validate_tls_settings
  # Caddy owns the public 80/443 listeners. The overlay binds nginx to loopback for
  # debugging; keep the port configurable but never on Caddy's ports.
  FRONTEND_HTTP_PORT="${FRONTEND_HTTP_PORT:-8080}"
  [[ "$FRONTEND_HTTP_PORT" =~ ^[1-9][0-9]*$ ]] || die \
    "FRONTEND_HTTP_PORT must be a number between 1 and 65535 without leading zeros."
  (( FRONTEND_HTTP_PORT <= 65535 )) || die "FRONTEND_HTTP_PORT must be at most 65535."
  (( FRONTEND_HTTP_PORT != 80 && FRONTEND_HTTP_PORT != 443 )) || die \
    "FRONTEND_HTTP_PORT=${FRONTEND_HTTP_PORT} conflicts with the TLS edge; use another port."
  export FRONTEND_HTTP_PORT
fi

CYAN=''
GREEN=''
RESET=''
if $COLOR && [[ -t 1 && -z "${NO_COLOR:-}" && "${TERM:-dumb}" != dumb ]]; then
  CYAN=$'\033[36m'; GREEN=$'\033[32m'; RESET=$'\033[0m'
fi
heading() { printf '\n%s> %s%s\n' "$CYAN" "$*" "$RESET"; }
run() {
  if $DRY_RUN; then
    printf '  '; printf '%q ' "$@"; printf '\n'
  else
    "$@"
  fi
}

# Resolve Compose paths/environment from the repository, never the caller's cwd.
cd -- "$ROOT_DIR"
if $BACKUP_TO_SET && [[ "$BACKUP_TO" != /* ]]; then BACKUP_TO="$INVOCATION_DIR/$BACKUP_TO"; fi
if [[ -n "$RESTORE_FROM" && "$RESTORE_FROM" != /* ]]; then RESTORE_FROM="$INVOCATION_DIR/$RESTORE_FROM"; fi
COMPOSE=(docker compose --project-directory "$ROOT_DIR")
if ! $COLOR || [[ ! -t 1 || -n "${NO_COLOR:-}" ]]; then COMPOSE+=(--ansi never); fi
PROFILE_ARGS=()
if [[ "$STACK" == backend || "$STACK" == all ]]; then
  PROFILE_ARGS+=(--profile core)
fi
if [[ "$STACK" == frontend || "$STACK" == all ]]; then
  PROFILE_ARGS+=(--profile ui)
fi
if $TLS; then PROFILE_ARGS+=(--profile tls); fi
COMPOSE+=("${PROFILE_ARGS[@]}" -f "$ROOT_DIR/compose.yml")
if $TLS; then COMPOSE+=(-f "$ROOT_DIR/docker-compose.tls.yml"); fi
SERVICES=()
if [[ "$STACK" == backend || "$STACK" == all ]]; then
  SERVICES+=(backend mqtt zigbee2mqtt)
  if $CONNECTIONS; then COMPOSE+=(-f "$ROOT_DIR/docker-compose.connections.yml"); fi
fi
if [[ "$STACK" == frontend || "$STACK" == all ]]; then
  SERVICES+=(frontend)
  if $TLS; then SERVICES+=(caddy); fi
fi
# nginx resolves the static backend name at startup, so frontend starts its upstream
# dependency. Stop/down/logs/status keep the caller's exact scope.
UP_SERVICES=("${SERVICES[@]}")
if [[ "$STACK" == frontend ]]; then UP_SERVICES=(backend mqtt "${SERVICES[@]}"); fi

# Node is optional on deployment hosts. Keep the existing git-aware helper when available.
VERSION=
if [[ "$ACTION" == start || "$ACTION" == build || "$ACTION" == rebuild || "$ACTION" == backup ]]; then
  VERSION=${APP_VERSION:-}
  if [[ -z "$VERSION" ]]; then
    if command -v node >/dev/null 2>&1; then
      VERSION=$(node "$ROOT_DIR/frontend/scripts/get-version.cjs")
    else
      VERSION=$(sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
        "$ROOT_DIR/frontend/package.json")
    fi
  fi
  [[ "$VERSION" =~ ^[[:alnum:]][[:alnum:].+_-]*$ ]] || die "APP_VERSION must be a single version string."
  # Build metadata ('+') is valid in APP_VERSION but not in a Docker tag.
  LOCAL_IMAGE_TAG="${VERSION//+/_}"
  export APP_VERSION="$VERSION"
  export NODEHERDER_IMAGE_TAG="$LOCAL_IMAGE_TAG"
fi

# Published-image mode: Compose selects explicit registry names, so nothing is built.
IMAGE_MODE=false
if [[ -n "$IMAGE_TAG" ]]; then
  IMAGE_MODE=true
  [[ "$IMAGE_TAG" =~ ^[A-Za-z0-9_][A-Za-z0-9._-]*$ ]] || die "Invalid --image-tag: $IMAGE_TAG."
  [[ -n "$REGISTRY" ]] || die "--image-tag needs --registry or NODEHERDER_IMAGE_REGISTRY."
  [[ "$REGISTRY" =~ ^[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._-]+)*$ ]] || die "Invalid --registry: $REGISTRY."
  REGISTRY="${REGISTRY%/}"
  export NODEHERDER_IMAGE_TAG="$IMAGE_TAG"
  export NODEHERDER_BACKEND_IMAGE="$REGISTRY/nodeherder-backend:$IMAGE_TAG"
  export NODEHERDER_FRONTEND_IMAGE="$REGISTRY/nodeherder-frontend:$IMAGE_TAG"
fi

heading "NodeHerder | $ACTION | $STACK"
if $DRY_RUN; then
  printf 'Preview only; configuration and daemon have not been checked.\n'
else
  command -v docker >/dev/null 2>&1 || die "Docker is missing. Install Docker and Compose v2."
  docker compose version >/dev/null 2>&1 || die "Compose v2 is unavailable; install the docker compose plugin."
  STEP="validating configuration; see docs/setup.md for required environment files"
  "${COMPOSE[@]}" config --quiet
  if [[ "$ACTION" != validate ]]; then
    STEP="checking Docker daemon access"
    docker info --format '{{.ServerVersion}}' >/dev/null
  fi
  if [[ "$ACTION" == start || "$ACTION" == rebuild || "$ACTION" == restart ]]; then
    STEP="checking host setup prerequisites"
    check_stack_prerequisites
  fi
fi

build_images() {
  local args=(build --pull --build-arg "APP_VERSION=$VERSION")
  if $NO_CACHE; then args+=(--no-cache); fi
  # Caddy is a pinned external image; only the application images are built.
  local targets=() service
  for service in "${SERVICES[@]}"; do
    [[ "$service" == caddy ]] || targets+=("$service")
  done
  STEP="building application images"
  heading "Build version $VERSION"
  run "${COMPOSE[@]}" "${args[@]}" "${targets[@]}"
}

# Compose may normalize the project name, so ask Compose rather than deriving it from
# the checkout directory. The override still wins for existing deployments.
compose_project_name() {
  if [[ -n "${COMPOSE_PROJECT_NAME:-}" ]]; then printf '%s' "$COMPOSE_PROJECT_NAME"; return; fi
  "${COMPOSE[@]}" config 2>/dev/null | sed -n 's/^name:[[:space:]]*//p' | sed -n '1p'
}

# Explicit opt-in repair for upgrades from the old root-owned image. It touches only the
# manager-owned data/log directories and managed keyring volumes; external keys and
# --connections directories remain operator-owned.
repair_managed_ownership() {
  heading "Repairing managed ownership"
  local data="$ROOT_DIR/backend/data" logs="$ROOT_DIR/backend/logs"
  if $DRY_RUN; then
    printf '  docker run --rm -v %q -v %q alpine:3.24 sh -c %q\n' "$data:/data" "$logs:/logs" 'chown -R 65532:65532 /data /logs'
  else
    if ! run docker run --rm -v "$data:/data" -v "$logs:/logs" alpine:3.24 sh -c 'chown -R 65532:65532 /data /logs'; then
      die "Ownership repair failed. Run once: sudo chown -R 65532:65532 \"$data\" \"$logs\""
    fi
  fi
  if [[ -n "${INTEGRATION_KEYRING_FILE:-}" || -n "${DEVICE_PROVIDER_KEYRING_FILE:-}" ]]; then
    printf 'External keyring file override set; leaving it untouched. Fix its ownership manually if needed.\n' >&2
  fi
  local project volume name
  if $DRY_RUN; then
    project=${COMPOSE_PROJECT_NAME:-<compose-project>}
    for volume in integration-secrets device-provider-secrets; do
      printf '  # inspect and repair %s_%s when present\n' "$project" "$volume"
    done
    return 0
  fi
  project=$(compose_project_name)
  if [[ -z "$project" ]]; then
    printf 'Warning: could not determine the Compose project; managed keyring volumes were not repaired.\n' >&2
    return 0
  fi
  for volume in integration-secrets device-provider-secrets; do
    name="${project}_${volume}"
    if docker volume inspect "$name" >/dev/null 2>&1; then
      if ! run docker run --rm -v "$name:/secrets" alpine:3.24 sh -c 'chown -R 65532:65532 /secrets && mkdir -p /secrets/managed && chmod 700 /secrets/managed'; then
        die "Could not repair volume $name. Run once: docker run --rm -v $name:/secrets alpine:3.24 sh -c 'chown -R 65532:65532 /secrets && mkdir -p /secrets/managed && chmod 700 /secrets/managed'"
      fi
    fi
  done
}

# The backend image runs as distroless nonroot (65532). Docker creates a missing
# bind-mount directory as root, so a Linux host must own the two writable mounts with
# that UID. Check only by default; --fix-ownership repairs explicitly.
prepare_backend_storage() {
  [[ " $* " == *" backend "* ]] || return 0
  if $DRY_RUN; then
    if $FIX_OWNERSHIP; then
      repair_managed_ownership
    else
      printf '  # backend/data and backend/logs ownership checked on Linux before start\n'
    fi
    return 0
  fi
  heading "Backend storage"
  mkdir -p "$ROOT_DIR/backend/data" "$ROOT_DIR/backend/logs"
  if $FIX_OWNERSHIP; then
    repair_managed_ownership
  fi
  if [[ -f "$ROOT_DIR/.generated/compose.proxy-allowlist.yml" ]]; then
    printf 'Warning: .generated/compose.proxy-allowlist.yml is obsolete; remove it (the edge subnet now defines proxy trust).\n' >&2
  fi
  if [[ -z "${TRUSTED_PROXY_CIDRS:-}" && -f "$ROOT_DIR/.env" ]]; then
    configured=$(sed -n 's/^TRUSTED_PROXY_CIDRS=//p' "$ROOT_DIR/.env" | tail -n 1)
    if [[ -n "$configured" ]]; then
      printf 'Warning: TRUSTED_PROXY_CIDRS is set in the root .env and overrides the edge-subnet default. Remove it or point it at the edge subnet.\n' >&2
    fi
  fi
  if ! command -v uname >/dev/null 2>&1 || [[ "$(uname -s)" != Linux ]]; then
    printf 'Skipping UID ownership check (only enforced on Linux hosts).\n'
    return 0
  fi
  if ! command -v stat >/dev/null 2>&1; then
    printf 'Warning: stat is unavailable; cannot verify backend storage ownership.\n' >&2
    return 0
  fi
  local dir uid mode
  for dir in "$ROOT_DIR/backend/data" "$ROOT_DIR/backend/logs"; do
    uid=$(stat -c '%u' "$dir" 2>/dev/null || true)
    if [[ -n "$uid" && "$uid" != 65532 ]]; then
      die "$dir is owned by UID $uid, but the backend container runs as UID 65532.
Run once: sudo chown -R 65532:65532 \"$ROOT_DIR/backend/data\" \"$ROOT_DIR/backend/logs\"
Or rerun with --fix-ownership."
    fi
    mode=$(stat -c '%a' "$dir" 2>/dev/null || true)
    if [[ "$mode" =~ ^[0-7]+$ ]] && (( (8#$mode & 0200) == 0 )); then
      die "$dir is not writable by its owner, so UID 65532 cannot write it.
Run once: sudo chmod u+w \"$ROOT_DIR/backend/data\" \"$ROOT_DIR/backend/logs\"
Or rerun with --fix-ownership."
    fi
  done
  printf 'Backend data/log ownership matches the container user.\n'
}

# Maintenance actions stop only the backend; MQTT, Zigbee2MQTT and the UI keep running.
# They require an existing stack: the backend image/container must already be created.
backend_is_running() {
  [[ -n "$("${COMPOSE[@]}" ps -q backend 2>/dev/null || true)" ]]
}

restart_backend_hint() {
  printf 'Start it when ready: %s start backend\n' "$0" >&2
}

run_backup() {
  heading "Backup ${VERSION:-unknown}"
  local archive_name running=false
  archive_name="nodeherder-${VERSION:-unknown}-$(date -u +%Y%m%dT%H%M%SZ).tar.gz"
  if $DRY_RUN; then
    running=true
    printf '  mkdir -p %q\n' "$BACKUP_TO"
  else
    mkdir -p "$BACKUP_TO"
    if backend_is_running; then running=true; fi
  fi

  STEP="stopping backend for backup"
  run "${COMPOSE[@]}" stop backend
  local args=(run --rm --no-deps --user 0:0 --volume "$BACKUP_TO:/backup" \
    --entrypoint /backend/nodeherder backend -backup "/backup/$archive_name")
  if $INCLUDE_KEYS; then args+=(-include-keys); fi
  STEP="writing backup archive"
  if ! run "${COMPOSE[@]}" "${args[@]}"; then
    if $running && ! $DRY_RUN; then run "${COMPOSE[@]}" start backend || true; fi
    die "Backup failed. The backend was restarted if it had been running."
  fi
  STEP="setting archive ownership"
  if ! run docker run --rm --volume "$BACKUP_TO:/backup" alpine:3.24 \
    chown "$(id -u):$(id -g)" "/backup/$archive_name"; then
    printf 'Warning: could not change archive ownership; adjust it manually before copying.\n' >&2
  fi
  if $running; then
    STEP="restarting backend after backup"
    run "${COMPOSE[@]}" start backend
  fi
  printf 'Archive: %s\n' "$BACKUP_TO/$archive_name"
}

run_restore() {
  heading "Restore $(basename "$RESTORE_FROM")"
  if ! $DRY_RUN && [[ ! -f "$RESTORE_FROM" ]]; then
    die "Archive not found: $RESTORE_FROM"
  fi
  local running=false dir base
  if ! $DRY_RUN && backend_is_running; then running=true; fi

  STEP="stopping backend for restore"
  run "${COMPOSE[@]}" stop backend
  dir=$(dirname "$RESTORE_FROM")
  base=$(basename "$RESTORE_FROM")
  STEP="validating and restoring archive"
  if ! run "${COMPOSE[@]}" run --rm --no-deps --user 0:0 \
    --volume "$dir:/backup:ro" --entrypoint /backend/nodeherder backend \
    -restore "/backup/$base"; then
    printf 'Restore failed; the backend is stopped.\n' >&2
    restart_backend_hint
    exit 2
  fi
  if $running; then
    STEP="restarting backend after restore"
    run "${COMPOSE[@]}" start backend
  else
    printf 'Backend was not running; start it when ready.\n'
  fi
}

run_compact() {
  heading "Compact databases"
  local running=false
  if ! $DRY_RUN && backend_is_running; then running=true; fi

  STEP="stopping backend for compaction"
  run "${COMPOSE[@]}" stop backend
  STEP="compacting databases"
  if ! run "${COMPOSE[@]}" run --rm --no-deps --entrypoint /backend/nodeherder backend -compact; then
    printf 'Compaction failed; the backend is stopped. If it is an ownership error, run "rebuild --fix-ownership" once and retry.\n' >&2
    restart_backend_hint
    exit 2
  fi
  if $running; then
    STEP="restarting backend after compaction"
    run "${COMPOSE[@]}" start backend
  else
    printf 'Backend was not running; start it when ready.\n'
  fi
}

# A TLS stack leaves nodeherder-caddy running. Without --tls, Compose treats it as an
# orphan, so a plain stop/down/restart would leave ports 80/443 bound. Warn instead of
# silently doing the wrong thing.
warn_leftover_tls() {
  $TLS && return 0
  $DRY_RUN && return 0
  case "$ACTION" in start|stop|down|restart|status|logs|pull|build|rebuild) ;; *) return 0 ;; esac
  command -v docker >/dev/null 2>&1 || return 0
  if [[ -n "$(docker ps -q --filter 'name=^/nodeherder-caddy$' 2>/dev/null || true)" ]]; then
    printf 'Warning: nodeherder-caddy is running from a previous --tls stack. Rerun with --tls to manage it.\n' >&2
  fi
}

STEP="$ACTION services"
warn_leftover_tls
case "$ACTION" in
  start)
    if $IMAGE_MODE; then
      STEP="pulling published images"
      heading "Pull published images"
      run "${COMPOSE[@]}" pull "${UP_SERVICES[@]}"
    fi
    prepare_backend_storage "${UP_SERVICES[@]}"
    STEP="$ACTION services"
    START_ARGS=(-d)
    if $IMAGE_MODE; then START_ARGS+=(--no-build); fi
    run "${COMPOSE[@]}" up "${START_ARGS[@]}" "${UP_SERVICES[@]}" ;;
  stop) run "${COMPOSE[@]}" stop "${SERVICES[@]}" ;;
  down)
    if [[ "$STACK" == all ]]; then
      run "${COMPOSE[@]}" down
    else
      # Keep the shared network for the other stack; persistent volumes are never removed.
      run "${COMPOSE[@]}" stop "${SERVICES[@]}"
      run "${COMPOSE[@]}" rm --force "${SERVICES[@]}"
    fi ;;
  restart) run "${COMPOSE[@]}" restart "${SERVICES[@]}" ;;
  pull)
    if $IMAGE_MODE; then
      # Application images are published to the registry; do not skip buildable services.
      run "${COMPOSE[@]}" pull "${SERVICES[@]}"
    else
      run "${COMPOSE[@]}" pull --ignore-buildable "${SERVICES[@]}"
    fi ;;
  build) build_images ;;
  rebuild)
    STEP="pulling external service images"
    heading "Pull external images"
    run "${COMPOSE[@]}" pull --ignore-buildable "${SERVICES[@]}"
    build_images
    prepare_backend_storage "${UP_SERVICES[@]}"
    STEP="replacing changed containers"
    heading "Apply built images"
    run "${COMPOSE[@]}" up -d --no-build "${UP_SERVICES[@]}" ;;
  backup)
    run_backup ;;
  restore)
    run_restore ;;
  compact)
    run_compact ;;
  tls-ca)
    STEP="reading the internal CA certificate"
    heading "Internal CA certificate"
    if $DRY_RUN; then
      run "${COMPOSE[@]}" exec -T caddy cat /data/caddy/pki/authorities/local/root.crt
    else
      [[ ! -d "$BACKUP_TO" ]] || die "tls-ca --to must be a file path, not a directory."
      mkdir -p "$(dirname "$BACKUP_TO")"
      tmp_ca="${BACKUP_TO}.tmp.$$"
      if ! "${COMPOSE[@]}" exec -T caddy cat /data/caddy/pki/authorities/local/root.crt > "$tmp_ca"; then
        rm -f "$tmp_ca"
        die "Could not read the internal CA. Start the stack with --tls and TLS_MODE=internal first."
      fi
      first_line=$(head -n 1 "$tmp_ca" 2>/dev/null || true)
      if [[ "$first_line" != '-----BEGIN CERTIFICATE-----' ]]; then
        rm -f "$tmp_ca"
        die "Caddy returned no certificate. Check TLS_MODE=internal and the caddy logs."
      fi
      if ! mv -f "$tmp_ca" "$BACKUP_TO"; then
        rm -f "$tmp_ca"
        die "Could not write the CA certificate to $BACKUP_TO."
      fi
      printf 'Wrote %s. Only the public certificate was copied; the CA key stays in Caddy data.\n' "$BACKUP_TO"
    fi ;;
  status) run "${COMPOSE[@]}" ps --all "${SERVICES[@]}" ;;
  logs)
    LOG_ARGS=(logs --tail "$TAIL")
    if $FOLLOW; then LOG_ARGS+=(--follow); fi
    run "${COMPOSE[@]}" "${LOG_ARGS[@]}" --timestamps "${SERVICES[@]}" ;;
  validate)
    if $DRY_RUN; then run "${COMPOSE[@]}" config --quiet; fi
    printf 'Configuration %s.\n' "$(if $DRY_RUN; then printf 'check previewed'; else printf valid; fi)" ;;
esac

if $DRY_RUN; then
  printf '\nPreview complete; nothing was executed.\n'
else
  printf '\n%sCompleted%s in %ss.\n' "$GREEN" "$RESET" "$((SECONDS - START_TIME))"
  if [[ "$ACTION" == start || "$ACTION" == rebuild ]]; then
    printf 'Containers started; use status/logs to check application readiness.\n'
  fi
fi
