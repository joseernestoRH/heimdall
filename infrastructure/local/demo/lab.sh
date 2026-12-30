#!/bin/sh
# Unified local Demo Lab (issue #43). Needs Docker with Compose and python3.
#
#   ./demo/lab.sh start        build, start and seed; safe to repeat
#   ./demo/lab.sh status       show services and whether data is present
#   ./demo/lab.sh stop         stop everything and keep stored data
#   ./demo/lab.sh reset --yes  stop and delete the stored lab data
exec python3 -B "$(dirname "$0")/lab.py" "$@"
