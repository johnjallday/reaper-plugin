#!/bin/sh
# Make a new track group in a running REAPER with the canonical scripts, and
# check that the render stays the same and that one undo takes the group away.
# Ask the owner first, and only with nothing playing or recording. It opens a
# project of its own in the current tab and puts the owner's back at the end, and
# it renders only into its own folder. It needs version 4 of the Ori runner.
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
helper="$repo/scripts/live_tidy_group.py"
switcher="$repo/scripts/live-project-smoke.sh"
scripts="$repo/skills/reaper-project-tidy/scripts"
root="$HOME/.ori-reaper"
work="$root/tidy-group-smoke"
previous="$work/previous-project.txt"
opened=false

cleanup() {
  if [ "$opened" = true ]; then
    "$switcher" restore "$work/group.RPP" "$previous" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT HUP INT TERM

port=$(/usr/sbin/lsof -nP -a -u "$(id -un)" -c REAPER -iTCP -sTCP:LISTEN -Fn 2>/dev/null | awk -F: '/^n/ {print $NF; exit}')
[ -n "$port" ] || { echo "REAPER listener unavailable" >&2; exit 1; }
[ "$(tr -d '[:space:]' < "$root/runner.version")" = 4 ] || { echo "the runner in REAPER is not version 4" >&2; exit 1; }
runner_id=$(tr -d '[:space:]' < "$root/runner.id")

run_lua() {
  rm -f "$root/last_status.txt"
  cp "$1" "$root/inbox.lua"
  chmod 0600 "$root/inbox.lua"
  curl -sS -m 8 "http://127.0.0.1:$port/_/$runner_id" >/dev/null 2>&1 || true
  tries=0
  while [ ! -f "$root/last_status.txt" ]; do
    tries=$((tries + 1))
    [ "$tries" -lt 200 ] || { echo "runner status timed out" >&2; exit 1; }
    sleep 0.1
  done
  status=$(tr -d '\r\n' < "$root/last_status.txt")
  [ "$status" = ok ] || { echo "$1: $status" >&2; exit 1; }
}

inspect() {
  run_lua "$scripts/inspect_project.lua"
  cp "$root/state.json" "$work/$1.json"
}

render() {
  python3 "$helper" render "$work" "$1"
  run_lua "$work/render.lua"
}

mkdir -p "$work"
chmod 0750 "$work"
python3 "$helper" project "$work"
"$switcher" open "$work/group.RPP" "$previous"
opened=true

# Rendering first, so that nothing it changes comes between the apply and undo.
render before
inspect before
python3 "$helper" plan "$work" "$root/plan.json"
rm -f "$root/apply_result.json"
run_lua "$scripts/apply_tidy_plan.lua"
cp "$root/apply_result.json" "$work/apply_result.json"
inspect grouped
curl -fsS -m 8 "http://127.0.0.1:$port/_/40029" >/dev/null
sleep 0.3
inspect undone
curl -fsS -m 8 "http://127.0.0.1:$port/_/40030" >/dev/null
sleep 0.3
render grouped
python3 "$helper" check "$work"

"$switcher" restore "$work/group.RPP" "$previous"
opened=false
echo "live group smoke passed: one new group, the same render, one undo, original project restored"
