#!/bin/sh
# Run the track name and order probe once in a running REAPER. Ask the owner
# first, and only with nothing playing or recording. It uses the installed
# runner's ordinary script path as it is, and changes neither the runner nor
# anything in REAPER's own folder. The probe works in a project tab of its own.
# Only a REAPER run by the same macOS account counts: another account's REAPER
# can be open on the same Mac.
set -eu

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
root="$HOME/.ori-reaper"
work="$root/reaper-track-order-spike"

port=$(/usr/sbin/lsof -nP -a -u "$(id -un)" -c REAPER -iTCP -sTCP:LISTEN -Fn 2>/dev/null | awk -F: '/^n/ {print $NF; exit}')
[ -n "$port" ] || { echo "REAPER listener unavailable" >&2; exit 1; }
curl -fsS -m 5 "http://127.0.0.1:$port/_/TRANSPORT" >/dev/null
runner_id=$(tr -d '[:space:]' < "$root/runner.id")

mkdir -p "$work"
chmod 0750 "$work"
rm -f "$work/result.json"
python3 - "$work/kick_in.wav" <<'PY'
import math, struct, sys, wave
with wave.open(sys.argv[1], "wb") as out:
    out.setnchannels(1); out.setsampwidth(2); out.setframerate(8000)
    out.writeframes(b"".join(
        struct.pack("<h", int(12000 * math.exp(-n / 300) * math.sin(n * 0.05))) for n in range(2000)))
PY

rm -f "$root/last_status.txt"
staged=$(mktemp "$root/.track-order-XXXXXX")
sed "s|@@WORK@@|$work|" "$here/track-order-probe.lua" > "$staged"
chmod 0600 "$staged"
mv "$staged" "$root/inbox.lua"
curl -sS -m 8 "http://127.0.0.1:$port/_/$runner_id" >/dev/null 2>&1 || true

tries=0
while [ ! -f "$work/result.json" ]; do
  if [ -f "$root/last_status.txt" ] && grep -q '^error' "$root/last_status.txt"; then
    cat "$root/last_status.txt" >&2
    exit 1
  fi
  tries=$((tries + 1))
  [ "$tries" -lt 600 ] || { echo "the probe did not finish within a minute" >&2; exit 1; }
  sleep 0.1
done
python3 -m json.tool "$work/result.json" > "$here/observed-result.json"
echo "probe finished; result in $here/observed-result.json"
