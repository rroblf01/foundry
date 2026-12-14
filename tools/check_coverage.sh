#!/usr/bin/env bash
# Enforce the repository coverage floor. Usage:
#   tools/check_coverage.sh
# COVERAGE_MIN overrides the default (68%).
set -euo pipefail

minimum="${COVERAGE_MIN:-68}"
profile="${COVERAGE_PROFILE:-/tmp/foundry-cover.out}"
log="${COVERAGE_LOG:-/tmp/foundry-cover-run.log}"

go test -coverprofile="$profile" ./... >"$log" 2>&1
total="$(go tool cover -func="$profile" | awk '/^total:/{gsub("%", "", $3); print $3}')"
if [[ -z "$total" ]]; then
  echo "coverage: no total line in $profile" >&2
  exit 1
fi

printf 'coverage total: %s%% (minimum %s%%)\n' "$total" "$minimum"
awk -v total="$total" -v minimum="$minimum" 'BEGIN {
  if (total + 0 < minimum + 0) {
    printf "coverage %.1f%% is below the %.1f%% threshold\n", total, minimum > "/dev/stderr"
    exit 1
  }
}'

# Surface the lowest-tested packages to make regressions easy to diagnose.
grep 'coverage:' "$log" |
  sed -E 's#.*foundry/v2(/[^[:space:]]*).*coverage: ([0-9.]+)%.*#\1 \2#' |
  grep '^/' |
  sort -k2 -n | head -10 || true
