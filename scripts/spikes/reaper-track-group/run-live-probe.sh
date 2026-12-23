#!/bin/sh
# Run the track group probe once in a running REAPER. Ask the owner first, and
# only with nothing playing or recording. It uses the installed runner's
# ordinary script path as it is, and changes neither the runner nor anything in
# REAPER's own folder. The probe works in a project tab of its own and renders
# 185 quarter-second files into its own folder, so REAPER shows its render
# window over and over; leave REAPER alone until the script says it finished.
# Only a REAPER run by the same macOS account counts: another account's REAPER
# can be open on the same Mac.
set -eu

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
root="$HOME/.ori-reaper"
work="$root/reaper-track-group-spike"

port=$(/usr/sbin/lsof -nP -a -u "$(id -un)" -c REAPER -iTCP -sTCP:LISTEN -Fn 2>/dev/null | awk -F: '/^n/ {print $NF; exit}')
[ -n "$port" ] || { echo "REAPER listener unavailable" >&2; exit 1; }
curl -fsS -m 5 "http://127.0.0.1:$port/_/TRANSPORT" >/dev/null
runner_id=$(tr -d '[:space:]' < "$root/runner.id")

mkdir -p "$work/renders"
chmod 0750 "$work"
rm -f "$work/result.json" "$work/progress.json"
find "$work" -maxdepth 1 -name '*.RPP' -delete
find "$work/renders" -maxdepth 1 -name '*.wav' -delete
python3 "$here/compare.py" sources "$work"

rm -f "$root/last_status.txt"
staged=$(mktemp "$root/.track-group-XXXXXX")
sed "s|@@WORK@@|$work|" "$here/track-group-probe.lua" > "$staged"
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
  [ "$tries" -lt 1100 ] || { echo "the probe did not finish; see $work/progress.json" >&2; exit 1; }
  sleep 0.5
done
python3 "$here/compare.py" report "$work" "$here/observed-result.json"
echo "probe finished; result in $here/observed-result.json"
