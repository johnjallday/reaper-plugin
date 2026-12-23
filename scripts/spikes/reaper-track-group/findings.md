# REAPER track groups: live findings

Observed 2026-12-23 on REAPER 7.86/macOS-arm64 with one approved run of
`./run-live-probe.sh`: 64 cases, 185 renders, no errors. The probe used the
installed runner's ordinary script path as it was, worked in a project tab of
its own, and closed that tab. The other open tab was an empty project; its
change count, dirty flag, track count and undo label were the same before and
after. Full output: `observed-result.json`.

Each case renders a quarter second of noise in 64-bit float before and after a
change, and compares the two sample by sample. The noise peaks at 0.4 of full
scale. Two renders of one unchanged project are identical.

## Settled

### What "the same render" means

- A change that leaves the sound alone moved no sample by more than 2.3e-16 of
  full scale, 313 dB below it. That is the last bit of a 64-bit number: a group
  adds the same tracks in another order, and `(a + b) + c` can round differently
  from `a + (b + c)`.
- The smallest real change seen was 0.029 of full scale. **The same render is
  therefore a largest difference of at most 1e-12**, which is far above rounding
  and far below anything a 24-bit file can hold (6e-8).

### Loose tracks into a new empty group: the same

- Tracks beside each other, apart, around other groups, and at the end of the
  project. Also what a moved track carries with it: its own fader, pan, phase,
  effect, send and envelope.
- **Except under a project-wide pan law.** A new track follows the project's pan
  law, and a law of -3 or -6 dB lowers a centered track, so every track in the
  new group went down once more. A group with its own law of 0 dB
  (`D_PANLAW` 1) left the render the same under every law tried.
- **Except more than two channels into a wider master.** Through a two-channel
  group a four-channel track lost channels 3 and 4 when the master has four.
  With the group's channel count set to the master's the render was identical.
- **Except solo defeat.** While another track is soloed, a track with solo
  defeat plays when loose and is silent inside a group.

### Into, and out of, an existing group

| On the group's own track | Render | Read from |
| --- | --- | --- |
| nothing | same | |
| its own audio items | same | |
| a playback offset | same | |
| pan mode classic, balance, stereo or dual, all centered | same | `I_PANMODE` |
| own pan law 0 dB, or -3 dB compensated | same | `D_PANLAW` 1, 1.414 |
| a receive from another track, or from the track that moves | same | |
| four channels, two-channel track and master | same | `I_NCHAN` |
| an effect that is on | changed | `TrackFX_GetCount` |
| an effect bypassed, offline, or all effects off | same | `TrackFX_GetCount` |
| fader, pan, width, dual pan | changed | `D_VOL`, `D_PAN`, `D_WIDTH`, `D_DUALPANL`, `D_DUALPANR` |
| width, in balance mode | changed | `D_WIDTH` |
| mute, phase, solo, solo defeat | changed | `B_MUTE`, `B_PHASE`, `I_SOLO`, `B_SOLO_DEFEAT` |
| own pan law -3 dB | changed | `D_PANLAW` 0.707 |
| master send off, on other channels, or one channel only | changed | `B_MAINSEND`, `C_MAINSEND_OFFS`, `C_MAINSEND_NCH` |
| a send | changed | `GetTrackNumSends(track, 0)` |
| a volume envelope at -6 dB | changed | `CountTrackEnvelopes` |
| a volume envelope at 0 dB | same | `CountTrackEnvelopes` |
| follows a VCA leader at -6 dB | changed | `VOLUME_VCA_FOLLOW` only |
| hardware output, input effect | same, but a render cannot show either | |

- The project's pan law counts for every group that follows it (`D_PANLAW` -1),
  including the plain ones. `get_config_var_string("panlaw")` reads it for the
  project in front, and `panmode` and `panlawflags` with it.
- A VCA follower shows a fader of 0 dB everywhere (`D_VOL`,
  `GetTrackUIVolPan`). Only its group membership tells.
- A neutral group inside another neutral group: identical.
- Reading all of this from 300 tracks took 2 ms and left the change count alone.

### Making and closing the group

- Inserting an empty track, moving the others behind it and setting depths +1
  and -1 gave the same result as `ReorderSelectedTracks(before, 1)`, in all four
  layouts. Setting the depths needs no guess about REAPER's rules.
- `InsertTrackAtIndex(index, false)` gave a track with no effects, sends or
  envelopes, at 0 dB, centered, two channels, no color.
- Moving a track to just before a track inside another group puts it in that
  group, and REAPER closes the group it left on whichever track is last.
- **A group whose only track leaves is not a group any more.** Its depth becomes
  0 and it stays as an empty track, so nothing after it falls into it. Inside
  another group it keeps closing that one.

### One undo step

- A rename, two colors, a new group, a move between groups and a move of the new
  group, in one undo block: one Undo removed the new track and restored names,
  colors, order, groups and selection exactly, and the render was identical.
- Moving the new group leaves it selected. It has to be deselected too when the
  selection is put back.

## Rules taken from this

A group's own track is **neutral** only when all of these hold; anything else is
"would change the sound", also where the render was the same but one press in
REAPER would change that:

- fader 0 dB, pan center, width 100 %, dual pan fully left and right;
- not muted, phase not inverted, not soloed, no solo defeat;
- master send on, from channel 1, all channels;
- no effect, on or off, no input effect, no envelope, no send, no hardware
  output, not following a VCA leader;
- pan law 0 dB (its own, or else the project's), or -3 dB compensated in balance
  mode with the hybrid taper, which is how it was tried.

A track may join or leave through a neutral group unless it has solo defeat, or
sends more channels than two where the group and the master differ in width.
While any track is soloed no group is proposed: only one solo mode was tried.

A new group gets a pan law of 0 dB of its own and as many channels as the master.

## Not covered

- A project that ends inside an open group. It gets no group row.
- Pan law tapers other than the one new projects use, except at 0 dB on the
  project here. A group in such a project is left alone.
- Masters wider than four channels, solo in place, and REAPER before 7.86.
- Hearing: hardware outputs and input effects do not show in a render.
