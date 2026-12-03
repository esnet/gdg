#!/usr/bin/env bash
# Wraps `hugo server` with an auto-restart loop.
#
# Hugo has a known upstream race condition (gohugoio/hugo#13492) that panics
# when building multiple languages together on sites using templates.Defer-based
# shortcodes (Relearn's notice/expand). With three doc versions the panic now
# hits on every startup, not just intermittently.
#
# Fix: render only the "current" segment during local dev via --renderSegments.
# Archived versions (0.10.0, 0.9.6) are static snapshots — there is no reason
# to serve them locally while editing current docs. Set DEV_ALL_SEGMENTS=1 to
# include them anyway (expect occasional restarts due to the upstream race).
#
# We also clear Hugo's on-disk resource cache before every (re)start. A panic
# mid-build can leave the cache half-written; reusing it can result in a server
# that appears healthy but silently serves stale/missing pages.
set -uo pipefail

cleanup() {
  exit 0
}
trap cleanup INT TERM

if [ "${DEV_ALL_SEGMENTS:-0}" = "1" ]; then
  SEGMENT_ARGS=(--renderSegments current --renderSegments v0100 --renderSegments v096)
else
  SEGMENT_ARGS=(--renderSegments current)
fi

while true; do
  rm -rf resources .hugo_build.lock
  hugo server "${SEGMENT_ARGS[@]}" "$@"
  status=$?
  if [ "$status" -eq 0 ] || [ "$status" -eq 130 ]; then
    exit 0
  fi
  echo "" >&2
  echo "hugo server exited unexpectedly (status $status) - most likely the known Hugo templates.Defer race (gohugoio/hugo#13492), not a real error. Clearing the build cache and restarting..." >&2
  sleep 1
done
