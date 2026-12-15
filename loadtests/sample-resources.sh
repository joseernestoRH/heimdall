#!/usr/bin/env bash
# Samples CPU% and RSS for a PID while k6 runs. Writes JSON lines then a summary.
# No invented numbers — empty file if the PID exits early.
set -euo pipefail
PID="${1:?pid required}"
OUT="${2:?output path required}"
INTERVAL_SEC="${3:-2}"
: >"$OUT"
samples=0
while kill -0 "$PID" 2>/dev/null; do
  if [[ -r "/proc/$PID/stat" && -r "/proc/$PID/status" ]]; then
    # utime+stime (ticks) and rss pages from /proc
    read -r _ _ _ _ _ _ _ _ _ _ _ _ _ utime stime _ _ _ _ _ _ _ _ rss _ <"/proc/$PID/stat" || true
    vmrss=$(awk '/VmRSS:/ {print $2}' "/proc/$PID/status" 2>/dev/null || echo 0)
    printf '{"ts":%s,"pid":%s,"utime":%s,"stime":%s,"rss_kb":%s}\n' \
      "$(date +%s)" "$PID" "${utime:-0}" "${stime:-0}" "${vmrss:-0}" >>"$OUT"
    samples=$((samples + 1))
  else
    # macOS / fallback: ps
    line=$(ps -o pid=,pcpu=,rss= -p "$PID" 2>/dev/null || true)
    if [[ -n "$line" ]]; then
      # shellcheck disable=SC2086
      set -- $line
      printf '{"ts":%s,"pid":%s,"pcpu":%s,"rss_kb":%s}\n' "$(date +%s)" "$1" "$2" "$3" >>"$OUT"
      samples=$((samples + 1))
    fi
  fi
  sleep "$INTERVAL_SEC"
done
printf '{"samples":%s,"note":"per-sample lines above; pcpu/rss from host tools"}\n' "$samples" >>"$OUT"
