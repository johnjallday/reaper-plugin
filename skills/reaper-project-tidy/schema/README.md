# REAPER Project Tidy v3 JSON contracts

These three closed JSON Schemas freeze the exchange between the canonical Lua
primitives, the plugin service, workspace artifacts, and the proposal surface:

- `inspected-state-v3.json` — read-only `state.json`
- `edit-plan-v3.json` — reviewed `plan.json`
- `apply-result-v3.json` — per-item `apply_result.json`

`internal/reaper/tidy.go` is the executable validator. It additionally enforces
cross-field rules JSON Schema cannot conveniently express: contiguous zero-based
presentation indexes, unique track GUIDs and typed marker IDs, unique stable
item IDs and mutation targets, region end after start, rename non-no-ops, exact
per-verb target/payload shapes, a track order that keeps every group, result
counts that do not decrease, and exact result-to-plan row binding. All decoders
reject duplicate keys, unknown fields, trailing documents, oversized input,
unsupported schema versions, and malformed items before returning any value for
execution.

Version 1 had no track names, places, audio file names or instruments, and
version 2 no groups. A plan saved with either is never applied; the panel shows
it as out of date.

## Identity and positions

- Track identity is the opaque braced `guid`; `index` is presentation only.
- A track with no name of its own has an empty `name`. REAPER shows it as
  "Track 3", which is its place and not a name.
- `files` are base names, never paths.
- Marker identity is `(is_region, id)`; `enumeration_index` is presentation
  only. REAPER permits a marker and region to share one numeric ID.
- Marker and region positions are seconds serialized with enough precision for
  a binary64 round trip. `delete_marker` uses exact snapshot positions. There
  is deliberately no 1 ms dedupe tolerance.
- An empty snapshot name is valid and therefore required fields are
  distinguished from omitted fields.

## Mutation language

v3 contains exactly five verbs:

1. `tidy_track`: one track's name, color and place, or any of them
2. `rename_marker`
3. `rename_region`
4. `delete_marker`
5. `group_tracks`: puts single tracks in one group. With an empty target the
   group is new, and its name and color are in the payload; otherwise the target
   is the group that is there.

`move: true` marks a track whose place changes. The places themselves are in
`track_order`: the whole track list as it was inspected with its folder depths,
the list as it should be, the ticked tracks the order was worked out from, and
in `groups` the `group_tracks` items that are carried out. A new group stands in
the proposed list as its item ID. The applier moves nothing unless the open
project still has exactly the inspected list, and refuses an order that would
put a track in another group than those items say. `order` in the result says
what became of it. An item that is not in `groups` is reported skipped.

`sound_changes` in the inspected state says what on a group's own track changes
the sound of the tracks in it. A track joins or leaves a group only when the
list is empty; the applier reads it again before it moves anything.

The contract cannot express item movement, FX, sends, gain, pan, tempo, or
render changes, or a group that goes into another. `delete_marker` must name a
different surviving marker ID; the applier is responsible for proving both
current markers are exact duplicates before deletion.

## Result finalization

The mutation runner owns one undo block for the whole accepted plan. It must
sample `project_change_count_after` and atomically finalize the result only
after `Undo_EndBlock`; the live spike proved that state-change counts do not
settle authoritatively from inside the block.

See `examples/` for complete documents, `scripts/spikes/reaper-project-tidy/`
for the live REAPER evidence that settled version 1,
`scripts/spikes/reaper-track-order/` for how REAPER names and moves tracks, and
`scripts/spikes/reaper-track-group/` for what a group does to the sound.
