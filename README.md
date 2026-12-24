# reaper-plugin

An Ori / Claude / Codex **plugin** that lets an AI agent control REAPER over its
**Web Remote** HTTP interface. Portable skills continue to use plain shell and
file operations with no native MCP grant. Ori can additionally install the
private, brokered MCP stdio service declared by
[`.ori-plugin/plugin.json`](.ori-plugin/plugin.json) to provide a sandboxed
Workspace Surface, runtime setup provider, Reaper Song blueprint, and
per-agent-grant-gated operations.

Portable identity lives in [`.claude-plugin/plugin.json`](.claude-plugin/plugin.json).

## How it works

REAPER exposes a **Web Remote** HTTP interface (Preferences → Control/OSC/web →
add "Web browser interface"). With localhost network enabled — the default in the
CLI sandbox posture — an agent can:

- read transport/track state: `curl http://127.0.0.1:$PORT/_/TRANSPORT`, `.../_/TRACK`
- run any action or registered ReaScript by command ID: `curl .../_/<COMMAND_ID>`
- manage ReaScript files directly on disk (write/list/delete)

No MCP tool call and no app automation are required for the portable shell
workflow. Ori's private service is never attached wholesale as native MCP; its
UI and agent calls go through declared schemas, grants, scopes, and host-owned
confirmation. The [skills](skills/) teach the portable workflows; start with
[`reaper-web-remote`](skills/reaper-web-remote/SKILL.md).

## Running new Lua live — the runner

Web Remote can only trigger actions that already have a command ID, so you can't
register-and-run a brand-new script in one shot, and REAPER only reads
`reaper-kb.ini` at launch. To make running arbitrary Lua frictionless, the plugin
installs **one** persistent action — the **runner** — that executes whatever Lua
you hand it.

**One-time setup:**

```bash
./bin/reaper-plugin install-runner   # stage the runner in REAPER's Scripts folder
# In REAPER's Actions list, load and run "ori-reaper-runner" once so REAPER
# registers it and the runner records its command ID. No restart is required.
```

**After that, run any Lua immediately — no restart, no per-script registration:**

```bash
./bin/reaper-plugin exec --content 'reaper.ShowConsoleMsg("hi\n")'
./bin/reaper-plugin exec --file session.lua          # or --file - to read stdin
./bin/reaper-plugin runner-id                         # the runner's command ID
```

How it works: `exec` writes your Lua to `~/.ori-reaper/inbox.lua`, triggers the
runner over Web Remote, and reports the runner's status. `~/.ori-reaper/` is the
**only** path the agent writes to — so inside the Codex sandbox you whitelist just
that one directory (`sandbox_workspace_write.writable_roots`), not REAPER's whole
config tree. The runner wraps every run in an Undo block.

## Project Tidy

The Reaper Song blueprint includes **Project Tidy**, a propose-first cleanup
workflow for track names, order, groups, colors and markers. Survey reads
the authoritative open project through an audited no-undo inspector, applies
your session rules, and writes a reviewable proposal with one row per
track. A track is placed by its own name, then its audio file names, then its
instrument, and the row says which; a track that no word places is listed and
left alone, unless you agree with a guess of the REAPER Assistant for it. Only a
track with no name of its own, or a default one such as "Audio 3", gets a new
name, unless your rules put the names of placed tracks in one letter case. A group
moves as one block. Markers and regions can be renamed, and an exact duplicate
marker removed.

**You can change the proposal before you apply it.** Press **Change** on a row
to give the track another kind, type another new name or move it up or down
among the tracks beside it, and on any row of a kind to change that kind's color.
The proposal is made again at once from the tracks the survey read, so the color,
the group and every other row follow, and your ticks stay. A changed row says
so and has a way back. The changes belong to this proposal: the next survey
starts without them. Apply carries out the rows as they stood when you pressed
it; if you changed the proposal after the press, it applies nothing and says so.
Your change never moves a track where the sound would change.

**Two changes can become a session rule**, with **Save as a rule**: a kind, for a
word that you see and can change first, and a color. The rule is saved only when
that word really puts this track under that kind, and it is then on the page of
session rules as one that you set. When the word belongs to a kind of the
standard, it stops being a word of that kind. A name and a place stay changes to
one proposal.

**The REAPER Assistant guesses what no word places** (new in 0.21.0). In the same
task as the survey, the assistant's model is shown those tracks and nothing else of
the session: the name, the instrument and up to four audio file names of each, with
the names of your kinds. It sees no folder path, color, marker or other track. One
survey shows at most 60 tracks, so that one answer can hold them all; the proposal
says what was shown and how many were not. The assistant answers once. Tidy checks
each answer by itself, and drops one for a track that was not shown, with a kind that
is not yours or with a name that a track cannot get. The rest are rows marked
**Assistant's guess**. A guess starts unticked, and **unticked it changes nothing**: not
its track, not another one, and no group. Tick it to apply it like any row. Under
**Change**, another kind makes it your own change, and a name that you
type or a place that you move it to ticks it. Save it as a rule, and the word places
the track from there on; a name that the assistant gave goes with the guess. A track
that you named keeps its name. When no answer comes, the proposal says so and is
whole without it.

**Session rules** say how Tidy lays out a session. "Edit rules" in the pop-up
opens them on a page: the kinds of tracks with their colors and the words that
place a track, which are the same in every session, and for each type of project
(Production, Mixing, or one of your own) the order of the kinds, the letter case
of track names, and the groups that arrive ticked. A preview shows what a session
would look like, and nothing changes until Save rules. Tidy asks once for the
type of each project file; a moved or copied file is asked about again.

**The question comes with a suggestion** (new in 0.22.0). When you have given the
song a stage in its Base, one type is marked **Suggested**, and a line says why. It
is your type with the stage's own name, if you have one (a type called Mastering for
a song at Mastering). Otherwise it is the standard Mixing type at Mixing and
Mastering, and the standard Production type at Idea, Writing, Recording and Editing,
under the names you gave them. A standard type that you removed is not suggested.
Nothing is chosen until you press a type, and once one is chosen the stage changes
nothing. For this Ori tells the plugin the song's stage and nothing else of its
record in the Base. The plugin does not keep the stage, and the assistant does not
get it.

The same page opens from **REAPER Studio** in a Music Production Base, under
**Session rules** beside Refresh, with no song open and REAPER closed. It edits
the same rules. There it asks for no type of project, and its preview always
shows sample tracks. Two pages open at once cannot overwrite each other: the
second save is refused and offers a reload. Closing the pop-up with changes that
are not saved drops them.

The rules are kept once for the whole studio, in this plugin's data folder in Ori
(`tidy-rules.json`; the type of each project is in `tidy-project-types.json`), and
every song follows them. The file holds only what you changed, so the rest keeps
to the standard. A rules file that cannot be read is left as it is, and Tidy uses
the standard and says so. A song's `conventions.md` is **no longer read**, created
or changed: a color or word that you set there has to be set once on the page.

Every kind except buses and effects and reference tracks can get one group row,
which starts unticked unless your rules tick it: a new, empty group for two or
more loose tracks, or the group that is there for tracks outside it. A track is left alone, with the reason, when joining
or leaving a group would change the sound, such as a group with an effect or its
fader away from 0 dB.

Apply runs only checked rows in one REAPER undo step and persists
applied/skipped/failed reports. A track renamed since the survey is skipped, and
if the track order changed since then no track is moved. A project whose last
group is not closed keeps its order, and the proposal says so. Neither phase has an
`.rpp` fallback or a vocabulary for sound-affecting edits. `tidy.survey` answers the
assistant with counts and with the tracks that no word places, as above;
`tidy.guess` and `tidy.apply_selection` answer with counts only. The words of your
rules never reach a model through them. Tidy needs version 4 of the Ori
runner; the survey says so when REAPER still has an older one, and live-control
setup updates it.

Ori capability-scoped Codex tasks keep arbitrary localhost access disabled and
call exact brokered `tidy.survey` / `tidy.guess` / `tidy.apply_selection`
operations. Portable Claude/Codex skill use can still follow the documented shell
runner path.

## Plugin-owned guided setup

The plugin now carries the complete inert `reaper_setup` quest in
[`.ori-plugin/plugin.json`](.ori-plugin/plugin.json). Reaper Song references it
with `"setup_quest": "reaper_setup"`. On an Ori build with setup-quest support,
Plugins, Templates, the workspace picker, and the accepted assistant alias
resume the same saved setup; no assistant acceptance is needed for the first
three entry points.

Ori still owns the UI and all execution: group creation or reuse and workspace
creation/import. Installing the plugin is no longer a step of this quest: Ori
generates its own "Install Ori REAPER Plugin" quest from its reviewed registry
and hands off to `reaper_setup` once the plugin is installed. The existing
`setup_wizard` continues after workspace creation and is the one place live
control is set up and verified. File-only mode, project-specific live
permissions, exact-project verification, staffing scopes, and confirmation
boundaries are unchanged. Merely opening setup grants nothing.

Quest schema **1**, version **4** has four steps: `project`, `workspace`,
`staffing`, `summary`. Its launch copy names only the group screen, and staffing
names only this project's one REAPER Assistant. Music Production Base roles are
staffed separately by Music Project Management. Version 0.14.1 changed only
that wording (it said Music Production Home) and kept quest version 4: Ori
keeps a setup's progress by quest id and version and reads the steps' words
from the installed plugin, so a setup already in progress continues with the
new words. Saved
progress on an older quest version does not migrate; Ori offers "Start over",
and existing groups, projects, and teams are preserved and read again. Quest
declarations are read-only in Ori.

## Ori Workspace Surface development

The waveform in `icon.png` identifies the plugin on Ori hosts that show package
icons. Earlier hosts ignore the image. It ships with the plugin source, not
inside the service executable.

The first supported service artifact is **macOS arm64**. Version **0.22.0** uses
Workspace Surface protocol v1 and requires Music Project Management `v0.1.0` or
newer (`v0.4.0` or newer for REAPER Studio, `v0.7.0` or newer to fill a sheet)
plus an Ori version that advertises `project_stage_v1`, the one host feature
0.22.0 added: the first Ori release after `v0.0.147-rc.1` where an operation can
ask for the song's stage. The required host features are
`independent_program_homes_v1`, `specialist_setup_journey_v1`,
`setup_quests_v2`, `template_group_requirements_v1`, `blueprint_inputs_v1`,
`home_profile_v1`, `resource_workspaces_v1`, `home_sheet_v1`,
`resource_catalog_surface_v1`, and `project_stage_v1`, ten. Older hosts must refuse this
contract rather than ignore its ownership or placement rules. An Ori build
without `independent_program_homes_v1` cannot safely resolve the separately
owned Base, an Ori build without `blueprint_inputs_v1` would reject the typed
`inputs` block, an Ori build without `home_profile_v1` does not know the
`home_profile_facts` key, an Ori build without `resource_workspaces_v1`
knows neither the `resource_catalog` key nor a resource team, an Ori build
without `home_sheet_v1` does not know the `sheet_fill` key, an Ori build
without `resource_catalog_surface_v1` does not know the
`resource_catalog_surface` key, and an Ori build without `project_stage_v1` does
not know an operation's `host_context` key. Each
condition therefore fails before partial registration; such a host keeps the
release it has (0.21.0 for a host with a resource catalog's pop-up, 0.18.0 for a host with Base sheets, 0.13.0 for a host that reads project facts, 0.11.0 for one with
REAPER Studio support, 0.10.1 before it).

### Filling a Base's sheet for Ori (`sheet.fill`)

A Music Production Base declares a sheet: columns for what is inside each song.
This plugin fills them from REAPER projects. Ori calls one read-only service
operation, `sheet.fill`, named in the manifest's top-level `sheet_fill` key with
the format it covers (`reaper`), the Base whose sheet it fills, the columns, and
the skill the Base's REAPER Assistant is given when it runs a fill
(`reaper-sheet-fill`). It replaces `project.facts.read`, over the same reader.
Ori decides which folders are songs, which files to read and whether names may be
read; it checks every value the plugin returns and saves the result.

One call names up to eight files by absolute path, with the size Ori's listing
saw, and the columns to fill. For each file the answer is one of:

- `read`, with a cell for each requested column that has a value: `tempo_bpm`
  (the project's base tempo to one decimal, left out with `tempo_varies` when
  unknown), `tempo_varies` (a tempo-map point differs from it at one decimal),
  `length_seconds` (the latest end of any media item, to three decimals) and `track_count`
  (top-level tracks, 0 when over 10,000);
- only when a column that holds names is asked for, `track_names` and `markers`
  (markers, and regions with their `end`), each a list in project order of at most
  128 items and 12,288 bytes of escaped name text, with `left_out` counting what
  did not fit. A name is cleaned of control
  and direction-changing characters, cut to 80 characters, and dropped when it
  is shaped like a file path. Without such a column, no name of any kind is sent;
- `too_large` (over the size Ori allows, or a line over 256 KiB), `unreadable`
  (not a project REAPER saved: binary content, a wrong first line, a block left
  open, nesting deeper than 64, or content after the project closed) or
  `failed` (not opened or read, not a regular file, a size other than the
  listed one, a relative path, or a format other than `reaper`; the run may try a
  failed file again).

It opens each named file and nothing else, by its path with `O_NOFOLLOW`, so a
symbolic link is `failed` rather than followed; it opens no audio, no file the
project refers to and no sibling. It needs no running REAPER, never touches Web
Remote, writes nothing and logs no path or name. It is called by Ori itself
and is not offered to agents. It needs the Ori release that advertises the
host feature `home_sheet_v1`; an Ori without it refuses this plugin version
whole, before registration, and keeps the release it has.

### Recent projects for a Music Base (`project.recents.read`)

0.13.0 adds one private, read-only operation that lets Ori order a Base's own
projects the way REAPER last listed them. Ori calls it itself, after the Base's
owner chose **Refresh from REAPER**; it is not offered to agents, and nothing in
either manifest, a blueprint, a surface or a skill names it outside its
declaration, so an Ori that does not know it has no way to reach it. It needs no
new host feature, and `profile.read` consent does not cover it.

No path crosses the wire. Ori sends a fresh 16-byte `nonce` and 1 to 256 distinct
`candidate_keys`, each the HMAC-SHA256 (keyed by the nonce, lowercase hex) of one
exact absolute path it already knows. The answer is:

- `complete: true` with `indices` into that same call, newest recorded position
  first, each at most once. No indices means that no compared location is in the
  list; it does not mean there are no recent projects.
- `complete: false` with no indices when the list could not be read whole and
  unambiguously. It does not say why.

A call that is not valid, or that carries any workspace, project, data folder or
scope, is refused with one fixed text.

The list is read only from REAPER's own configuration: beside a trusted
application bundle when a `reaper.ini` there makes it portable, otherwise the
per-user one. When more than one of those exists, none is read. No link is
followed, the file must be a regular one of at most 2 MiB that stays the same
file throughout the read, and nothing is written or logged. No project that the
list names is opened, looked up or probed, and Web Remote is not used.

What the file means was observed on REAPER 7.83, by hand, in throwaway macOS
accounts: `numrecent` in `[reaper]` is the length of the list, `recent01` to that
number in `[Recent]` are its entries, and the highest number is the newest. Slots
above the count are leftovers, for example after **Clear list**, and are never
compared or returned. A missing, repeated or unusual count, a gap, a repeated
entry or unexpected numbering is `complete: false`. Recorded bytes are compared
exactly; REAPER recorded an accented name in decomposed form, so Ori sends both
Unicode forms of such a name. The list changed on disk while REAPER was running,
with no save or quit, but no delay is promised. A position or a refresh time is
not proof that a project was opened, edited or saved: restarting REAPER after
**Clear list** put cleared entries back.

### REAPER Studio's Session rules (`studio.rules.read`, `studio.rules.preview`, `studio.rules.save`)

The manifest's top-level `resource_catalog_surface` gives Ori's catalog page one
pop-up, `ui/session-rules/`. Ori shows its button on every Studio bound to this
plugin's catalog, older ones too, and keeps nothing about it in the Studio. The
page is the one `ui/project-tidy/rules-page.js` draws on a song; the operations
share the song's code and its `tidy-rules.json`, and differ in one thing: they
need no project file and never read or write `tidy-project-types.json`. The
song's `tidy.rules.*` still refuse a workspace with no project file. No agent is
offered either set.

### REAPER Studio resource catalog (`studio.sources.read`, `studio.inventory.read`)

0.11.0 adds the plugin side of **REAPER Studio**, a resource workspace that a
Music Production Base attaches beside its songs (Music Project Management
0.4.0 declares the attachment). Starting in 0.15.0, Ori can use the same
REAPER Assistant for general setup advice and, separately, for current,
cited catalog lookups. The host verifies the assignment and permissions;
older hosts can still staff Studio separately. Advice reads no settings.
The plugin declares blueprint `reaper-studio` v2 with team `reaper-studio-team`
v1 (`workspace_kind: "resource"`, one `reaper-studio-assistant` role,
skill `reaper-studio-catalog`, attaching only to an
existing Base, a skeleton with no project file), a top-level `resource_catalog`
naming three categories (Templates, Scripts, Audio Plugins) with their kinds
and facts, and two read-only, machine-level operations:

- `studio.sources.read` reports the installation (a stable `inst_…` id derived
  from the REAPER resource folder's canonical path and file identity, a label,
  the per-user or portable layout, the version) and five fixed sources with
  their state right now: `project_templates`, `track_templates`,
  `reaper_scripts` (REAPER's Scripts folder) and `ori_scripts`
  (`~/Ori Scripts/reaper`) are file sources; `audio_plugins` is live. It looks
  and does not read: an absent folder is `absent`, never created, and no link
  is followed.
- **Owner-added folders** (contract §4.5): the Templates and Scripts categories
  declare `owner_folders`, so the owner can add folders of their own on the
  Studio page (for example `~/Music/Templates Archive`). Ori sends them in
  `studio.sources.read` as `folders: [{id, category, path}]` (at most 8, the
  canonical path, `id` = `folder_` + 16 hex of SHA-256(category ‖ 0 ‖ path)),
  and the plugin answers each one once, as sent, as a `file` source labelled
  with the folder's name at its `~` location, with state `ready`, `absent`,
  `denied` or `unsupported` (a linked folder) from a presence look. A
  `folder_` page of `studio.inventory.read` carries `folder: {category, path}`
  and is read with the same walker, kinds by extension (`.rpp`,
  `.rtracktemplate`; `.lua`, `.eel`, `.py`), facts and skips as the fixed
  sources, with ids relative to the folder; a page whose folder is missing or
  is not the folder its id names is `unsupported`. The plugin never answers a
  folder it was not given, and its own source ids never start with `folder_`.
- `studio.inventory.read` lists one source page by page (`limit` 1–256, opaque
  `after:` cursors, at most 256 KiB per page, every skipped item counted on
  exactly one page). File sources are walked depth-first through the opened
  folder; scripts carry their language, their registration (from
  `reaper-kb.ini` rows matched by script path, by absolute path for the
  library and owner folders), their ReaPack package when `reapack.ini` names
  the repository (REAPER's Scripts folder only), and a tagged header
  description. A registration row that points outside REAPER's Scripts folder
  and the Ori library is counted as `external_registration` on the Scripts
  source's first page, including a row that points into an owner folder: that
  page is not told the owner's folders, and the folder's own page reports the
  script as registered. The
  plugin list is read live from REAPER's own `EnumInstalledFX` through a new
  canonical read-only inspector on the audited no-undo runner path, which
  preserves transport, selection, the open project, its change count and its
  undo history. A closed REAPER reports `app_closed`; a runner older than this
  release reports `reader_outdated` (the runner now writes `runner.version`
  beside `runner.id`); a runner that does not answer reports `reader_missing`.
  Nothing is installed, staged or registered by the catalog; the existing
  live-control setup updates the runner.

Ori owns the catalog, the annotations, the review, inspection and withdrawal
flows, and renders the owner view from the declared words; the plugin ships no
catalog surface and never sees a catalog or a workspace. An entry means "seen
during inspection at that time", never licensed, loaded, working or tested.
The inventory spike behind the live reader decision is recorded in
[`scripts/spikes/reaper-studio/findings.md`](scripts/spikes/reaper-studio/findings.md).
`reaper-song` (v10, `reaper-song-team` v1), the `reaper_setup` quest (v4), the
surfaces and the protocol are unchanged.

### Studio facts for a Base profile (`profile.read`)

0.10.0 adds one read-only, machine-level service operation, `profile.read`, and
names it in the manifest as `home_profile_facts`, so a host can ask "what does
this computer have of your application?" without knowing which application a
plugin is for. Its one input is `include_templates`. It answers:

- `app` (`REAPER`), `installed`, and `version`: the release number from the
  application bundle's own metadata (for example `7.28`);
- `templates_available`: whether a templates folder exists;
- only with `include_templates: true`, `templates`: the names of the files
  directly inside `ProjectTemplates` (`.RPP`) and `TrackTemplates`
  (`.RTrackTemplate`) of the REAPER resource folder, each with its kind, bare
  file name and modified time, at most 64 and never more than fits the declared
  32 KiB answer;
- `truncated`: the list is not everything. There are more than were returned, a
  name could not be shown as one plain visible line, a template is a symbolic
  link, a templates folder has subfolders (their contents are not listed), or a
  folder could not be read.

The operation looks only at fixed locations: `REAPER.app` in `/Applications` or
`~/Applications`, and the resource folder of that same installation
(`~/Library/Application Support/REAPER`, or the folder beside the bundle when a
`reaper.ini` there makes it portable). Every folder on the way is opened one
element at a time and must be a real directory, so it follows no symbolic link.
It opens no template, returns no path, and takes no workspace, project or
scope. Whether and when it is called is the host's decision: Ori calls it with
`include_templates: true` only after the Base's owner agreed, on a setup card or
in the Base's review dialog. Ori's reviewed floor for this plugin stays 0.9.0;
on 0.9.0 a Base says "Update the REAPER plugin to read templates" and otherwise
works.

Reaper Song blueprint v12 lists the sheet fill skill on the REAPER Assistant's
role and changes nothing else. Blueprint v11 offers a new group the name
**Music Production** (**Music Production Home** through v10) and changes nothing
else. The name is
only a default for a new group; an existing group keeps its name and place.

Blueprint v12 retains the v8 **Tempo** (40–240 BPM, default 120) and
**Time signature** (4/4, 3/4, or 6/8, default 4/4) in Ori's Create Workspace
Details step, and writes them into the scaffolded session file's `TEMPO` line.
There is no free-text input, and substitution reaches only the one file the
blueprint listed in `inputs.apply_to`. Musical key stays out of creation: the
first starter task offers it, and the `.rpp` format has no key field anyway.

Blueprint v11 and quest version 4 keep the v9 ownership split. REAPER declares
only `reaper-song-team`: one project-local **REAPER Assistant** that handles
everything REAPER-related for the project, from session setup, tracks, routing,
and mixing questions to arrangement planning and Project Tidy. The Producer, Mix
Engineer, and Songwriter roles of v9 are retired; nothing is delegated between
roles. The team keeps schema 1, version 1 and still references the
independently installed `music-project-management` provider and its
`music-producer-assistant` Base; the music package reciprocally authorizes this
exact plugin, `reaper-song` blueprint, team ID, schema, and version, so the
published Base needs no change. REAPER declares no Base roles, stages,
reflection, Portfolio Manager defaults, or the `music-project-management` skill.

The Music Base remains **Required** for the original grouped blueprint.
Ori reviews exact create-or-reuse behavior and binds both installed providers;
folder names and ordinary parentage grant no membership or authority. Either
package can be installed first, but grouped creation remains unavailable until
both compatible providers are enabled. **Customize** still permits the supported
Base-free variant and keeps the one `.rpp` project, the project-local REAPER
Assistant, starter tasks, File-only mode, optional live-control setup, and
exact-project safeguards without creating a Base, portfolio, shared stage, or
link. No role declares the retired `type` field.

This is a clean-start contract. Existing Ori REAPER workspaces are not adopted,
regrouped, reset, or migrated by name, and a project created from blueprint v9
keeps its recorded Producer, Mix Engineer, and Songwriter rather than being
restaffed. Connect a fresh external `.rpp` folder
through the reviewed existing-project flow; its files stay in place and grouping
still grants no filesystem or runtime permission.

The `v0.22.0` release artifact is 10,066,194 bytes with SHA-256
`a4fb5c47b6428c878cecc03549f29c6f4bfba084dd05f57b03d2f9d560090548`.
The tag-triggered release workflow rebuilds and verifies those exact bytes before
publishing the manifest's `v0.22.0` release URL. Ori's reviewed floor update is a
separate host release step; existing installed plugins and reviewed pins are not
rewritten merely because this release exists.
Build and verify the artifact reproducibly with:

```bash
make artifact-local
make test
make test-ui
make release-package VERSION=v0.22.0
```

Packaging is local and does not publish. Pushing the approved `v0.22.0` tag
triggers the release workflow and uploads the verified binary plus its checksum.
See [quest migration](docs/setup-quest-migration.md) for the ownership/resume
test, validation boundaries, and remaining rollout steps.
The older [v0.5.0 record](docs/release-v0.5.0.md) describes that historical release.

The build pins Go 1.26.12, disables VCS stamping, uses `-trimpath`, and clears the
build ID; repeating it from unchanged Go source produces identical bytes across
maintainer machines and release-metadata commits. Install by Git URL or local path through Ori's Plugins UI or
`POST /api/plugins/install`, review the complete trust disclosure, confirm, and
enable. The service starts lazily only when an attached workspace asks for
status/setup/an operation. Other platforms remain explicitly unsupported and
must not launch the artifact.

Ori workspaces created from the retired compiled Reaper Song template are
**not migrated**. Installing this plugin never imports legacy pins, grants,
setup history, template provenance, tasks, or project metadata. Create a new
workspace from the plugin-contributed Reaper Song blueprint for the supported
full-parity path. A manual capability attachment is fresh plugin state, not a
migration.

For a sandboxed disposable Ori demo that should use the real user's REAPER
configuration, launch Ori with `REAPER_PLUGIN_HOME=/absolute/user/home`; this is
an operator environment setting, never manifest/browser/workspace input.

## Helper CLI

The binary also handles the file/registration bits that are awkward in shell:

```bash
# Build
cd /path/to/ori/plugins/reaper-plugin
make build            # or: go build -o bin/reaper-plugin ./cmd/reaper-plugin

# Use
./bin/reaper-plugin --help
./bin/reaper-plugin port                              # resolve the Web Remote port
./bin/reaper-plugin status                            # is REAPER running?
./bin/reaper-plugin tracks                            # current project's tracks
./bin/reaper-plugin register-script --script foo.lua  # give a script a command ID
./bin/reaper-plugin register-all                      # register every script
./bin/reaper-plugin clean-scripts                     # prune stale reaper-kb.ini entries
```

## Environment Variables

- `REAPER_SCRIPTS_DIR` override scripts directory
- `REAPER_WEB_REMOTE_PORT` override web remote port (otherwise auto-detect from `reaper.ini`)
- `REAPER_MARKETPLACE_URL` marketplace URL shown by marketplace operations
- `REAPER_PLUGIN_HOME` operator-only private-service home override for isolated demos

## Skills

Ready-made agent skills live in [`skills/`](skills/):

- [`reaper-web-remote`](skills/reaper-web-remote/SKILL.md) — the core Web Remote
  playbook (port discovery, transport/track reads, running command IDs).
- [`reaper-session-setup`](skills/reaper-session-setup/SKILL.md) — "set up a
  session, name and arm my tracks."
- [`reaper-project-tidy`](skills/reaper-project-tidy/SKILL.md) — survey
  track names, order, groups, colors and markers, review every row, and apply only
  checked changes as one undo step.

The same `SKILL.md` files work across Ori, Claude, and Codex; see
[`skills/README.md`](skills/README.md) for install instructions.
