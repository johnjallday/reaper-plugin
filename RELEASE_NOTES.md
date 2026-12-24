# Release notes

## 0.22.0 — The type of project is suggested from the song's stage

- "What type of project is this?" now marks one type as **Suggested** when you have
  given the song a stage in its Base, with a line that says why: "Mixing is suggested
  because this song's stage in the Base is Mixing."
- Your own type with the stage's name comes first, such as a type called Mastering for
  a song at Mastering. Otherwise it is the standard Mixing type at Mixing and
  Mastering, and the standard Production type at Idea, Writing, Recording and Editing,
  under the names you gave them. A standard type that you removed is not suggested.
- **You still choose.** One press keeps a type, the suggested one or another, and until
  then nothing is chosen. Once a type is chosen, a later stage changes nothing and asks
  nothing. With no stage the question is as it was.
- Ori tells the plugin the stage and nothing else of the song's record: no name, note,
  date or status, and no other song's stage. It is used for this suggestion only. It is
  not kept, not part of a proposal, and not given to the assistant or its model.
- **Needs an Ori with the host feature `project_stage_v1`.** An older Ori refuses this
  version before it replaces anything and keeps the one it has.
- No new operation or permission. The runner stays at version 4; the rules file, the
  Surface protocol, saved proposals (schema 5), the REAPER Studio blueprint **v2** and
  the Reaper Song blueprint **v12** are unchanged.
- The macOS arm64 service reports `0.22.0`: 10,066,194 bytes, SHA-256
  `a4fb5c47b6428c878cecc03549f29c6f4bfba084dd05f57b03d2f9d560090548`.

## 0.21.0 — The assistant guesses what no word places

- **New: names from your session reach the assistant's model.** Until now "Tidy up
  project" answered the REAPER Assistant with counts only. From this version the
  survey shows it the tracks that no word of your rules places: the name, the
  instrument and up to four audio file names of each, with the names of your kinds.
  It sees no folder path, color, marker or other track. One survey shows at most 60
  tracks. The proposal says each time what was shown, and so does every row that was.
- The assistant answers once with a kind for each track, and a name for one that has
  none of its own. Tidy checks every answer and leaves out the ones that do not
  pass. The rest are rows marked **Assistant's guess**.
- **A guess starts unticked, and unticked it changes nothing**: not its track, not
  another one, and no group. Tick it, and it is applied like any row, in the same
  single undo. A track that you named keeps its name.
- Another kind under **Change** makes a guess your own change, and a name that you type
  or a place that you move it to ticks it. **Save as a rule** keeps its kind for a word
  that you see first; the track is then placed by the word, and the next song needs no
  guess for it.
- Without an answer the proposal is whole, and says that none came. An Apply that you
  pressed before the guesses arrived carries out the rows as they were then.
- A proposal that 0.20.0 left open can still be reviewed, changed and applied.
- One new operation of the assistant's, `tidy.guess`, holds the answer. It can tick,
  change and apply nothing. No new host feature or permission. The runner stays at
  version 4; the rules file, the Surface protocol, the REAPER Studio blueprint **v2**
  and the Reaper Song blueprint **v12** are unchanged. Saved proposals are schema 5.
- The macOS arm64 service reports `0.21.0`: 10,065,938 bytes, SHA-256
  `a350ff9a0e11657b85daf117a9e06a68efec5a482bc2324a53a47b62c39cf5e9`.

## 0.20.0 — Change the proposal, and keep the change as a rule

- In "Tidy up project" every track's row has **Change**: give the track another
  kind, type another new name, or move it up or down among the tracks beside it.
  On any row of a kind you can change that kind's color. The proposal follows at
  once, with the color, the place and the group of every other row, and your ticks
  stay. A track that no word places can be given a kind this way.
- A changed row says so and has a way back. Changes belong to the open proposal:
  they are there when you open the pop-up again, and the next survey starts
  without them. A change never moves a track where the sound would change.
- **Save as a rule** keeps a kind for a word, or a color, for the whole studio. You
  see the word first and can change it. It is saved only when it really puts that
  track under that kind; otherwise Tidy says which word would. The rule shows on
  the page of session rules as yours, and the proposal stays open under it. Names
  and places do not become rules.
- A longer word now wins over the shorter ones inside it also when one of those is
  a word of buses and effects. With the standard's own words nothing is placed
  differently.
- Apply carries out the rows as they stood when you pressed it. If you changed the
  proposal after the press, it applies nothing and says so.
- A proposal that 0.19.0 left open can still be reviewed and applied. Changing its
  rows needs a fresh survey.
- No new host feature or permission. The assistant can neither change a proposal
  nor save a rule, and still gets counts only. The runner stays at version 4; the
  rules file, the Surface protocol, the REAPER Studio blueprint **v2** and the
  Reaper Song blueprint **v12** are unchanged. Saved proposals are schema 4.
- The macOS arm64 service reports `0.20.0`: 9,982,018 bytes, SHA-256
  `16215e726dfb0019ad9721518de813cc54c9b3766314bc99380441b167ed02e6`.

## 0.19.0 — Session rules from REAPER Studio

- REAPER Studio's page has a **Session rules** button. It opens the page that
  "Edit rules" opens on a song, with no song open and REAPER closed. A Studio
  you already have shows it once the plugin is updated; there is nothing to set
  up and nothing is written into the Studio.
- They are the same rules. What you save in the Studio is on every song, and a
  proposal goes out of date only when a rule it follows changed. If a song and
  the Studio are open together, the second save is refused and offers a reload.
- In the Studio the page asks for no type of project, and its preview shows
  sample tracks. Closing it with changes that are not saved drops them.
- **It needs an Ori with `resource_catalog_surface_v1`**, one new host feature.
  An older Ori refuses this version before it changes anything and keeps 0.18.0.
- On both pages the preview now names a type as you type its name. Otherwise a
  song's page, "Tidy up project" and live control work as before. The runner
  stays at version 4; the rules file, the Surface protocol, the REAPER Studio
  blueprint **v2** and the Reaper Song blueprint **v12** are unchanged.
- The macOS arm64 service reports `0.19.0`: 9,830,786 bytes, SHA-256
  `e842b5258554962d4a65650e14a9d0ad40f6d6011eca531f451ed0bfe33dbd2f`.

## 0.18.0 — Your session rules, on a page

- "Edit rules" in "Tidy up project" opens a page with the rules Tidy follows:
  each kind of track with its color and the words that place a track, and, for
  each type of project, the order of the kinds, the letter case of names and the
  groups that arrive ticked. You can add, rename and remove kinds and types. A
  preview follows every change, and nothing is kept until Save rules.
- The rules are kept once and followed on every song. **A song's
  `conventions.md` is no longer read**, created or changed. If you edited one, set
  the same colors and words once on the page; the file stays where it is.
- Tidy asks once for the type of each project file: Production, Mixing, or a type
  of your own. The proposal shows the type and lets you change it.
- A proposal made before a change of the rules is shown as out of date and cannot
  be applied. Rules saved in another window are never overwritten: the page
  offers to reload. Rules that cannot be read are left as they are, and Tidy uses
  the standard and says so.
- "Survey project" starts again in workspaces where Ori took the ticket for a
  travel request and asked, behind the pop-up, about hiring a travel agent.
- The assistant still gets counts only: no rule, track, file or instrument name.
- An open proposal from 0.17.0 asks for a fresh survey. The runner stays at
  version 4, and there is no new host feature. The Surface protocol and the
  Reaper Song blueprint **v12** are unchanged, so a new song still gets a
  `conventions.md`, which Tidy does not read.
- The macOS arm64 service reports `0.18.0`: 9,814,274 bytes, SHA-256
  `d5f7f67794eecf9fdc939020162a7d90dfbc2e11e9453a2a720d957e5eb29dd6`.

## 0.17.0 — Tidy puts tracks in groups

- "Tidy up project" offers one group row for each of drums, bass, guitars, keys
  and vocals: a new, empty group for two or more loose tracks, or the group that
  is there for tracks outside it. Group rows start unticked, and with all of them
  unticked an apply does what it did in 0.16.0. Names, colors, places and groups
  are still one undo step.
- A track is left alone, with the reason in its row, when joining or leaving a
  group would change the sound: a group with an effect, its fader away from 0 dB,
  a mute, a send, an envelope and so on. Tidy looks again before it applies, and
  skips a group that changed since the survey. It deletes no track or group.
- **Tidy needs version 4 of the Ori runner.** After the upgrade, update the
  runner from live-control setup. Until then a survey says so and makes no
  proposal.
- Tidy's plans, proposals and reports are schema 3. An open proposal from 0.16.0
  asks for a fresh survey; older reports still show. The assistant still gets
  counts, never track, file, instrument or effect names.
- No new host feature or permission. The Surface protocol, the Reaper Song
  blueprint **v12** and its default conventions are unchanged.
- The macOS arm64 service reports `0.17.0`: 9,644,386 bytes, SHA-256
  `a0a88c5f96206c3332e5fa23e81671e0cb194ad0de9fc2e37f87cf76208aff2f`.

## 0.16.0 — Tidy names and orders tracks

- "Tidy up project" proposes track names and order as well as colors. The panel
  lists every track in one row with its color, name and place, before and
  after. Unticked tracks, and tracks that no word places, stay as they are.
  Apply is still one undo step in REAPER.
- Only a track with no name, or with a name a program gave it ("Audio 3"), gets
  a new one, from its audio file or else its instrument. No track changes group.
  A project whose last group is not closed keeps its order.
- **Tidy needs version 3 of the Ori runner.** After the upgrade, update the
  runner from live-control setup. Until then a survey says so and makes no
  proposal.
- Tidy's plans, proposals and reports are schema 2. An open proposal from 0.15.0
  asks for a fresh survey; older reports still show. `tidy.apply_selection`
  takes `selected_rows` and `selected_count`, `tidy.proposal.read` takes an
  `offset`, and the assistant gets counts, never track or file names.
- No new host feature or permission. The Surface protocol, the Reaper Song
  blueprint **v12** and its default conventions are unchanged.
- The macOS arm64 service reports `0.16.0`: 9,577,298 bytes, SHA-256
  `5c6fc626b71656e029bf14a3e3c383ef56549949b626e934be0a72cc3f44a9d8`.

## 0.15.0 — REAPER Assistant setup and Studio guidance

- Studio blueprint v2 separates setup suggestions from catalog answers. Cite
  current approved observations, not prior results or guesses about settings.
  Compatible Ori hosts can share the assistant; no change to team IDs, Song
  blueprint v12, host requirements, service operations or permissions.
- The macOS arm64 service reports `0.15.0`: 9,493,538 bytes, SHA-256
  `1f0b5c67c196552cd9c1edf62faf5a367824f0a9cfc295a3a304d4b1dddae02c`.

## 0.14.2 — A waveform icon for REAPER

- The source package includes a waveform icon for plugin reviews and the
  installed list. Older hosts ignore it. No change to permissions, required
  host features, protocol, blueprints or setup.
- The macOS arm64 service reports `0.14.2`: 9,493,538 bytes, SHA-256
  `7c00e14de41e12b9685cb213d69f8745d34fe0fa7350a4f02785579f1219e7a4`.

## 0.14.1 — Music Production Base

- The setup's staffing step says "Music Production Base roles are staffed
  separately by Music Project Management", where it said Music Production Home.
  The `reaper_setup` quest keeps schema 1, version **4**, its four steps, their
  ids, kinds and titles: Ori keeps a setup's progress by quest id and version and
  reads the steps' words from the installed plugin, so a setup already in
  progress continues and shows the new words.
- The `reaper-sheet-fill` and `reaper-studio-catalog` skills, the skills index
  and the `sheet.fill` tool description say Base where they said Home; what each
  skill tells an assistant to do is unchanged.
- No new operation, schema, surface or host feature: the eight required host
  features, the protocol range, `reaper-song` **v12** (`reaper-song-team` v1)
  and `reaper-studio` v1 are unchanged, and both blueprints are byte-identical
  to 0.14.0. Music Project Management `0.12.0` (Music Production Base) and
  earlier releases both attach as before.
- The release binary is built with Go **1.26.12** instead of 1.26.11:
  `govulncheck` on the 1.26.11 binary reports five Go standard-library
  advisories, all fixed in 1.26.12: GO-2026-7052, GO-2026-7051 and
  GO-2026-7049 (`net/http`), GO-2026-7039 (`mime/multipart`) and GO-2026-7037
  (media type parsing in `net/http` and `mime/multipart`). The Go source is
  unchanged. The pin lives in `go.mod`, in `scripts/build-local-artifact.sh`
  and in the README.
- The darwin/arm64 artifact is 9,493,538 bytes with SHA-256
  `96c8a9e2b89df058071f6af94091c8dc952627a5ad61099edcd3967404be035a`.

## 0.14.0 — Filling a Home's sheet

- New read-only service operation **`sheet.fill`** (`long`, 262,144 bytes, no
  scopes, closed schemas) fills the columns of a Music Production Home's sheet
  from the REAPER projects Ori names: tempo, whether it varies, length, track
  count and, only when a column that holds them is asked for, track names and
  markers. Ori calls it itself; it is not offered to agents. The files, the
  reader, its bounds and what counts as too large, unreadable or failed are those
  of `project.facts.read`; what changes is that the call names columns and the
  answer is cells. A tempo the project does not give is left out, and a requested
  list is always there, even empty.
- The manifest's top-level **`sheet_fill`** names the operation, the format
  (`reaper`), the Home whose sheet it fills, the six columns and the skill a run
  is given. It replaces **`project_facts`** and the operation
  **`project.facts.read`**, which are removed.
- New skill **`reaper-sheet-fill`** on the REAPER Assistant's role: run every row
  once with the one tool Ori gives it, try a failed row by itself at most twice,
  leave what trying again cannot help, and stop. It asks for no file, name or path
  and writes no value.
- Required host features stay at eight: **`home_sheet_v1`** replaces
  `project_facts_v1`. This release needs the first Ori release that advertises
  it; an Ori without it refuses this version whole and keeps the release it has.
- Reaper Song blueprint **v12** lists the new skill on the role and changes
  nothing else. `reaper-song-team` stays **v1**, which Music Project Management
  allowlists. The role's skills are part of the team a Home reviewed, so each
  existing Home is asked once to review the updated assistant. `reaper-studio` v1,
  the `reaper_setup` quest (schema 1, version **4**) and the protocol are
  unchanged.
- Plugin/service version: **0.14.0**; protocol **1**; quest version **4**;
  macOS arm64 only. Deterministic release artifact: **9,476,786 bytes**;
  SHA-256 `145f13282667d2aac2c16221c3c3f51dc367e5a91f99b54c2827fee84e9f84b2`.
- Works with Music Project Management **v0.1.0** or newer for songs, as before;
  REAPER Studio needs **v0.4.0** or newer, and filling a sheet **v0.7.0** or
  newer. Ori raises its reviewed floor separately, once this release exists.

## 0.13.0 — Recent projects for a Music Home

- New private, read-only service operation **`project.recents.read`** (`fast`,
  4,096 bytes, no scopes, closed schemas). Ori calls it itself after a Home's
  owner chose **Refresh from REAPER**, to order the Home's own projects the way
  REAPER last listed them. Nothing else in the manifests, blueprints, surfaces or
  skills names it: it is not offered to agents and is in no portable MCP
  configuration. `profile.read` consent does not cover it.
- No path crosses the wire. Ori sends a fresh nonce and 1 to 256 distinct
  HMAC-SHA256 keys of exact paths it already knows; the answer is `complete` and
  the indices of the keys found, newest recorded position first. `complete: true`
  with no indices means that no compared location is in the list, not that there
  are no recent projects. A list that cannot be read whole and unambiguously is
  `complete: false` with no indices. Invalid calls, and calls that carry any
  workspace, project, data folder or scope, get one fixed text.
- The list is read from the one fixed `reaper.ini` of the installation the profile
  read reports, through real folders and no links; more than one existing
  configuration, or a file that changes during the read, is not an answer. No
  project the list names is opened, looked up or probed, Web Remote is not used,
  and nothing is written or logged.
- The meaning of the list was observed on **REAPER 7.83** only, by hand, in
  throwaway macOS accounts: entries are `recent01` to `numrecent`, the highest
  number is the newest, and slots above the count are leftovers that are never
  compared. The list changed on disk while REAPER ran, with no delay promised.
  Lists of ten or more projects, opening from Finder, and other versions were not
  observed.
- Reaper Song blueprint **v11** offers a new group the name **Music Production**
  (Music Production Home through v10). Nothing else in the template changes;
  existing groups keep their name and place. `reaper-song-team` v1,
  `reaper-studio` v1, the `reaper_setup` quest (schema 1, version **4**), the
  protocol and the eight required host features are unchanged.
- Plugin/service version: **0.13.0**; protocol **1**; quest version **4**;
  macOS arm64 only. Deterministic release artifact: **9,476,562 bytes**;
  SHA-256 `082c52ab953dac9dea77afa0e70911b35b6918dcc1e850e12c9733973ba723f6`.
- Works with Music Project Management **v0.1.0** or newer for songs, as before;
  REAPER Studio needs **v0.4.0** or newer. Ori raises its reviewed floor
  separately, once this release exists.

## 0.12.1 — Ask Ori retired

- Live Control no longer shows an Ask Ori entry. Ori retired its Ask Ori
  persona (Help answers product questions, the Personal Assistant handles
  cross-workspace work, and each workspace's own manager handles that
  workspace's work); its host refuses the Workspace Surface `ask_ori` intent
  (`intent_retired`) and no longer advertises `features.ask_ori`, so the entry
  did nothing. The Ask Ori composer, its footer button and the suggested
  question chips that only filled it are removed. Nothing replaces them: chat
  about the project stays in the containing Ori workspace.
- Manifest: both surfaces (`live-control` and `project-tidy`) drop the
  optional **`host_intents.ask_ori`** declaration. Ori's schema still accepts
  and ignores that key, so older releases keep mounting. Both vendored
  Workspace Surface SDK copies drop `askOri()`, as Ori's host SDK did.
- The `protocol/workspace-surface-v1/` fixtures mirror Ori: neither
  contribution declares `host_intents.ask_ori`, and the bridge transcript
  advertises `features.ask_ori: false` and sends no `ori.surface.host.ask_ori`
  request. The protocol stays **1**.
- Every other control, operation, confirmation, setup and close path is
  unchanged. No new operation, manifest key or host feature: manifest schema
  **1**, `reaper-song` **v10** (`reaper-song-team` v1), `reaper-studio` v1,
  the `reaper_setup` quest (schema 1, version **4**) and the eight required
  host features of 0.12.0. No workspace, project or Home is migrated. Ori
  raises its reviewed floor to 0.12.1 separately, once this release exists.
- Plugin/service version: **0.12.1**; protocol **1**; quest version **4**;
  macOS arm64 only. Deterministic release artifact: **9,459,650 bytes**;
  SHA-256 `5be4328ab818f4dfeba9cc8187d147dfaa0628c37bbf48221f39555b0dbd6877`.
- Works with Music Project Management **v0.1.0** or newer for songs, as before;
  REAPER Studio needs **v0.4.0** or newer.

## 0.12.0 — Project facts for Ori

- New read-only service operation **`project.facts.read`** (`long`, 256 KiB,
  no scopes, closed schemas), named in the new top-level manifest key
  **`project_facts`** (`service_id` `reaper-service`, `formats` `["reaper"]`).
  Ori stops parsing project files itself and asks the plugin instead: it still
  decides which folders are songs, which files to read and whether names may
  be read, and checks and saves what comes back. For the same file the
  plugin answers exactly what Ori's own reader answered; Ori checks that with a
  parity test before removing its reader.
- One call reads up to eight files named by absolute path and listed size. Each
  gets exactly one answer: `read` with `tempo_bpm`, `tempo_varies`,
  `length_seconds` and `track_count`, plus, only when names were approved,
  `tracks`, `tracks_left_out`, `markers` (regions with `end`) and
  `markers_left_out`, each list capped at 128 entries and 12,288 bytes of
  escaped name text; or `too_large`, `unreadable` or `failed` with nothing
  else. Eight files at every cap fit the declared output.
- The reader is a pure function over the file's bytes with a fixed 64-deep
  block stack and one line at a time (at most 256 KiB); nothing it holds grows
  with the file except the capped name lists. Names are cleaned of invalid
  UTF-8, control and direction-changing characters, cut to 80 characters, and
  dropped when shaped like a file path (`Vox L/R` and `AC/DC` stay names).
- Opening is narrow: the named path with `O_NOFOLLOW` and `O_NONBLOCK`, a
  regular file whose size is the listed one, and nothing else (no audio, no
  referenced file, no sibling). It needs no running REAPER, never touches Web
  Remote, writes nothing and logs no path or name. It is called by Ori, not
  offered to agents.
- New required host feature **`project_facts_v1`** (8 of the 8 allowed). An Ori
  without it refuses 0.12.0 whole and keeps the release it has. `reaper-song`
  (v10, `reaper-song-team` v1), `reaper-studio` (v1), the `reaper_setup` quest
  (v4), the surfaces and protocol **1** are unchanged.
- The release binary is built with Go **1.26.11** instead of 1.26.10:
  `govulncheck` on the 1.26.10 binary, including the published 0.11.0 bytes,
  reports the Go standard-library advisory GO-2026-6859 (`net/http`, an HTTP/1
  server crash from a `MaxBytesReader` header race), fixed in 1.26.11. CI and
  the release workflow run that scan after packaging. The pin lives in
  `go.mod`, in `scripts/build-local-artifact.sh` and in the README.
- Plugin/service version: **0.12.0**; protocol **1**; quest version **4**;
  macOS arm64 only. Deterministic release artifact: **9,459,650 bytes**; SHA-256
  `29d2f5320f890a3067f674421d3239ce1debf4a0a46bd3baa379de1587c4c478`.
- Works with Music Project Management **v0.1.0** or newer for songs, as before;
  REAPER Studio needs **v0.4.0** or newer.

## 0.11.0 — REAPER Studio resource catalog

- New blueprint **`reaper-studio`** v1 with team **`reaper-studio-team`** v1
  (`workspace_kind: "resource"`): a resource workspace a Music Production Home
  attaches beside its songs. It declares one role, the REAPER Studio Assistant
  (orchestrator, skill `reaper-studio-catalog`), a group requirement that only
  attaches to an existing Home (`existing_only`, no default Home name), and a
  skeleton with a README and no project file. It declares no project entry,
  inputs, starter tasks, quest, runtime requirements, wizard or standalone
  composition. `reaper-song` (v10, `reaper-song-team` v1) is byte-identical.
- New top-level **`resource_catalog`** declaration `reaper-studio` (schema 1,
  version 1): categories **Templates** (project and track templates; the Home
  profile's templates row), **Scripts** (facts Language, Registered in REAPER,
  Package) and **Audio Plugins** (kinds Effect and Instrument; facts Format and
  Vendor). Templates and Scripts declare **`owner_folders`**, so the owner can
  add folders of their own to them. The words are inert; Ori renders the owner
  view from them.
- Two read-only, machine-level service operations with closed schemas:
  **`studio.sources.read`** (`fast`, 32 KiB) reports the installation (a stable
  `inst_…` id from the resource folder's canonical path and file identity,
  label, `per_user` or `portable` layout, version) and the five fixed sources
  `project_templates`, `track_templates`, `reaper_scripts`, `ori_scripts`
  (file) and `audio_plugins` (live) with their state now: `ready`, `absent`,
  `denied`, `unsupported`, `app_closed`, `reader_missing`, `reader_outdated`
  or `web_remote_off`. **`studio.inventory.read`** (`normal`, 256 KiB) lists one
  source page by page with opaque `after:` cursors, at most `limit` (1–256)
  entries and never more than the declared bytes, with per-page coverage counts
  (`symlink`, `hidden`, `unreadable`, `unsupported_name`, `too_large`,
  `depth_limit`, `external_registration`) that Ori sums.
- **Owner-added folders** (contract §4.5, amended 2026-10-21 before release):
  `studio.sources.read` takes `folders: [{id, category, path}]` (0–8; the
  canonical path Ori checked; `id` = `folder_` + 16 hex of
  SHA-256(category ‖ 0 ‖ path)) and answers every folder once, as sent, as a
  `file` source labelled with the folder's name at its `~` location, in state
  `ready`, `absent`, `denied` or `unsupported` (a linked folder, a category
  without owner folders, a path that is not canonical, or an id that is not
  the digest of its category and path) from a presence look that creates and
  follows nothing. A `folder_` page of `studio.inventory.read` carries
  `folder: {category, path}` and is read exactly like the fixed file sources
  of that category (walker, bounds, cursors, skips; `.rpp` and
  `.rtracktemplate` in templates, `.lua`, `.eel` and `.py` in scripts; script
  language, registration by absolute `reaper-kb.ini` row and header
  description, no package), with ids relative to the folder. A page whose
  folder is missing, is not the one its id names, or sits beside a fixed
  source id is `unsupported`. A folder that was not sent is never answered,
  and the plugin's own ids never start with `folder_`. A registration row that
  points into an owner folder is still counted as `external_registration` on
  the Scripts source's first page, which is not told the owner's folders.
- Reading looks, it does not touch: folders are opened one real directory at a
  time, no link is followed, nothing is created or opened for writing, no
  script runs, no template is applied and no plugin is loaded. Script facts come
  only from inspected metadata: `reaper-kb.ini` `SCR` rows matched by script
  path (`Yes`/`No`, omitted when the file was not read), ReaPack remotes in
  `reapack.ini` for the package, and a tagged `@description`, Ori frontmatter
  or EEL `desc:` header line for the description. Anything else is left for Ori
  to show as Unknown.
- The plugin list is **live** (spike, recorded in
  `scripts/spikes/reaper-studio/findings.md`): REAPER's own `EnumInstalledFX`
  through a new canonical read-only inspector on the audited no-undo runner
  path, which left transport, selection, the open project, its change count,
  dirty state and undo history unchanged in the spike, while the ordinary runner
  path advanced the change count. Entries carry format and vendor when REAPER
  names them; ids are namespaced by format and never carry a folder. A closed
  REAPER reports `app_closed`.
- The runner gains **`EnumInstalledFX`** in its read-only allowlist (Go and
  Lua) and writes **`runner.version`** (`2`) beside `runner.id` on every run.
  A runner from an earlier release reports `reader_outdated` (and the audited
  path refuses the read with the same status) until live-control setup updates
  it; a recorded runner that does not answer reports `reader_missing`. The
  catalog itself installs, stages and registers nothing.
- New required host feature **`resource_workspaces_v1`** (7 of the 8 allowed),
  advertised by the first Ori release with REAPER Studio support. An Ori
  without it refuses 0.11.0 whole and keeps 0.10.1. REAPER Studio also needs
  Music Project Management **0.4.0**, which appends the attachment to the Home;
  with Music 0.3.0 the Home does not offer a Studio and songs keep working.
- New portable skill **`reaper-studio-catalog`**: lookups through Ori's
  `resource_catalog_search` and `resource_catalog_detail`, cited by
  `studio_url`, with the observation time kept, listed never meaning licensed,
  loaded, working or tested, nothing applied, run or installed, and annotations
  saved only by the owner.
- The release binary is built with Go **1.26.10** instead of 1.26.9:
  `govulncheck` on the 1.26.9 binary reports the Go standard-library advisory
  GO-2026-6809 (`crypto/x509`, distrust of compromised intermediate
  certificates), fixed in 1.26.10. CI and the tag-driven release workflow run
  that scan after packaging, so no release could be cut from 1.26.9. The pin
  lives in `go.mod`, in `scripts/build-local-artifact.sh` and in the README,
  held together by `TestReleaseBuildPinsTheModulePatchToolchain`.
- New dependency `golang.org/x/text` (NFC normalisation of ids and names).
  Plugin/service version: **0.11.0**; protocol **1**; quest version **4**;
  macOS arm64 only. Deterministic release artifact: **9,392,066 bytes**;
  SHA-256 `54207279a082f44f26aba7f2c49a21f494237410a0df386f0faec177a0e87ecf`.
- Works with Music Project Management **v0.1.0** or newer for songs, as before;
  REAPER Studio needs **v0.4.0** or newer.

## 0.10.1 — Go 1.26.9 toolchain

- The release binary is built with Go **1.26.9** instead of 1.25.13. The Go
  1.25 line is no longer supported, and `govulncheck` on the 1.25.13 binary
  reports twelve Go standard-library advisories published on 2026-10-08, all
  fixed in Go 1.26.9. CI and the tag-driven release workflow both run that scan
  after packaging, so no release could be cut from the old toolchain. The pin
  lives in `go.mod`, in `scripts/build-local-artifact.sh` and in the README,
  held together by `TestReleaseBuildPinsTheModulePatchToolchain`.
- Nothing else changes: no new operation, manifest key, host feature, blueprint
  version, quest version, protocol or skill. Reaper Song blueprint stays
  **v10**, the required host features are those of 0.10.0, and Ori's reviewed
  floor (plugin 0.9.0, blueprint 9) is unaffected. No workspace, project or
  Home is migrated.
- Plugin/service version: **0.10.1**; protocol **1**; macOS arm64 only.
  Deterministic release artifact: **9,139,986 bytes**; SHA-256
  `6b5de3d9ea5a02ffc30ef022933b2d558a5c1e9fcb57e82b59a57109ec8bb978`.
- Works with Music Project Management **v0.1.0** or newer, as 0.10.0 does.

## 0.10.0 — Studio facts for the Home profile

- New read-only service operation **`profile.read`**, named in the manifest as
  `home_profile_facts` (`reaper-service` / `profile.read`). A host that shows a
  Home profile (Ori's "Your studio" card on a Music Production Home) calls it
  to learn whether REAPER is installed, which version, and, only when it asks
  with `include_templates: true`, the names of the user's project and track
  templates.
- The answer is closed and bounded: `app`, `installed`, `version`,
  `templates_available`, `templates` (name, kind `project` or `track`, bare file
  name, modified time; at most 64) and `truncated`. It is machine-level: no
  workspace, project, grant or scope takes part, and the policy is `read_only`
  with the `fast` timeout class and a 32 KiB output limit. The service cuts the
  list to fit that limit itself (long names in scripts that take several bytes
  per character would otherwise overflow it), so a host never has to refuse an
  answer whole; its bounds are the manifest's, held together by a test.
- It reads only fixed locations: `REAPER.app` in `/Applications` or
  `~/Applications` for installation and version (the bundle's own metadata),
  and `ProjectTemplates/*.RPP` and `TrackTemplates/*.RTrackTemplate` directly
  inside the REAPER resource folder of that same installation
  (`~/Library/Application Support/REAPER`, or the folder beside the bundle when
  a `reaper.ini` there makes it portable). Every folder on the way is opened
  one element at a time and must be a real directory, and the one opened must
  be the one that was looked at, so no symbolic link is followed, not even one
  put in place during the read. No template is opened and no path is returned.
- `truncated` means the list is not everything: more than 64 templates, a name
  that cannot be shown as one plain visible line, a template that is a symbolic
  link, a subfolder (its templates are not listed), or a folder that could not
  be read. A folder that exists but cannot be read is never reported as empty.
- The plugin does not decide when templates are read. Ori calls the operation
  with `include_templates: true` only after the Home's owner agreed, on a setup
  card or in the Home's review dialog, and stores only the names.
- New required host feature **`home_profile_v1`**, which gates the
  `home_profile_facts` manifest key. An Ori version without it rejects 0.10.0
  rather than partially registering it and keeps using 0.9.0. Ori's reviewed
  floor stays plugin 0.9.0 and blueprint 9: on 0.9.0 a Home shows "Update the
  REAPER plugin to read templates" and otherwise works.
- Nothing else changes: Reaper Song blueprint **v10**, the single REAPER
  Assistant, team `reaper-song-team` version 1, quest version 4, surfaces,
  agent operations and every existing service operation are as in 0.9.0. No
  workspace, project or Home is migrated.
- Plugin/service version: **0.10.0**; protocol **1**; macOS arm64 only.
  Deterministic release artifact: **8,917,842 bytes**; SHA-256
  `7f943fb59dd821b905adde8585e5212998abf433eaa05d47d04f447245aef1d5`.
- Works with Music Project Management **v0.1.0** or newer; the "Your studio"
  card itself comes with Music Project Management **v0.2.0**.
- This release does not claim production installation, model-backed execution,
  or live REAPER validation. The operation was exercised against fixture
  application bundles and resource folders, and through Ori's service runtime
  in a disposable sandbox with a candidate Ori build.

## 0.9.0 — One REAPER Assistant per project

- Reaper Song blueprint **v10** replaces the three-role project team with a
  single required, primary **REAPER Assistant** (role id `reaper-assistant`,
  role `orchestrator`) that handles everything REAPER-related for the project:
  session setup, tracks, routing, recording, mixing questions, arrangement and
  composition planning, and cosmetic Project Tidy. It binds the same
  `reaper-session-setup` and `reaper-project-tidy` skills the Producer did.
  Producer, Mix Engineer, and Songwriter are no longer declared, and nothing is
  delegated between roles.
- The team keeps ID `reaper-song-team`, schema 1, **version 1**, so the
  published Music Project Management v0.1.0 Home (which authorizes team version
  1 only) continues to admit it without a Home release. Ori binds an existing
  linked project to its recorded plugin version and team digest, so projects
  created from v9 keep their recorded three-role owner and are not adopted,
  migrated, restaffed, relinked, or renamed. Create a new project for the
  single-assistant team.
- `standalone_composition` schema 2 now carries the one project-local prompt for
  the Home-free Customize variant. The live-control capability gate, task
  confirmation, readiness, and file-only boundaries are unchanged.
- Quest schema 1 advances to version **4** without changing its four step IDs.
  Staffing copy now names the one REAPER Assistant. Older saved quest progress
  is preserved but requires the existing explicit Start over flow; no workspace
  or project data is deleted.
- Host requirements are unchanged from 0.8.0: `independent_program_homes_v1`,
  `specialist_setup_journey_v1`, `setup_quests_v2`,
  `template_group_requirements_v1`, and `blueprint_inputs_v1`. Ori's reviewed
  floor (plugin 0.8.0, blueprint 9) admits this release; the reviewed pin
  update and Ori's own browser acceptance, which still name the three v9 roles,
  are a separate host change.
- Plugin/service version: **0.9.0**; Reaper Song blueprint **v10**; protocol
  **1**; macOS arm64 only. Deterministic release artifact: **8,780,098 bytes**;
  SHA-256
  `dd0df90c1735e9a059e61b2aa0c69bc4f128122ffc56d9ed1f3969a261d52ed7`. Only the
  embedded version string differs from 0.8.0; the binary does not embed the
  blueprint.
- Require published Music Project Management **v0.1.0** and Ori **v0.0.115** or
  newer, as before.
- This release does not claim production installation, model-backed execution,
  automatic migration, or live REAPER validation.

## 0.8.0 — Connect projects to the independent Music Production Home

- Reaper Song blueprint **v9** replaces its combined `assistant_program` with
  project-owned `assistant_project` schema 1, version 1. REAPER now owns only
  the required project-local Producer, Mix Engineer, and Songwriter under team
  ID `reaper-song-team`.
- The project declaration references provider `music-project-management`, Home
  program `music-producer-assistant`, Home schema/version 1. Music Project
  Management reciprocally authorizes exactly `reaper-plugin` / `reaper-song` /
  `reaper-song-team` schema/version 1. Either package may be installed first;
  grouped creation fails closed until both compatible providers are enabled.
- REAPER no longer declares Portfolio Manager, Sample Library Manager, Home
  stages/reflection/defaults, or the `music-project-management` skill. Existing
  combined workspaces keep their recorded legacy owner and are not adopted,
  migrated, relinked, reset, or renamed.
- `group_requirement` and `standalone_composition` move to schema 2 and bind the
  local project-team ID. The Required grouped path retains reviewed Home
  create/reuse. The supported customized standalone path retains only the three
  project roles, `.rpp` skeleton, typed tempo/time-signature inputs, starter
  tasks, File-only mode, and optional verified live control.
- Quest schema 1 advances to version **3** without changing its four step IDs.
  Staffing copy now names only this project's team and directs Home staffing to
  Music Project Management. Older saved quest progress is preserved but requires
  the existing explicit Start over flow; no workspace or project data is deleted.
- Require `independent_program_homes_v1` instead of the combined
  `assistant_program_v1`. The existing setup, group-requirement, blueprint-input,
  Workspace Surface, runtime, capability, and confirmation contracts remain.
- Plugin/service version: **0.8.0**; Reaper Song blueprint **v9**; protocol
  **1**; macOS arm64 only. Deterministic release artifact: **8,780,098 bytes**;
  SHA-256
  `1f5ab0f061bddb739461ececc088900ec8f4cee47154ea631bb05ebfdfdad08e`.
- Require published Music Project Management **v0.1.0** and Ori **v0.0.115** or
  newer. Ori `v0.0.115-rc.1` is the compatible host used for coordinated
  pre-stable validation. The reviewed Ori floor update remains a separate host
  release step.
- This release does not claim production installation, model-backed execution,
  automatic migration, or live REAPER validation.

## 0.7.0 — Ask for tempo and time signature at creation

- Reaper Song declares Ori's new `inputs` block: **Tempo** (number, 40–240,
  step 1, default 120, unit BPM) and **Time signature** (select `4 4` / `3 4` /
  `6 8`, default `4 4`). Ori's Create Workspace Details step asks for them, and
  the scaffold's `TEMPO 120 4 4` line becomes
  `TEMPO {{input.tempo}} {{input.time_signature}}`. The blueprint goes to **v8**.
- There is no free-text input, and `inputs.apply_to` names only
  `{{name}}.rpp`, so nothing a user types can reach any other scaffolded file.
  Musical key is deliberately not an input — the `.rpp` format has no key field.
- The first starter task is reworded: it states the session was created with the
  tempo and time signature chosen at creation, tells the agent to read them from
  the file rather than assert them, and still offers to set the key and to
  change anything else. No values are substituted into task text.
- `requires_host_features` gains **`blueprint_inputs_v1`**. This is the release
  gate: an Ori build without it decodes the blueprint manifest strictly, would
  reject the whole template on sight, and now refuses the release before
  installing instead. **Do not publish this release until an Ori release
  contains blueprint-declared inputs.**
- Plugin/service version: **0.7.0**; Reaper Song blueprint **v8**; protocol
  **1**; macOS arm64 only. Requirements and the setup quest are unchanged, and
  Ori's reviewed `MinimumBlueprintVersion` (7) still admits v8.
- Local deterministic candidate artifact: **8,780,098 bytes**; SHA-256
  `b0f63e5e13607c74294995e8ccbd7802a40baf10b473d4a00d3c5a3a7bf29b29`. Only the
  embedded version string differs from 0.6.1; the binary does not embed the
  blueprint.
- No publication, remote artifact reachability, reviewed Ori pin update, or live
  REAPER validation is claimed. Those are separate approvals.

## 0.6.1 — Drop the retired role type

- Reaper Song blueprint roles no longer declare `"type"`. Ori retired the agent
  Type field (johnjallday/ori-agent#490) and ignores the key, so the five
  `assistant_program.roles[]` entries drop it. Nothing else in the template
  changes, and the blueprint stays **v7**. Closes #9.
- Every Ori host that accepts this manifest already ignores the key: 0.6.x
  requires `setup_quests_v2`, which Ori first shipped after #490. Role staffing,
  models, and prompts are unchanged on those hosts.
- A test now fails if any role or agent declares `type` again, and the v4
  migration comparison accounts for the removal without rewriting its frozen
  fixture.
- Plugin/service version: **0.6.1**; Reaper Song blueprint **v7**; protocol
  **1**; macOS arm64 only. Requirements and the setup quest are unchanged.
- Local deterministic candidate artifact: **8,780,098 bytes**; SHA-256
  `88c7dfd5ebf6a855ae41994a080c2339f392514f68ff47366463b5a84c5eb8c8`. Only the
  embedded version string differs from 0.6.0; the binary does not embed the
  blueprint.
- No publication, remote artifact reachability, reviewed Ori pin update, or live
  REAPER validation is claimed. Those are separate approvals.

## 0.6.0 — Four-step setup quest

- `reaper_setup` is now quest version **2** with four steps: `project`,
  `workspace`, `staffing`, `summary`. The `integration` step is removed because
  Ori generates its own install quest from its reviewed registry and hands off
  to this quest once the plugin is installed.
- `workspace_launch` keeps only `group_title` and `group_name`. The runtime
  preparation screen is gone; the workspace `setup_wizard` is the one place
  live control is set up and verified.
- Require `setup_quests_v2` instead of `setup_quests_v1`. Ori hosts without
  `setup_quests_v2` refuse this manifest, and hosts with it refuse 0.5.x.
- Saved progress on quest version 1 does not migrate. Ori offers "Start over";
  the existing group, project and team read as complete on the fresh run.
- Plugin/service version: **0.6.0**; Reaper Song blueprint **v7**; protocol
  **1**; macOS arm64 only. The blueprint template, `setup_wizard`, group
  requirement and standalone composition are unchanged.
- Local deterministic candidate artifact: **8,780,098 bytes**; SHA-256
  `4def4fec14ecf083b0358c686c608514d4b9afff99dd810f1184213312770119`.
- No publication, remote artifact reachability, reviewed Ori pin update, or live
  REAPER validation is claimed. Those are separate approvals.

See [migration and verification](docs/setup-quest-migration.md#060-addendum-install-step-moved-to-ori).

## 0.5.2 — Reviewed template group requirements

- Reaper Song blueprint **v6** declares a Required Music Production Home using
  strict `group_requirement` v1 with reviewed `offer_create` behavior and the
  stable `music-producer-assistant` target.
- Add strict `standalone_composition` v1 prompts for the project-local Producer,
  Mix Engineer, and Songwriter. Source-linked None or Recommended variants keep
  project files, tasks, skills, runtime modes, and exact-project controls while
  removing Home, portfolio, shared-stage, cross-project, and Home-role claims.
- Require `template_group_requirements_v1`; older Ori hosts must refuse the
  candidate rather than silently bypass placement review.
- Preserve `reaper_setup` v1, its five steps, the post-workspace setup wizard,
  File-only behavior, live-control gates, `.rpp` selection, and external-folder
  containment. Existing Ori REAPER records are not inferred, adopted, or reset.
- Plugin/service version: **0.5.2**; Reaper Song blueprint **v6**; protocol **1**;
  macOS arm64 only.
- Local deterministic candidate artifact: **8,780,098 bytes**; SHA-256
  `999dda3764c85487329322bbf7df775fb389316b9c8e4320bf8dd62c5fa91987`.
- No remote artifact reachability, publication, reviewed Ori pin update, install,
  or live REAPER validation is claimed. Those are separate approvals and
  evidence boundaries.

See [template group contract and verification](docs/template-group-requirements-v0.5.2.md).

## 0.5.1 — Plugin-owned setup quest

- The plugin manifest now owns `reaper_setup`; Reaper Song blueprint **v5**
  references it with `setup_quest`. Ori renders the quest and retains execution
  authority, confirmations, group reuse, and workspace creation/import.
- Require `setup_quests_v1` in addition to both existing host features. Older Ori
  builds must refuse rather than silently ignore the quest.
- Preserve quest schema/version **1**, all five step IDs and display copy, and
  the entire post-workspace template aside from its new reference. Existing
  wizard, file-only mode, live-control disclosures, project connection, roles,
  and starter tasks are unchanged.
- Plugin/service version: **0.5.1**; protocol **1**, macOS arm64 only.
- Release artifact: **8,780,098 bytes**; SHA-256
  `baeca80db6b156c25207784355d3c2a4717169533f02d85d543e4ea7a5dd6633`.
- Publication does not update installed plugins, grant project access, or
  unlock Ori's reviewed-install gate. This version requires the host support in
  [Ori PR #466](https://github.com/johnjallday/ori-agent/pull/466), followed by a
  reviewed-source/artifact pin update in Ori. That host PR remains open at
  release preparation, with its README Contract check unresolved. Older hosts
  must not install this version; existing v0.5.0 users retain compatibility
  setup. No live REAPER validation is claimed.

See [migration and verification](docs/setup-quest-migration.md).

## 0.5.0 — Specialist setup and scoped assistants

This release adds the inert contracts required by Ori's generic
specialist setup journey. Reaper Song blueprint v4 supports separately reviewed
new-project and attach-existing flows while keeping all filesystem selection,
containment, workspace creation, and mutations in the host.

### Added

- Exact `new_project` and `existing_project` connection modes, with attach
  discovery constrained to `.rpp` entries and starter tasks filtered by mode.
- Assistant Program schema v2 role scope: one required Home Music Portfolio
  Manager; required per-project Producer, Mix Engineer, and Songwriter; and one
  optional Home Sample Library Manager associated with `sample_library`.
- Required `specialist_setup_journey_v1` host feature alongside the existing
  Assistant Program feature, so unsupported Ori builds fail before install.
- Runtime prerequisite/readiness disclosure names the exact staged runner
  destination and required manual Action List registration. Staging does not
  count as registration or live verification.
- Bounded verification reason codes distinguish offline, wrong/missing project,
  timeout, unsafe exchange, runner failure, and invalid response.

### Safety and compatibility

- The plugin declaration remains data only. It contains no picker, scanner,
  absolute path, command, route, setup action, or authority grant.
- Existing-project connection does not write Ori metadata into the selected
  folder and does not imply live control, staffing, indexing, or task execution.
- Build toolchain: Go `1.25.13`, replacing the original candidate's Go 1.25.0
  standard library. CI and release publishing check the actual binary with
  `govulncheck`, in addition to tests and artifact identity checks.
- Plugin/service version: `0.5.0`
- Reaper Song blueprint version: `4`
- Workspace Surface protocol: `1`
- Release artifact: macOS arm64, `8,780,098` bytes
- Release SHA-256: `2bbf6b77418119cb21e827a407c8d5886e3effdb593ec0ad274e20d7d69c2ca9`
- Publication does not unlock Ori's reviewed installation gate. Ori still needs
  a separate final-source-pin and enablement change after remote-byte verification.
- Live REAPER control has not been revalidated for this version against a real
  session. Publication was authorized with that limitation outstanding;
  deterministic tests and local installation do not replace separately approved
  disposable-project live validation or grant application access.
- The current scoped-team host browser suite passes 11/11. The older coordinated
  command remains 3/4: one host test expects obsolete shared-roster behavior.
  That test still needs reconciliation; this release does not claim it passed.
  See [release preparation](docs/release-v0.5.0.md) for the complete evidence.

## 0.4.1 — Shared Music Producer Assistant

This release makes the Reaper Song blueprint opt in to Ori's generic shared
assistant-program host contract. Creating a song links an inert Producer Home;
the user explicitly hires a named Producer plus bounded Mix Engineer and
Songwriter roles, then progresses from Helper to Collaborator through accepted
work only.

### Added

- Blueprint-owned roster prompts, stage copy, reflection rubric, and
  collaborator suggestion capability requirements.
- Reaper Song blueprint version 3 with no automatically seeded legacy producer.
- Explicit `assistant_program_v1` host compatibility requirement so older Ori
  builds fail closed instead of silently dropping the assistant declaration.

### Safety and compatibility

- Conversation never controls REAPER. Suggested changes enter Action Center and
  Backlog, then retain ordinary confirmation, readiness, capability, filesystem,
  runtime, and undo gates.
- Reflection is host-bounded and read-only; only user-approved learnings can
  affect later prompts.
- Plugin/service version: `0.4.1`
- Reaper Song blueprint version: `3`
- Required Ori host feature: `assistant_program_v1`
- Workspace Surface protocol: `1`
- Service artifact: macOS arm64 only
- Release SHA-256 and size are pinned in `.ori-plugin/plugin.json`; publication
  remains a separate, tag-triggered release-owner action.

## 0.4.0 — Project Tidy

This release adds a propose-first, sound-safe cleanup workflow to plugin-created
Reaper Song workspaces.

### Added

- Audited read-only inspector and strict cosmetic applier with one REAPER undo
  block for all selected changes.
- Convention-aware proposals for track colors, marker/region naming, and exact
  duplicate markers, with durable plan/summary/report artifacts.
- Project Folder action, proposal badge, accessible review checklist, dismiss /
  supersede lifecycle, selected-only Apply, and recoverable workspace notes.
- Capability-scoped `tidy.survey` and `tidy.apply_selection` agent operations so
  Codex CLI tasks can use Ori's broker without arbitrary localhost shell access.

### Safety and compatibility

- The closed plan language still has exactly four verbs and cannot express item,
  FX, routing, gain, pan, tempo, render, track rename, or track movement edits.
- Survey creates no REAPER undo point. Apply rejects malformed plans before
  mutation, stale-checks every target, and runs checked pending rows as one undo.
- Plugin/service version: `0.4.0`
- Reaper Song blueprint version: `2`
- Workspace Surface protocol: `1`
- Service artifact: macOS arm64 only
- Release artifact size: `8,763,458` bytes
- Release SHA-256: `591d8703f5bebe6339e61f983faa896cd7cf82dce4d2915b2fb7dab6df096778`

## 0.3.0 — Workspace Surface

This release adds the optional Ori Workspace Surface adapter while preserving
the existing Claude/Codex skills and helper CLI.

### Added

- Workspace Surface protocol v1 manifest and MCP stdio private service.
- Sandboxed Live Control station/modal with one-second visible polling.
- Live state, transport/actions, registered and global scripts, host-reviewed
  script proposals, namespaced pinned actions, guarded track edits and specific
  Undo, and all-or-nothing bulk plans.
- Plugin-owned Reaper Song blueprint, runtime/setup provider, agent operations,
  starter tasks, project seed, and explicit project-file fallback declaration.
- Reproducible macOS arm64 build, digest verifier, clean Ori install verifier,
  race/UI/security CI, and an opt-in disposable live-project parity test.

### Compatibility and trust

- Plugin version: `0.3.0`
- Workspace Surface protocol: `1`
- Minimum Ori protocol: `1`
- Service artifact: macOS arm64 only
- Release artifact size: `8,476,866` bytes
- Release SHA-256: `06fdf6623a17737cbad38241584e198f2061956127b29efb3dc4219365ecfa93`

The service is trusted native code. Ori keeps browser code in an opaque-origin
sandbox and mediates every UI/agent operation through workspace ownership,
attachment, schema, grant, policy, confirmation, timeout, output, and redaction
checks. Unsupported platforms remain unavailable and never launch another
artifact.

Legacy workspaces from Ori's retired compiled Reaper Song template are not
migrated or automatically attached. No pins, grants, setup history, provenance,
tasks, or project metadata are imported. The supported path is a new workspace
created from this plugin's blueprint.

The release asset is selected by exact platform and downloaded over HTTPS;
Ori verifies this digest before making the managed copy executable.
