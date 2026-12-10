#!/bin/sh
set -eu

fail() {
  printf '%s\n' "$*" >&2
  exit 2
}

host="${NODEHERDER_HOSTNAME:-}"
mode="${TLS_MODE:-internal}"

case "$host" in
  '')
    fail "NODEHERDER_HOSTNAME is empty."
    ;;
  *[!a-z0-9.-]*)
    fail "NODEHERDER_HOSTNAME must be a lowercase DNS name without a scheme, port or path: $host"
    ;;
  .*|*.)
    fail "NODEHERDER_HOSTNAME must not have a leading or trailing dot: $host"
    ;;
  *..*)
    fail "NODEHERDER_HOSTNAME must not contain empty labels: $host"
    ;;
esac
[ ${#host} -le 253 ] || fail "NODEHERDER_HOSTNAME is longer than 253 characters."

old_ifs=$IFS
IFS=.
for label in $host; do
  case "$label" in
    ''|[-]*|*-)
      fail "NODEHERDER_HOSTNAME has an invalid DNS label: $label"
      ;;
    *[!a-z0-9-]*)
      fail "NODEHERDER_HOSTNAME has an invalid DNS label: $label"
      ;;
  esac
  [ ${#label} -le 63 ] || fail "NODEHERDER_HOSTNAME label is longer than 63 characters: $label"
done
IFS=$old_ifs

case "$mode" in
  internal) ;;
  acme)
    case "$host" in
      *.*) ;;
      *)
        fail "TLS_MODE=acme needs a public FQDN, got $host"
        ;;
    esac
    case "$host" in
      *.local)
        fail "TLS_MODE=acme cannot issue a certificate for a .local hostname: $host"
        ;;
    esac
    case "$host" in
      *[!0-9.]*)
        ;;
      *)
        fail "TLS_MODE=acme needs a DNS name, not an IP address: $host"
        ;;
    esac
    email="${TLS_EMAIL:-}"
    [ -n "$email" ] || fail "TLS_EMAIL is required when TLS_MODE=acme."
    case "$email" in
      *[!A-Za-z0-9@._+-]*|*@*@*|@*|*@)
        fail "TLS_EMAIL is not a valid email address: $email"
        ;;
      *@*)
        ;;
      *)
        fail "TLS_EMAIL is not a valid email address: $email"
        ;;
    esac
    ;;
  *)
    fail "TLS_MODE must be internal or acme, got $mode"
    ;;
esac

exec caddy run --config "/etc/caddy/Caddyfile.${mode}.caddy" --adapter caddyfile
