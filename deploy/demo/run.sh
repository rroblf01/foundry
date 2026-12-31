#!/bin/sh
# Serves the demo, starting from an empty database every RESET_SECONDS.
set -eu
export FOUNDRY_DEBUG=false
export FOUNDRY_DATABASE_PATH="${FOUNDRY_DATABASE_PATH:-/data/demo.db}"
export FOUNDRY_ALLOWED_HOSTS="${FOUNDRY_ALLOWED_HOSTS:-localhost,127.0.0.1}"

while true; do
	# A new key each round, which also signs everybody out.
	FOUNDRY_SECRET_KEY="$(head -c 48 /dev/urandom | base64 | tr -d '\n')"
	export FOUNDRY_SECRET_KEY
	rm -f "$FOUNDRY_DATABASE_PATH" "$FOUNDRY_DATABASE_PATH"-*
	blog migrate
	blog seeddemo
	# 124 and 143 are the statuses of the planned stop.
	status=0
	timeout "${RESET_SECONDS:-3600}" blog serve --addr ":${PORT:-8080}" || status=$?
	case "$status" in
	0 | 124 | 143) ;;
	*) exit "$status" ;;
	esac
done
