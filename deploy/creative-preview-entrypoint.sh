#!/bin/sh
# Container entrypoint for cmd/creative-preview. All secrets arrive through the
# container environment or read-only mounts; never print their values.
set -eu

if [ -z "${CREATIVE_ORIGIN:-}" ] && [ -n "${SAAS_DOMAIN:-}" ]; then
  CREATIVE_ORIGIN="https://${SAAS_DOMAIN}"
fi
: "${CREATIVE_ORIGIN:?set CREATIVE_ORIGIN or SAAS_DOMAIN}"
: "${CREATIVE_DATABASE_URL:?set CREATIVE_DATABASE_URL}"
: "${TOS_BUCKET:?set TOS_BUCKET}"
: "${TOS_REGION:?set TOS_REGION}"
: "${TOS_ENDPOINT:?set TOS_ENDPOINT}"
: "${TOS_ACCESS_KEY_ID:?set TOS_ACCESS_KEY_ID}"
: "${TOS_SECRET_ACCESS_KEY:?set TOS_SECRET_ACCESS_KEY}"

set -- \
  -root /data \
  -listen 0.0.0.0 \
  -port 8080 \
  -prod \
  -origin "$CREATIVE_ORIGIN" \
  -canvas-dist /app/web-dist \
  -agent-host-dir /app/agent-host \
  -database-url "$CREATIVE_DATABASE_URL"

# Materialize the private TOS env file required by -tos-env-file from container
# environment variables (no secret persisted to the data volume).
umask 077
mkdir -p /app/run
tos_file=/app/run/tos.env
printf 'TOS_BUCKET=%s\nTOS_REGION=%s\nTOS_ENDPOINT=%s\nTOS_ACCESS_KEY_ID=%s\nTOS_SECRET_ACCESS_KEY=%s\n' \
  "$TOS_BUCKET" "$TOS_REGION" "$TOS_ENDPOINT" "$TOS_ACCESS_KEY_ID" "$TOS_SECRET_ACCESS_KEY" > "$tos_file"
chmod 0600 "$tos_file"

if [ "${CREATIVE_CANVAS_AGENT:-true}" = "false" ]; then
  set -- "$@" -canvas-agent=false
fi

set -- "$@" -tos-env-file "$tos_file"
if [ "${CREATIVE_ONECLICK:-true}" = "true" ]; then
  set -- "$@" -oneclick
  if [ "${CREATIVE_ONECLICK_WORKER:-true}" = "true" ]; then
    set -- "$@" -oneclick-worker
  fi
fi

exec /usr/local/bin/creative-preview "$@"
