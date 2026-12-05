#!/usr/bin/env bash
# Generates Mosquitto credentials and points backend/.env and Zigbee2MQTT at them.
# Re-running rotates the broker password. The password is written to files only, never printed.
set -euo pipefail

# Directory where this script sits; backend/scripts -> backend
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

# Load the root .env if present
ENV_PATH="$ROOT_DIR/../.env"
if [ -f "$ENV_PATH" ]; then
  echo "🔄 Loading $ENV_PATH"
  set -a
  # shellcheck disable=SC1090
  source "$ENV_PATH"
  set +a
else
  echo "⚠️  No .env found at $ENV_PATH"
fi

if [ -z "${DATA_ROOT:-}" ]; then
  echo "❌ DATA_ROOT env variable not set."
  echo "Add to your .env or export it:"
  echo "    export DATA_ROOT=/opt/nodeherder"
  exit 1
fi

echo "📁 DATA_ROOT = $DATA_ROOT"

MQTT_USERNAME="mqttuser"
# base64 output contains only A-Z a-z 0-9 + / =, so it is safe in YAML, .env and sh quoting.
MQTT_PASSWORD="$(openssl rand -base64 16)"

# replace_file_atomically TARGET SOURCE: portable replacement for sed -i (GNU and BSD differ).
replace_file_atomically() {
  cat "$2" > "$1"
  rm -f "$2"
}

# set_env_var FILE KEY VALUE: update KEY=... in place or append it. VALUE is passed through
# the environment so awk does not interpret backslashes or other characters in it.
set_env_var() {
  local file=$1 key=$2 tmp
  tmp="$(mktemp "${file}.XXXXXX")"
  KEY="$key" VALUE="$3" awk '
    BEGIN { done = 0 }
    index($0, ENVIRON["KEY"] "=") == 1 { print ENVIRON["KEY"] "=" ENVIRON["VALUE"]; done = 1; next }
    { print }
    END { if (!done) print ENVIRON["KEY"] "=" ENVIRON["VALUE"] }
  ' "$file" > "$tmp"
  replace_file_atomically "$file" "$tmp"
}

# set_yaml_key FILE SECTION KEY VALUE: set KEY under the top-level SECTION of a block YAML file,
# leaving every other section untouched (frontend.port must never become a serial port). A
# missing key is added at the top of its section; a missing section is appended.
set_yaml_key() {
  local file=$1 tmp
  tmp="$(mktemp "${file}.XXXXXX")"
  SECTION="$2" KEY="$3" VALUE="$4" awk '
    function emit() { print "  " ENVIRON["KEY"] ": " ENVIRON["VALUE"]; done = 1 }
    BEGIN { insection = 0; done = 0 }
    /^[^[:space:]#][^:]*:/ {
      if (insection && !done) emit()
      split($0, parts, ":")
      insection = (parts[1] == ENVIRON["SECTION"])
      print
      next
    }
    insection && !done && $0 ~ "^[[:space:]]+" ENVIRON["KEY"] ":" {
      match($0, /^[[:space:]]+/)
      print substr($0, 1, RLENGTH) ENVIRON["KEY"] ": " ENVIRON["VALUE"]
      done = 1
      next
    }
    { print }
    END {
      if (insection && !done) emit()
      else if (!done) { print ""; print ENVIRON["SECTION"] ":"; emit() }
    }
  ' "$file" > "$tmp"
  replace_file_atomically "$file" "$tmp"
}

# --------------------------------------
# MQTT folders under DATA_ROOT
# --------------------------------------
CONFIG_DIR="$DATA_ROOT/mqtt/config"
DATA_DIR="$DATA_ROOT/mqtt/data"
LOG_DIR="$DATA_ROOT/mqtt/log"

mkdir -p "$CONFIG_DIR" "$DATA_DIR" "$LOG_DIR"

# Permissions the mosquitto container can read
chmod -R 755 "$CONFIG_DIR" "$DATA_DIR" "$LOG_DIR"

CURRENT_UID=$(id -u)
CURRENT_GID=$(id -g)

# Create the password file with the current user's ownership. The credentials are passed as
# container environment variables rather than interpolated into the shell command.
docker run --rm \
  --user "$CURRENT_UID:$CURRENT_GID" \
  -e MQTT_USERNAME="$MQTT_USERNAME" \
  -e MQTT_PASSWORD="$MQTT_PASSWORD" \
  -v "$CONFIG_DIR:/mosquitto/config" \
  eclipse-mosquitto:2.0.23 \
  sh -c 'touch /mosquitto/config/password.txt && chmod 600 /mosquitto/config/password.txt && mosquitto_passwd -b /mosquitto/config/password.txt "$MQTT_USERNAME" "$MQTT_PASSWORD"'

chmod 600 "$CONFIG_DIR/password.txt"

echo "✅ Password written → $CONFIG_DIR/password.txt"

MOSQ_CONF="$CONFIG_DIR/mosquitto.conf"
if [ ! -f "$MOSQ_CONF" ]; then
  cat <<EOF > "$MOSQ_CONF"
allow_anonymous false
password_file /mosquitto/config/password.txt
listener 1883
EOF
  echo "✅ Created → $MOSQ_CONF"
else
  echo "ℹ️  Existing config found → $MOSQ_CONF"
fi

# --------------------------------------
# backend/.env stays inside the repository checkout
# --------------------------------------
ENV_FILE="$ROOT_DIR/.env"
touch "$ENV_FILE"

MQTT_URL="tcp://mqtt:1883"
set_env_var "$ENV_FILE" MQTT_USER "$MQTT_USERNAME"
set_env_var "$ENV_FILE" MQTT_PASS "$MQTT_PASSWORD"
set_env_var "$ENV_FILE" MQTT_URL "$MQTT_URL"

echo ""
echo "✅ MQTT credentials generated for user $MQTT_USERNAME"
echo "   The password is stored in $ENV_FILE (MQTT_PASS) and $CONFIG_DIR/password.txt; it is not printed."
echo "✅ MQTT_URL = $MQTT_URL"

######################################################################
# Zigbee2MQTT configuration.yaml
######################################################################

Z2M_DIR="$DATA_ROOT/zigbee2mqtt-data"
mkdir -p "$Z2M_DIR"
Z2M_CONFIG="$Z2M_DIR/configuration.yaml"

echo ""
echo "🔧 Updating Zigbee2MQTT config: $Z2M_CONFIG"

Z2M_MQTT_SERVER="${MQTT_URL/tcp:\/\//mqtt://}"
Z2M_SERIAL_PORT="${Z2M_SERIAL_PORT:-/dev/ttyUSB0}"

if [ -f "$Z2M_CONFIG" ]; then
  echo "ℹ️  Config exists → patching mqtt.server/user/password and serial.port only"
  cp "$Z2M_CONFIG" "$Z2M_CONFIG.bak.$(date +%s)"
  set_yaml_key "$Z2M_CONFIG" mqtt server "$Z2M_MQTT_SERVER"
  set_yaml_key "$Z2M_CONFIG" mqtt user "$MQTT_USERNAME"
  set_yaml_key "$Z2M_CONFIG" mqtt password "$MQTT_PASSWORD"
  set_yaml_key "$Z2M_CONFIG" serial port "$Z2M_SERIAL_PORT"
  echo "✅ Zigbee2MQTT config patched"
else
  echo "⚠️  No config found → creating fresh minimal config"
  # Pairing is enabled from the UI when needed; it is not left open by default.
  cat <<EOF > "$Z2M_CONFIG"
mqtt:
  base_topic: zigbee2mqtt
  server: ${Z2M_MQTT_SERVER}
  user: ${MQTT_USERNAME}
  password: ${MQTT_PASSWORD}

serial:
  port: ${Z2M_SERIAL_PORT}

frontend:
  port: 8080

advanced:
  network_key: GENERATE
  last_seen: ISO_8601_local
EOF
  echo "✅ Zigbee2MQTT configuration created"
fi

echo "✅ Done"
