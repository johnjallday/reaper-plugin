# REAPER track names and order: live findings

Observed 2026-12-23 on REAPER 7.86/macOS-arm64 with one approved run of
`./run-live-probe.sh`. The probe used the installed runner's ordinary script
path as it was, worked in a project tab of its own, and closed that tab. The
other open tab was an empty project; its change count, dirty flag, track count
and undo label were the same before and after. Full output:
`observed-result.json`. `fixtures/messy-tracks.RPP` is the sample the probe
saved, with its one audio path made relative by hand.

## Settled

### Moves keep every track in its group

- `ReorderSelectedTracks(before, 0)` never changed a group when a track or a
  whole group moved to just before a track that is already its sibling. REAPER
  moves the group's closing depth to whichever track is last afterwards.
- 80 rounds of random orders (454 moves) on nested groups, a track that closes
  two groups at once, and a group that ends the project: no track in a wrong
  place, no track with another parent.
- Selecting only the group's own track moves everything in it. Selecting the
  whole block gives the same result.
- The order is therefore built front to back, moving each track or group to
  before the sibling that holds its place. Nothing is ever dropped at the open
  end of a group, which is the case that was not tested.

### One undo step

- Two renames, one color and the moves in one undo block left one undo entry.
  One undo restored names, colors, order, groups and selection exactly.

### Selection

- Moving needs the tracks selected. Reading the selection first and setting it
  again afterwards restored it, and it was still right after the undo.

### Names

- `GetTrackName` shows an unnamed track as `Track <number>`. A name equal to
  that is treated as no name. The raw name comes only from
  `GetSetMediaTrackInfo_String`, which can also write, so the read-only
  inspector does not use it.

### What is on a track

- `TrackFX_GetInstrument` gives the instrument's index, or -1.
  `TrackFX_GetFXName` gave `VSTi: ReaSynth (Cockos)`.
- `GetMediaSourceFileName` gives the full path, `kick_in.wav` for a plain item
  and also for a reversed one, whose source is a `SECTION` with a parent. A
  MIDI item gives an empty string. Only the last part of the path is kept.
- Reading left the project's change count alone (2 before, 2 after).
- 300 tracks, 100 of them with 20 items, at most 8 items read per track: 8 ms.

### Speed

- Reversing 300 tracks took 299 moves: 0.26 s inside `PreventUIRefresh`, 0.84 s
  without it. The runner's limit is 8 s.

## Consequences

- The installed runner's two audited modes refuse every call named above, so
  names and order need runner version 3. The person updates the runner from Live
  setup; nothing here installs it.
- Not covered: a project whose last group is never closed, and REAPER versions
  before 7.86. The applier checks order and groups after moving and reports a
  mismatch as a failure.
