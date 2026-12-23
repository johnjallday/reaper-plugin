-- A small stand-in for REAPER, for tidy_lua_test.go: the real runner, inspector
-- and applier run against it. It reads one line of Lua at a time, runs it and
-- answers with one line. Track moves keep every group, as the live probe in
-- scripts/spikes/reaper-track-order found, and groups are made and left as the
-- one in scripts/spikes/reaper-track-group found; that part is not proof of its
-- own.

local project = {tracks = {}, path = "", changes = 1, undo = {}}
local counter, open_undo = 0, nil
local master = {values = {I_NCHAN = 2}}
local config = {panlaw = "1", panmode = "3", panlawflags = "3"}

-- What REAPER reports for a new track. new_track_values is what the next inserted
-- track gets on top, for a REAPER that does not leave it neutral.
local new_track_values = {}
local function defaults()
  return {
    D_VOL = 1, D_PAN = 0, D_WIDTH = 1, D_DUALPANL = -1, D_DUALPANR = 1, B_MUTE = 0, B_PHASE = 0, I_SOLO = 0,
    B_SOLO_DEFEAT = 0, B_MAINSEND = 1, C_MAINSEND_OFFS = 0, C_MAINSEND_NCH = 0, I_NCHAN = 2, I_PANMODE = -1,
    D_PANLAW = -1, I_PANLAW_FLAGS = -1,
  }
end

local function index_of(track)
  for index, other in ipairs(project.tracks) do if other == track then return index end end
end

local function parents()
  local stack, result = {}, {}
  for _, track in ipairs(project.tracks) do
    result[track] = stack[#stack]
    if track.depth > 0 then stack[#stack + 1] = track
    else for _ = 1, -track.depth do stack[#stack] = nil end end
  end
  return result
end

local function snapshot()
  local copy = {}
  for index, track in ipairs(project.tracks) do
    copy[index] = {track = track, name = track.name, depth = track.depth, color = track.color}
    copy[index].selected = track.selected
  end
  return copy
end

local r = {}
reaper = r
function r.EnumProjects() return project, project.path end
function r.GetProjectName() return true, project.path:match("[^/]*$") end
function r.GetProjectStateChangeCount() return project.changes end
function r.IsProjectDirty() return 0 end
function r.CountTracks() return #project.tracks end
function r.GetTrack(_, index) return project.tracks[index + 1] end
function r.GetTrackGUID(track) return track.guid end
function r.GetTrackName(track)
  return true, track.name ~= "" and track.name or "Track " .. index_of(track)
end
function r.GetSetMediaTrackInfo_String(track, key, value, set)
  assert(key == "P_NAME" and set == true)
  track.name = value
  return true, value
end
function r.GetMediaTrackInfo_Value(track, key)
  if key == "I_FOLDERDEPTH" then return track.depth + 0.0 end
  if key == "I_CUSTOMCOLOR" then return track.color + 0.0 end
  if key == "IP_TRACKNUMBER" then return index_of(track) + 0.0 end
  return assert(track.values[key], "unexpected key " .. key) + 0.0
end
function r.SetMediaTrackInfo_Value(track, key, value)
  if key == "I_CUSTOMCOLOR" then
    track.color = value
  else
    assert(track.inserted and (key == "D_PANLAW" or key == "I_NCHAN"), "a write to " .. key)
    track.values[key] = value
  end
  return true
end
function r.GetMasterTrack() return master end
function r.get_config_var_string(name) return config[name] ~= nil, config[name] or "" end
function r.CountTrackEnvelopes(track) return track.envelopes or 0 end
function r.GetTrackNumSends(track, category)
  return category == 0 and track.sends or category == 1 and track.outputs or 0
end
function r.TrackFX_GetRecCount(track) return track.input_effects or 0 end
function r.GetSetTrackGroupMembership(track, name, mask, value)
  assert(name == "VOLUME_VCA_FOLLOW" and mask == 0 and value == 0)
  return track.vca and track.vca < 32 and 1 << track.vca or 0
end
function r.GetSetTrackGroupMembershipEx(track, name, offset, mask, value)
  assert(name == "VOLUME_VCA_FOLLOW" and mask == 0 and value == 0)
  return track.vca and track.vca >= offset and track.vca < offset + 32 and 1 << track.vca - offset or 0
end
local function new_track(fields)
  counter = counter + 1
  local track = {
    guid = string.format("{%08X-0000-4000-8000-000000000000}", counter), name = fields.name or "",
    depth = fields.depth or 0, color = 0, selected = fields.selected or false,
    files = fields.files or {}, instrument = fields.instrument, effect = fields.effect, values = defaults(),
    sends = fields.sends, outputs = fields.outputs, envelopes = fields.envelopes, vca = fields.vca,
    input_effects = fields.input_effects,
  }
  for key, value in pairs(fields.values or {}) do track.values[key] = value end
  return track
end
function r.InsertTrackAtIndex(index, with_defaults)
  assert(with_defaults == false)
  local track = new_track({values = new_track_values})
  track.inserted = true
  table.insert(project.tracks, index + 1, track)
end
function r.IsTrackSelected(track) return track.selected end
function r.SetTrackSelected(track, value) track.selected = value end
function r.SetOnlyTrackSelected(track)
  for _, other in ipairs(project.tracks) do other.selected = other == track end
end
function r.ReorderSelectedTracks(before, make_group)
  local parent, target = parents(), project.tracks[before + 1]
  local group
  if make_group == 1 then
    group = project.tracks[before]
    for _, owner in pairs(parent) do assert(owner ~= group, "the group is there already") end
  end
  local moving, order = {}, {}
  local function moves(track)
    while track do
      if track.selected then return true end
      track = parent[track]
    end
    return false
  end
  if group then
    -- Right behind the group's own track, also when that is where it is.
    while target and moves(target) do before = before + 1; target = project.tracks[before + 1] end
  end
  assert(group or not moves(target))
  for _, track in ipairs(project.tracks) do if moves(track) then moving[#moving + 1] = track end end
  for _, track in ipairs(project.tracks) do
    if track == target then for _, moved in ipairs(moving) do order[#order + 1] = moved end end
    if not moves(track) then order[#order + 1] = track end
  end
  if not target then for _, moved in ipairs(moving) do order[#order + 1] = moved end end
  for _, track in ipairs(moving) do if track.selected then parent[track] = group or parent[target] end end
  local last_child = {}
  for _, track in ipairs(order) do if parent[track] then last_child[parent[track]] = track end end
  for _, track in ipairs(order) do
    local depth, closing = last_child[track] and 1 or 0, track
    while depth <= 0 and parent[closing] and last_child[parent[closing]] == closing do
      depth, closing = depth - 1, parent[closing]
    end
    track.depth = depth
  end
  project.tracks = order
  return true
end
function r.PreventUIRefresh() end
function r.ColorToNative(red, green, blue) return red | green << 8 | blue << 16 end
function r.ColorFromNative(color) return color & 255, color >> 8 & 255, color >> 16 & 255 end
function r.CountTrackMediaItems(track) return #track.files end
function r.GetTrackMediaItem(track, index) return {file = track.files[index + 1]} end
function r.GetActiveTake(item) return item end
function r.GetMediaItemTake_Source(take) return take end
function r.GetMediaSourceFileName(source) return source.file end
function r.TrackFX_GetCount(track) return (track.instrument or track.effect) and 1 or 0 end
function r.TrackFX_GetInstrument(track) return track.instrument and 0 or -1 end
function r.TrackFX_GetFXName(track) return true, track.instrument or track.effect end
function r.CountProjectMarkers() return 0 end
function r.Undo_BeginBlock() open_undo = snapshot() end
function r.Undo_EndBlock(label)
  project.changes = project.changes + 1
  project.undo[#project.undo + 1] = {label = label, tracks = open_undo}
end
function r.TrackList_AdjustWindows() end
function r.UpdateArrange() end
function r.defer() end
function r.get_action_context() return nil, nil, nil, 5 end
function r.ReverseNamedCommandLookup() return "RSdeadBEEF" end

-- What the test calls.

function open_project(path) project.path = path; return "ok" end
function run(path) dofile(path); return "ok" end
function refusal(path) local ok, reason = pcall(dofile, path); return ok and "accepted" or reason end
function touch() project.changes = project.changes + 1; return "ok" end

function add(fields) project.tracks[#project.tracks + 1] = new_track(fields); return "ok" end
function set_config(name, value) config[name] = value; return "ok" end
function set_master(key, value) master.values[key] = value; return "ok" end
function set_new_track(key, value) new_track_values[key] = value; return "ok" end

-- A field of the stand-in, or a value that REAPER keeps on the track.
function set_track(name, key, value)
  for _, track in ipairs(project.tracks) do
    if track.name == name then
      if track.values[key] then track.values[key] = value else track[key] = value end
    end
  end
  return touch()
end

function track_value(name, key)
  for _, track in ipairs(project.tracks) do if track.name == name then return track.values[key] end end
end

function drop_api(name) r[name] = nil; return "ok" end
function clear() project.tracks, project.undo = {}, {}; return touch() end

function rename(from, to)
  for _, track in ipairs(project.tracks) do if track.name == from then track.name = to end end
  return touch()
end

function drag_first_to_end()
  table.insert(project.tracks, (table.remove(project.tracks, 1)))
  return touch()
end

function undo()
  local entry = table.remove(project.undo)
  project.tracks = {}
  for index, saved in ipairs(entry.tracks) do
    saved.track.name, saved.track.depth, saved.track.color = saved.name, saved.depth, saved.color
    saved.track.selected = saved.selected
    project.tracks[index] = saved.track
  end
  return entry.label
end

-- One word per track: group/name, "*" when colored, "!" when selected.
function show()
  local parent, words = parents(), {}
  for index, track in ipairs(project.tracks) do
    words[index] = (parent[track] and parent[track].name .. "/" or "") .. track.name ..
      (track.color ~= 0 and "*" or "") .. (track.selected and "!" or "")
  end
  return table.concat(words, ", ")
end

for line in io.lines() do
  local ok, answer = pcall(function() return assert(load("return " .. line))() end)
  io.write((ok and "" or "ERROR "), (tostring(answer):gsub("\n", " ")), "\n")
  io.flush()
end
