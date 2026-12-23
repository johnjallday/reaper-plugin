-- Findings-first live probe for Project Tidy groups.
--
-- One trigger does everything. The script opens its own new project tab, works
-- and renders only there, closes that tab and selects the tab that was in
-- front. Every step checks that its own tab is still the current one and stops
-- if it is not. It never saves, edits, renders or undoes anything in another
-- tab; tabs_before and tabs_after in the result are the proof.
--
-- run-live-probe.sh fills in the folder below. It holds the source audio on
-- entry, and the renders, the sample projects and result.json on exit.
-- compare.py turns the renders into differences.
local WORK = "@@WORK@@"

local NEW_TAB, CLOSE_TAB, RENDER, VOLUME_ENVELOPE = 40859, 40860, 42230, 40406
local LENGTH = 0.25
local FLOAT64_WAV = "ZXZhd0AAAA==" -- "evaw", then 64 for 64-bit float samples

local result = {cases = {}, errors = {}}
local spike, original
local render_channels = 2

-- JSON -----------------------------------------------------------------------

local function encode(value)
  local kind = type(value)
  if kind == "nil" then return "null" end
  if kind == "boolean" then return tostring(value) end
  if kind == "number" then
    if value ~= value or value == math.huge or value == -math.huge then return "null" end
    if value == math.floor(value) and math.abs(value) < 1e15 then return string.format("%d", value) end
    return string.format("%.17g", value)
  end
  if kind == "string" then
    return '"' .. value:gsub('[%z\1-\31\\"]', function(c)
      return string.format("\\u%04x", string.byte(c))
    end) .. '"'
  end
  local parts = {}
  if #value > 0 or next(value) == nil then
    for index = 1, #value do parts[index] = encode(value[index]) end
    return "[" .. table.concat(parts, ",") .. "]"
  end
  local keys = {}
  for key in pairs(value) do keys[#keys + 1] = key end
  table.sort(keys)
  for _, key in ipairs(keys) do parts[#parts + 1] = encode(key) .. ":" .. encode(value[key]) end
  return "{" .. table.concat(parts, ",") .. "}"
end

local function write_result(name)
  local path = WORK .. "/" .. name
  local file = assert(io.open(path .. ".tmp", "wb"))
  assert(file:write(encode(result), "\n"))
  assert(file:close())
  assert(os.rename(path .. ".tmp", path))
end

-- Tabs -----------------------------------------------------------------------

local function each_tab(visit)
  local index = 0
  while true do
    local project, path = reaper.EnumProjects(index, "")
    if not project then return end
    visit(project, path or "", index)
    index = index + 1
  end
end

local function tab_facts()
  local tabs = {}
  each_tab(function(project, _, index)
    tabs[#tabs + 1] = {
      index = index,
      tracks = reaper.CountTracks(project),
      changes = reaper.GetProjectStateChangeCount(project),
      dirty = reaper.IsProjectDirty(project),
      undo = reaper.Undo_CanUndo2(project) or "",
    }
  end)
  return tabs
end

local function require_spike_tab()
  if not spike or reaper.EnumProjects(-1, "") ~= spike then
    error("the probe's own tab is not the current tab", 0)
  end
end

-- Tracks ---------------------------------------------------------------------

local function get(track, key) return reaper.GetMediaTrackInfo_Value(track, key) end
local function set(track, key, value)
  if not reaper.SetMediaTrackInfo_Value(track, key, value) then error("REAPER refused " .. key, 0) end
end

local function name_of(track)
  local _, name = reaper.GetTrackName(track, "")
  return name
end

local function set_name(track, name) reaper.GetSetMediaTrackInfo_String(track, "P_NAME", name, true) end

local function tracks()
  local list = {}
  for index = 0, reaper.CountTracks(spike) - 1 do list[#list + 1] = reaper.GetTrack(spike, index) end
  return list
end

local function snapshot()
  local rows = {}
  for index, track in ipairs(tracks()) do
    local parent = reaper.GetParentTrack(track)
    rows[index] = {
      guid = reaper.GetTrackGUID(track), name = name_of(track), depth = get(track, "I_FOLDERDEPTH"),
      parent = parent and name_of(parent) or "", selected = reaper.IsTrackSelected(track),
      color = get(track, "I_CUSTOMCOLOR"),
    }
  end
  return rows
end

-- "Name:depth<parent" for each track, which is all a case needs to show.
local function shape()
  local parts = {}
  for index, row in ipairs(snapshot()) do
    parts[index] = row.name .. ":" .. string.format("%d", row.depth) .. (row.parent ~= "" and "<" .. row.parent or "")
  end
  return table.concat(parts, " ")
end

local function add_audio(track, file)
  local item = reaper.AddMediaItemToTrack(track)
  local take = reaper.AddTakeToMediaItem(item)
  reaper.SetMediaItemTake_Source(take, reaper.PCM_Source_CreateFromFile(WORK .. "/" .. file))
  reaper.SetMediaItemInfo_Value(item, "D_POSITION", 0)
  reaper.SetMediaItemInfo_Value(item, "D_LENGTH", LENGTH)
end

local function add_track(name, depth, file)
  local index = reaper.CountTracks(spike)
  reaper.InsertTrackAtIndex(index, false)
  local track = reaper.GetTrack(spike, index)
  set_name(track, name)
  if depth ~= 0 then set(track, "I_FOLDERDEPTH", depth) end
  if file then add_audio(track, file) end
  return track
end

local function clear_tracks()
  for index = reaper.CountTracks(spike) - 1, 0, -1 do
    reaper.DeleteTrack(reaper.GetTrack(spike, index))
  end
end

-- Everything a rule about a neutral group could read, on one track.
local VALUES = {
  "B_MUTE", "B_PHASE", "B_SOLO_DEFEAT", "I_SOLO", "I_FXEN", "I_NCHAN", "I_AUTOMODE", "D_VOL", "D_PAN", "D_WIDTH",
  "D_DUALPANL", "D_DUALPANR", "I_PANMODE", "D_PANLAW", "I_PANLAW_FLAGS", "B_MAINSEND", "C_MAINSEND_OFFS",
  "C_MAINSEND_NCH", "I_PLAY_OFFSET_FLAG", "D_PLAY_OFFSET", "I_PERFFLAGS", "I_RECARM", "I_RECMON", "I_FOLDERDEPTH",
}
local MEMBERSHIPS = {
  "VOLUME_VCA_FOLLOW", "VOLUME_VCA_LEAD", "VOLUME_FOLLOW", "MUTE_FOLLOW", "SOLO_FOLLOW", "PAN_FOLLOW",
}

local function facts(track)
  local found = {values = {}, memberships = {}}
  for _, key in ipairs(VALUES) do found.values[key] = get(track, key) end
  for _, key in ipairs(MEMBERSHIPS) do
    found.memberships[key] = reaper.GetSetTrackGroupMembership(track, key, 0, 0)
  end
  found.effects = reaper.TrackFX_GetCount(track)
  found.input_effects = reaper.TrackFX_GetRecCount(track)
  found.envelopes = reaper.CountTrackEnvelopes(track)
  found.sends = reaper.GetTrackNumSends(track, 0)
  found.receives = reaper.GetTrackNumSends(track, -1)
  found.hardware = reaper.GetTrackNumSends(track, 1)
  local ok, volume, pan = reaper.GetTrackUIVolPan(track)
  found.shown = {ok = ok, volume = volume, pan = pan}
  return found
end

-- Moves ----------------------------------------------------------------------

local function index_of(track) return math.floor(get(track, "IP_TRACKNUMBER")) - 1 end

-- before is a track, or a place counted from zero.
local function move_before(track, before, mode)
  reaper.SetOnlyTrackSelected(track)
  local index = type(before) == "number" and before or index_of(before)
  if not reaper.ReorderSelectedTracks(index, mode or 0) then error("REAPER refused a move", 0) end
end

-- A new group, by hand: the empty track goes in the first member's slot, the
-- members are put behind it, and only then the depths open and close it.
local function group_by_depths(members, name)
  local index = index_of(members[1])
  reaper.InsertTrackAtIndex(index, false)
  local group = reaper.GetTrack(spike, index)
  set_name(group, name)
  for position, member in ipairs(members) do
    if index_of(member) ~= index + position then move_before(member, index + position, 0) end
  end
  local last = members[#members]
  local last_depth = get(last, "I_FOLDERDEPTH")
  set(group, "I_FOLDERDEPTH", 1)
  set(last, "I_FOLDERDEPTH", last_depth - 1)
  return group
end

-- The same group, leaving the depths to REAPER.
local function group_by_reaper(members, name)
  local index = index_of(members[1])
  reaper.InsertTrackAtIndex(index, false)
  local group = reaper.GetTrack(spike, index)
  set_name(group, name)
  reaper.SetOnlyTrackSelected(members[1])
  for _, member in ipairs(members) do reaper.SetTrackSelected(member, true) end
  if not reaper.ReorderSelectedTracks(index + 1, 1) then error("REAPER refused a move", 0) end
  return group
end

-- Rendering ------------------------------------------------------------------

local function render(name)
  require_spike_tab()
  local function number(key, value) reaper.GetSetProjectInfo(spike, key, value, true) end
  local function text(key, value) reaper.GetSetProjectInfo_String(spike, key, value, true) end
  number("RENDER_SETTINGS", 0)
  number("RENDER_BOUNDSFLAG", 0)
  number("RENDER_STARTPOS", 0)
  number("RENDER_ENDPOS", LENGTH)
  number("RENDER_TAILFLAG", 0)
  number("RENDER_CHANNELS", render_channels)
  number("RENDER_SRATE", 48000)
  number("RENDER_ADDTOPROJ", 0)
  number("RENDER_DITHER", 0)
  number("RENDER_NORMALIZE", 0)
  text("RENDER_FILE", WORK .. "/renders")
  text("RENDER_PATTERN", name)
  text("RENDER_FORMAT", FLOAT64_WAV)
  -- Nothing is rendered unless REAPER says it goes into the probe's folder.
  local _, target = reaper.GetSetProjectInfo_String(spike, "RENDER_TARGETS", "", false)
  target = target or ""
  if target:sub(1, #WORK + 1) ~= WORK .. "/" or target:find(";", 1, true) or not target:find(name, 1, true) then
    error("the render would go to '" .. target .. "'", 0)
  end
  local exists = io.open(target, "rb")
  if exists then exists:close(); error("the render " .. name .. " is already there", 0) end
  reaper.Main_OnCommand(RENDER, 0)
  local file = io.open(target, "rb")
  if not file then error("the render " .. name .. " is missing", 0) end
  file:close()
  return target:match("[^/]*$")
end

-- Cases ----------------------------------------------------------------------
-- Every case starts from an empty tab. The scene is a group G with two tracks,
-- a loose track L to move in, a loose track O, a loose track X to route to, and
-- a second, neutral group H.

local cases = {}
local function case(name, run) cases[#cases + 1] = {name = name, run = run} end

local function scene()
  local s = {}
  s.X = add_track("X", 0)
  s.G = add_track("G", 1)
  s.C1 = add_track("C1", 0, "a.wav")
  s.C2 = add_track("C2", -1, "b.wav")
  s.L = add_track("L", 0, "c.wav")
  s.O = add_track("O", 0, "d.wav")
  s.H = add_track("H", 1)
  s.D = add_track("D", -1, "e.wav")
  return s
end

-- in: L joins G. across: C1 leaves G for H.
local function setting(name, prepare)
  case(name, function(step)
    local s = scene()
    if prepare then prepare(s) end
    step.group = facts(s.G)
    step.loose = facts(s.L)
    step.renders = {before = render(name .. "-before")}
    move_before(s.L, s.C2)
    step.shape_in = shape()
    step.renders["in"] = render(name .. "-in")
    move_before(s.C1, s.D)
    step.shape_across = shape()
    step.renders.across = render(name .. "-across")
  end)
end

local function on(key, value) return function(s) set(s.G, key, value) end end

local function add_gain_effect(track, input)
  local index = reaper.TrackFX_AddByName(track, "JS: Volume Adjustment", input or false, -1)
  if index < 0 then index = reaper.TrackFX_AddByName(track, "JS: utility/volume", input or false, -1) end
  if index < 0 then error("the gain effect is not available", 0) end
  reaper.TrackFX_SetParam(track, input and 0x1000000 + index % 0x1000000 or index, 0, -6)
  return index
end

local function add_volume_envelope(track, gain)
  reaper.SetOnlyTrackSelected(track)
  reaper.Main_OnCommand(VOLUME_ENVELOPE, 0)
  local envelope = reaper.GetTrackEnvelopeByName(track, "Volume")
  if not envelope then error("no volume envelope", 0) end
  local value = reaper.ScaleToEnvelopeMode(reaper.GetEnvelopeScalingMode(envelope), gain)
  reaper.DeleteEnvelopePointRange(envelope, -1, 1000)
  reaper.InsertEnvelopePoint(envelope, 0, value, 0, 0, false, true)
  reaper.Envelope_SortPoints(envelope)
end

-- The same project rendered twice: how far apart two equal renders can be.
case("repeat", function(step)
  scene()
  step.renders = {before = render("repeat-before"), again = render("repeat-again")}
end)

setting("neutral", nil)
setting("own-audio", function(s) add_audio(s.G, "f.wav") end)
setting("effect", function(s) add_gain_effect(s.G) end)
setting("effect-bypassed", function(s) reaper.TrackFX_SetEnabled(s.G, add_gain_effect(s.G), false) end)
setting("effect-offline", function(s) reaper.TrackFX_SetOffline(s.G, add_gain_effect(s.G), true) end)
setting("effects-off", function(s) add_gain_effect(s.G); set(s.G, "I_FXEN", 0) end)
setting("input-effect", function(s) add_gain_effect(s.G, true) end)
setting("fader", on("D_VOL", 0.5))
setting("pan", on("D_PAN", 0.5))
setting("mute", on("B_MUTE", 1))
setting("phase", on("B_PHASE", 1))
setting("width", function(s) set(s.G, "I_PANMODE", 5); set(s.G, "D_WIDTH", 0.5) end)
setting("panmode-classic", on("I_PANMODE", 0))
setting("panmode-stereo-full", function(s) set(s.G, "I_PANMODE", 5); set(s.G, "D_WIDTH", 1) end)
setting("panmode-dual-default", on("I_PANMODE", 6))
setting("panmode-dual-moved", function(s) set(s.G, "I_PANMODE", 6); set(s.G, "D_DUALPANL", 0) end)
-- A value left behind by a pan mode that is not in use.
setting("width-unused", function(s) set(s.G, "I_PANMODE", 3); set(s.G, "D_WIDTH", 0.5) end)
setting("panlaw-own-0", on("D_PANLAW", 1))
setting("panlaw-own-minus3", on("D_PANLAW", 0.70710678118654757))
setting("panlaw-own-minus3-compensated", on("D_PANLAW", 1.4142135623730951))
setting("no-master-send", on("B_MAINSEND", 0))
setting("master-send-offset", on("C_MAINSEND_OFFS", 2))
setting("master-send-one-channel", on("C_MAINSEND_NCH", 1))
setting("four-channels", on("I_NCHAN", 4))
setting("play-offset", on("D_PLAY_OFFSET", 0.01))
setting("solo-group", on("I_SOLO", 1))
setting("solo-other", function(s) set(s.O, "I_SOLO", 1) end)
setting("solo-inside", function(s) set(s.C2, "I_SOLO", 1) end)
setting("solo-moved", function(s) set(s.L, "I_SOLO", 1); set(s.C1, "I_SOLO", 1) end)
setting("solo-defeat-moved", function(s)
  set(s.O, "I_SOLO", 1)
  set(s.L, "B_SOLO_DEFEAT", 1)
  set(s.C1, "B_SOLO_DEFEAT", 1)
end)
setting("solo-defeat-group", function(s) set(s.O, "I_SOLO", 1); set(s.G, "B_SOLO_DEFEAT", 1) end)
setting("send", function(s) reaper.CreateTrackSend(s.G, s.X) end)
setting("receive", function(s) reaper.CreateTrackSend(s.O, s.G) end)
setting("receive-from-moved", function(s) reaper.CreateTrackSend(s.L, s.G) end)
setting("hardware-output", function(s) reaper.CreateTrackSend(s.G, nil) end)
setting("envelope", function(s) add_volume_envelope(s.G, 0.5) end)
setting("envelope-flat", function(s) add_volume_envelope(s.G, 1) end)
setting("vca", function(s)
  reaper.GetSetTrackGroupMembership(s.X, "VOLUME_VCA_LEAD", 1, 1)
  reaper.GetSetTrackGroupMembership(s.G, "VOLUME_VCA_FOLLOW", 1, 1)
  set(s.X, "D_VOL", 0.5)
end)

-- What the moved track itself may carry through a neutral group.
setting("moved-carries", function(s)
  set(s.L, "D_VOL", 0.4)
  set(s.L, "D_PAN", -0.3)
  set(s.L, "B_PHASE", 1)
  add_gain_effect(s.L)
  reaper.CreateTrackSend(s.L, s.X)
  add_volume_envelope(s.L, 0.7)
end)

local function wide_master()
  set(reaper.GetMasterTrack(spike), "I_NCHAN", 4)
  render_channels = 4
end

local function wide(master_is_wide, group_channels)
  return function(s)
    if master_is_wide then wide_master() end
    set(s.L, "I_NCHAN", 4)
    reaper.DeleteTrackMediaItem(s.L, reaper.GetTrackMediaItem(s.L, 0))
    add_audio(s.L, "wide.wav")
    if group_channels then set(s.G, "I_NCHAN", group_channels) end
  end
end
setting("wide-moved", wide(false))
setting("wide-moved-wide-master", wide(true))
setting("wide-moved-wide-master-wide-group", wide(true, 4))
setting("offset-moved", function(s) set(s.L, "C_MAINSEND_OFFS", 2) end)
setting("offset-moved-wide-master", function(s) wide_master(); set(s.L, "C_MAINSEND_OFFS", 2) end)
setting("one-channel-moved", function(s) set(s.L, "C_MAINSEND_NCH", 1) end)

-- Group G inside a neutral group.
case("nested", function(step)
  add_track("P", 1)
  add_track("G", 1)
  local inside = add_track("C", -2, "a.wav")
  local loose = add_track("L", 0, "b.wav")
  step.shape_before = shape()
  step.renders = {before = render("nested-before")}
  move_before(loose, inside)
  step.shape_in = shape()
  step.renders["in"] = render("nested-in")
end)

-- A new group, both ways, for tracks beside each other, apart, around other
-- groups, and at the end of the project.
local LAYOUTS = {
  {"together", {{"A", 0, "a.wav"}, {"D1", 0, "b.wav"}, {"D2", 0, "c.wav"}, {"Z", 0, "d.wav"}}},
  {"apart", {{"D1", 0, "a.wav"}, {"A", 0, "b.wav"}, {"D2", 0, "c.wav"}, {"B", 0, "d.wav"}, {"D3", 0, "e.wav"}}},
  {"around", {
    {"K", 1}, {"K1", -1, "a.wav"}, {"D1", 0, "b.wav"}, {"M", 1}, {"M1", 1}, {"M2", -2, "c.wav"}, {"D2", 0, "d.wav"},
    {"N", 1}, {"N1", -1, "e.wav"},
  }},
  {"end", {{"K", 1}, {"K1", -1, "a.wav"}, {"D1", 0, "b.wav"}, {"D2", 0, "c.wav"}}},
}
for _, make in ipairs({{"depths", group_by_depths}, {"reaper", group_by_reaper}}) do
  for _, layout in ipairs(LAYOUTS) do
    local name = "new-" .. make[1] .. "-" .. layout[1]
    case(name, function(step)
      local members = {}
      for _, row in ipairs(layout[2]) do
        local track = add_track(row[1], row[2], row[3])
        if row[1]:match("^D%d") then members[#members + 1] = track end
      end
      step.shape_before = shape()
      step.renders = {before = render(name .. "-before")}
      step.group = facts(make[2](members, "Drums"))
      step.shape_in = shape()
      step.renders["in"] = render(name .. "-in")
    end)
  end
end

-- A new group for tracks that carry something: solo defeat, more channels.
case("new-solo-defeat", function(step)
  local first, second = add_track("D1", 0, "a.wav"), add_track("D2", 0, "b.wav")
  set(add_track("O", 0, "c.wav"), "I_SOLO", 1)
  set(first, "B_SOLO_DEFEAT", 1)
  step.renders = {before = render("new-solo-defeat-before")}
  group_by_depths({first, second}, "Drums")
  step.renders["in"] = render("new-solo-defeat-in")
end)
case("new-wide", function(step)
  local first, second = add_track("D1", 0, "wide.wav"), add_track("D2", 0, "b.wav")
  set(first, "I_NCHAN", 4)
  wide_master()
  step.renders = {before = render("new-wide-before")}
  local group = group_by_depths({first, second}, "Drums")
  step.group = facts(group)
  step.renders["in"] = render("new-wide-in")
  set(group, "I_NCHAN", 4)
  step.renders.widened = render("new-wide-widened")
end)

-- Everything Tidy would do, in one undo block, and one Undo.
case("one-undo", function(step)
  local s = scene()
  local list = tracks()
  reaper.SetOnlyTrackSelected(s.O)
  reaper.SetTrackSelected(s.C1, true)
  step.renders = {before = render("one-undo-before")}
  -- The point one Undo has to come back to.
  reaper.Undo_OnStateChange2(spike, "Probe: baseline")
  step.before = snapshot()
  local changes = reaper.GetProjectStateChangeCount(spike)
  local selected = {}
  for index, track in ipairs(list) do selected[index] = reaper.IsTrackSelected(track) end
  local red = reaper.ColorToNative(220, 68, 64) + 0x1000000
  reaper.Undo_BeginBlock2(spike)
  reaper.PreventUIRefresh(1)
  local ok, failure = pcall(function()
    set_name(s.L, "Kick In")
    set(s.L, "I_CUSTOMCOLOR", red)
    local group = group_by_depths({s.L, s.O}, "Drums")
    set(group, "I_CUSTOMCOLOR", red)
    move_before(s.C1, s.D)
    move_before(group, s.X)
    for index, track in ipairs(list) do reaper.SetTrackSelected(track, selected[index]) end
  end)
  reaper.PreventUIRefresh(-1)
  reaper.Undo_EndBlock2(spike, "Ori: tidy project", -1)
  if not ok then error(failure, 0) end
  step.changes = {changes, reaper.GetProjectStateChangeCount(spike)}
  step.after = snapshot()
  step.shape_in = shape()
  step.undo_label = reaper.Undo_CanUndo2(spike) or ""
  step.renders["in"] = render("one-undo-in")
  step.undo_label_after_render = reaper.Undo_CanUndo2(spike) or ""
  step.undo_returned = reaper.Undo_DoUndo2(spike)
  step.undone = snapshot()
  step.undo_label_after = reaper.Undo_CanUndo2(spike) or ""
  step.renders.undone = render("one-undo-undone")
end)

-- What REAPER leaves when a group's last, or only, track moves out, and when a
-- track joins at the end of a group.
case("leaving", function(step)
  local function layout(rows)
    clear_tracks()
    local found = {}
    for _, row in ipairs(rows) do found[row[1]] = add_track(row[1], row[2], row[3]) end
    return found
  end
  step.shapes, step.renders = {}, {}
  local s = layout({
    {"G", 1}, {"C1", 0, "a.wav"}, {"C2", -1, "b.wav"}, {"A", 0, "c.wav"}, {"H", 1}, {"D", -1, "d.wav"},
  })
  move_before(s.C2, s.D)
  step.shapes.last = shape()

  local only = {{"G", 1}, {"C1", -1, "a.wav"}, {"A", 0, "c.wav"}, {"H", 1}, {"D", -1, "d.wav"}}
  s = layout(only)
  step.renders.before = render("leaving-before")
  move_before(s.C1, s.D)
  step.shapes.only = shape()
  step.renders.only = render("leaving-only")

  -- The only track of the group that ends the project.
  s = layout({{"H", 1}, {"D", -1, "d.wav"}, {"A", 0, "c.wav"}, {"G", 1}, {"C1", -1, "a.wav"}})
  move_before(s.C1, s.D)
  step.shapes.only_at_end = shape()

  -- The only track of a group inside another group.
  s = layout({
    {"P", 1}, {"P1", 0, "b.wav"}, {"G", 1}, {"C1", -2, "a.wav"}, {"A", 0, "c.wav"}, {"H", 1}, {"D", -1, "d.wav"},
  })
  move_before(s.C1, s.D)
  step.shapes.only_nested = shape()

  s = layout({{"G", 1}, {"C1", -1, "a.wav"}, {"A", 0, "c.wav"}, {"L", 0, "d.wav"}})
  move_before(s.L, s.A, 2)
  step.shapes.joined_at_end = shape()

  -- Back into a group that was left with no track.
  s = layout(only)
  move_before(s.C1, s.D)
  move_before(s.C1, s.A, 1)
  step.shapes.rejoined = shape()
end)

-- The reads a survey needs, over 300 tracks.
case("reading", function(step)
  reaper.PreventUIRefresh(1)
  for index = 1, 300 do add_track("Track name " .. index, 0) end
  reaper.PreventUIRefresh(-1)
  local before = reaper.GetProjectStateChangeCount(spike)
  local started = reaper.time_precise()
  for _, track in ipairs(tracks()) do facts(track) end
  step.seconds = reaper.time_precise() - started
  step.changes = {before, reaper.GetProjectStateChangeCount(spike)}
end)

-- A project-wide pan law. It can only be set in the project file.
local function panlaw_readings()
  local readings = {}
  for _, key in ipairs({"panlaw", "panmode", "panlawflags", "projmasterpanlaw"}) do
    local ok, value = reaper.get_config_var_string(key)
    readings["config " .. key] = {ok = ok, value = value}
  end
  for _, key in ipairs({"PANLAW", "PROJECT_PANLAW", "PANMODE"}) do
    readings["info " .. key] = {value = reaper.GetSetProjectInfo(spike, key, 0, false)}
  end
  return readings
end

for _, law in ipairs({
  {"0", "1"}, {"minus3", "0.70710678118655"}, {"minus3-compensated", "1.4142135623731"}, {"minus6", "0.5"},
}) do
  local name = "project-panlaw-" .. law[1]
  case(name, function(step)
    scene()
    local plain, changed = WORK .. "/" .. name .. "-plain.RPP", WORK .. "/" .. name .. ".RPP"
    reaper.Main_SaveProjectEx(spike, plain, 0)
    local file = assert(io.open(plain, "rb"))
    local body = file:read("*a")
    file:close()
    local replaced
    body, replaced = body:gsub("(\n  PANLAW )[^\r\n]*", "%1" .. law[2], 1)
    if replaced ~= 1 then error("no PANLAW line in the project file", 0) end
    file = assert(io.open(changed, "wb"))
    assert(file:write(body))
    file:close()
    require_spike_tab()
    reaper.Main_openProject("noprompt:" .. changed)
    local current, path = reaper.EnumProjects(-1, "")
    if path ~= changed or current == original then error("the project with a pan law did not open", 0) end
    spike = current
    step.readings = panlaw_readings()
    local s = {}
    for _, track in ipairs(tracks()) do s[name_of(track)] = track end
    step.group = facts(s.G)
    step.renders = {before = render(name .. "-before")}
    move_before(s.L, s.C2)
    step.renders["in"] = render(name .. "-in")
    move_before(s.L, s.O)
    step.renders.back = render(name .. "-back")
    local group = group_by_depths({s.L, s.O}, "Drums")
    step.renders.new = render(name .. "-new")
    set(group, "D_PANLAW", 1)
    step.renders.new_with_own_law = render(name .. "-newlaw")
    step.shape_new = shape()
  end)
end

-- Closing --------------------------------------------------------------------

local function close_spike()
  -- Loading a saved sample over the tab leaves it clean, so closing it asks
  -- nothing. Anything unexpected leaves the tab open instead of closing it.
  require_spike_tab()
  local sample = WORK .. "/sample.RPP"
  reaper.Main_openProject("noprompt:" .. sample)
  local current, path = reaper.EnumProjects(-1, "")
  if path ~= sample or current == original or reaper.IsProjectDirty(current) ~= 0 then
    error("the probe's tab could not be cleaned, so it was left open", 0)
  end
  spike = current
  reaper.Main_OnCommand(CLOSE_TAB, 0)
end

local function config(name)
  local _, value = reaper.get_config_var_string(name)
  return value or ""
end

local function finish()
  if spike then
    local ok, failure = pcall(close_spike)
    if not ok then result.errors[#result.errors + 1] = "close: " .. tostring(failure) end
  end
  local still_open = false
  each_tab(function(project) if project == original then still_open = true end end)
  if still_open then reaper.SelectProjectInstance(original) end
  result.original_selected = reaper.EnumProjects(-1, "") == original
  result.tabs_after = tab_facts()
  result.render_close_setting[2] = config("renderclosewhendone")
  write_result("result.json")
end

local function run_case(index)
  local current = cases[index]
  if not current then finish(); return end
  local step = {}
  local ok, failure = pcall(function()
    require_spike_tab()
    clear_tracks()
    set(reaper.GetMasterTrack(spike), "I_NCHAN", 2)
    render_channels = 2
    current.run(step)
  end)
  -- One case that fails does not stop the others, unless the tab was lost.
  if not ok then step.error = tostring(failure) end
  result.cases[#result.cases + 1] = {name = current.name, step = step}
  write_result("progress.json")
  if reaper.EnumProjects(-1, "") ~= spike then
    result.errors[#result.errors + 1] = current.name .. ": the probe's tab is not in front any more, so it was left open"
    spike = nil
    finish()
    return
  end
  reaper.defer(function() run_case(index + 1) end)
end

original = reaper.EnumProjects(-1, "")
each_tab(function(project)
  if reaper.GetPlayStateEx(project) ~= 0 then error("REAPER is playing or recording; nothing was done", 0) end
end)
result.reaper_version = reaper.GetAppVersion()
result.tabs_before = tab_facts()
result.render_close_setting = {config("renderclosewhendone")}
reaper.Main_OnCommand(NEW_TAB, 0)
spike = reaper.EnumProjects(-1, "")
if not spike or spike == original or reaper.CountTracks(spike) ~= 0 then
  local opened = spike
  spike = nil
  -- A project template can fill a new tab. That tab is left for the person.
  if opened and opened ~= original then reaper.SelectProjectInstance(original) end
  error("a new empty project tab was not available; nothing was changed", 0)
end
-- The rest runs after the runner has closed its own undo block, in this tab.
reaper.defer(function()
  local ok, failure = pcall(function()
    require_spike_tab()
    scene()
    reaper.Main_SaveProjectEx(spike, WORK .. "/sample.RPP", 0)
  end)
  if not ok then
    result.errors[#result.errors + 1] = "sample: " .. tostring(failure)
    finish()
    return
  end
  run_case(1)
end)
