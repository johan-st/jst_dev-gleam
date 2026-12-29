#!/bin/sh
set -eu

: "${FLY_APP_NAME:?}" "${FLY_PROCESS_GROUP:?}" "${FLY_PRIVATE_IP:?}"
: "${NATS_APP_PUBLIC_KEY:?}" "${NATS_ADMIN_PUBLIC_KEY:?}" "${NATS_ROUTE_PASSWORD:?}"

if ! grep -q ' /data ' /proc/mounts; then
    echo "Missing JetStream volume at /data" >&2
    exit 1
fi

# Route credentials must be safe to interpolate into a URL.
case "$NATS_ROUTE_PASSWORD" in
    *[!0-9a-fA-F]*) echo "Expected a hex route password" >&2; exit 1 ;;
esac
if [ "${#NATS_ROUTE_PASSWORD}" -lt 64 ]; then
    echo "Expected at least 32 bytes of route password" >&2
    exit 1
fi

export NATS_ROUTE_1="nats://route:${NATS_ROUTE_PASSWORD}@$1.process.${FLY_APP_NAME}.internal:6222"
export NATS_ROUTE_2="nats://route:${NATS_ROUTE_PASSWORD}@$2.process.${FLY_APP_NAME}.internal:6222"
exec nats-server --config /etc/nats/nats.conf
