#!/usr/bin/env python3
"""The files of live-tidy-group-smoke.sh.

live_tidy_group.py project <folder>       a project with three loose tracks
live_tidy_group.py render <folder> <name> the Lua that renders it
live_tidy_group.py plan <folder> <plan>   the plan that groups two of them
live_tidy_group.py check <folder>         the result, the tracks and the renders
"""

import importlib.util
import json
import os
import sys
from pathlib import Path

SPIKE = Path(__file__).parent / "spikes" / "reaper-track-group" / "compare.py"
SAME = 1e-9
VOX, KICK, SNARE = (f"{{0000000{number}-0000-4000-8000-000000000000}}" for number in (1, 2, 3))


def spike():
    sys.dont_write_bytecode = True
    spec = importlib.util.spec_from_file_location("compare", SPIKE)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def project(folder: Path) -> None:
    for old in folder.glob("*.wav"):
        old.unlink()
    spike().write_sources(folder)
    # A pan law away from 0 dB, which lowers everything in a group that keeps
    # the project's own.
    lines = ['<REAPER_PROJECT 0.1 "7.86" 0', "  PANLAW 0.5", "  PANMODE 3", "  SAMPLERATE 48000 1 0"]
    for guid, name, source in ((VOX, "Vox", "a"), (KICK, "Kick", "b"), (SNARE, "Snare", "c")):
        lines += [
            f"  <TRACK {guid}", f'    NAME "{name}"', "    VOLPAN 0.8 0.2 -1 -1 1", "    NCHAN 2", f"    TRACKID {guid}",
            "    <ITEM", "      POSITION 0", "      LENGTH 0.25", "      FADEIN 0 0 0", "      FADEOUT 0 0 0",
            "      <SOURCE WAVE", f'        FILE "{source}.wav"', "      >", "    >", "  >",
        ]
    (folder / "group.RPP").write_text("\n".join([*lines, ">", ""]))


def render(folder: Path, name: str) -> None:
    (folder / "render.lua").write_text(f"""local folder, name = "{folder}", "{name}"
local project = reaper.EnumProjects(-1, "")
for key, value in pairs({{
  RENDER_SETTINGS = 0, RENDER_BOUNDSFLAG = 0, RENDER_STARTPOS = 0, RENDER_ENDPOS = 0.25, RENDER_TAILFLAG = 0,
  RENDER_CHANNELS = 2, RENDER_SRATE = 48000, RENDER_ADDTOPROJ = 0, RENDER_DITHER = 0, RENDER_NORMALIZE = 0,
}}) do reaper.GetSetProjectInfo(project, key, value, true) end
reaper.GetSetProjectInfo_String(project, "RENDER_FILE", folder, true)
reaper.GetSetProjectInfo_String(project, "RENDER_PATTERN", "render-" .. name, true)
reaper.GetSetProjectInfo_String(project, "RENDER_FORMAT", "ZXZhd0AAAA==", true)
local _, target = reaper.GetSetProjectInfo_String(project, "RENDER_TARGETS", "", false)
if target ~= folder .. "/render-" .. name .. ".wav" then error("the render would go to '" .. tostring(target) .. "'", 0) end
reaper.Main_OnCommand(42230, 0)
""")


def plan(folder: Path, target: Path) -> None:
    state = json.loads((folder / "before.json").read_text())
    assert [track["guid"] for track in state["tracks"]] == [VOX, KICK, SNARE], "another project is open"
    assert state["project"]["master_channels"] == 2 and not state["project"]["soloed"]
    red = {"red": 220, "green": 68, "blue": 64}

    def row(name: str, guid: str) -> dict:
        return {
            "id": f"track-{name.lower()}", "verb": "tidy_track", "payload": {"move": True}, "reason": "live check",
            "target": {"track_guid": guid, "snapshot_name": name},
        }

    document = {
        "schema_version": 3,
        "plan_id": "live-tidy-group",
        "inspected_project": {key: state["project"][key] for key in ("name", "path", "project_change_count")},
        "track_order": {
            "current": [{"guid": guid, "folder_depth": 0} for guid in (VOX, KICK, SNARE)],
            "proposed": ["group-drums", KICK, SNARE, VOX],
            "movable": [VOX, KICK, SNARE],
            "groups": ["group-drums"],
        },
        "items": [
            {
                "id": "group-drums", "verb": "group_tracks", "target": {}, "reason": "live check",
                "payload": {"new_name": "Drums", "color": red, "tracks": [KICK, SNARE]},
            },
            row("Vox", VOX), row("Kick", KICK), row("Snare", SNARE),
        ],
    }
    staged = target.with_name(".plan-live-group")
    staged.write_text(json.dumps(document))
    staged.chmod(0o600)
    os.replace(staged, target)


def check(folder: Path) -> None:
    result = json.loads((folder / "apply_result.json").read_text())
    assert result["order"] == {"status": "applied"}, result["order"]
    assert [item["status"] for item in result["items"]] == ["applied"] * 4, result["items"]
    before, grouped, undone = (json.loads((folder / f"{name}.json").read_text()) for name in ("before", "grouped", "undone"))
    group = grouped["tracks"][0]
    assert [(track["name"], track["folder_depth"]) for track in grouped["tracks"]] == [
        ("Drums", 1), ("Kick", 0), ("Snare", -1), ("Vox", 0),
    ], grouped["tracks"]
    assert group["sound_changes"] == [] and group["fx_count"] == 0 and group["color"] == {"red": 220, "green": 68, "blue": 64}
    assert undone["tracks"] == before["tracks"], "one undo did not bring the tracks back"
    found = spike().compare(folder / "render-before.wav", folder / "render-grouped.wav")
    print(json.dumps(found))
    assert found["peak"] > 0.01, "the render is silent"
    assert found.get("largest_difference", 1) <= SAME, "the group changed the render"


if __name__ == "__main__":
    command, folder = sys.argv[1], Path(sys.argv[2])
    if command == "project":
        project(folder)
    elif command == "render":
        render(folder, sys.argv[3])
    elif command == "plan":
        plan(folder, Path(sys.argv[3]))
    elif command == "check":
        check(folder)
    else:
        sys.exit(__doc__)
