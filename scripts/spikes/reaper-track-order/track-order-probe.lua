-- Findings-first live probe for Project Tidy track names and order.
--
-- One trigger does everything. The script opens its own new project tab, works
-- only there, undoes its own change, closes that tab and selects the tab that
-- was in front. Every step checks that its own tab is still the current one and
-- stops if it is not. It never saves, edits or undoes anything in another tab;
-- tabs-before and tabs-after in the result are the proof.
--
-- run-live-probe.sh fills in the folder below. It holds kick_in.wav on entry
-- and the sample project and result.json on exit.
local WORK = "@@WORK@@"

local NEW_TAB, CLOSE_TAB, TOGGLE_REVERSE = 40859, 40860, 41051
local CUSTOM_COLOR = 0x1000000

local result = {steps = {}, errors = {}}
local spike, original

-- JSON -----------------------------------------------------------------------

local function encode(value)
  local kind = type(value)
  if kind == "nil" then return "null" end
  if kind == "boolean" then return tostring(value) end
  if kind == "number" then
    if value == math.floor(value) then return string.format("%d", value) end
    return string.format("%.6f", value)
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

local function write_result()
  local path = WORK .. "/result.json"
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

local function tab_facts(skip)
  local tabs = {}
  each_tab(function(project, _, index)
    if project ~= skip then
      tabs[#tabs + 1] = {
        index = index,
        tracks = reaper.CountTracks(project),
        changes = reaper.GetProjectStateChangeCount(project),
        dirty = reaper.IsProjectDirty(project),
        undo = reaper.Undo_CanUndo2(project) or "",
      }
    end
  end)
  return tabs
end

local function require_spike_tab()
  if not spike or reaper.EnumProjects(-1, "") ~= spike then
    error("the probe's own tab is not the current tab", 0)
  end
end

-- Tracks ---------------------------------------------------------------------

local function raw_name(track)
  local _, name = reaper.GetSetMediaTrackInfo_String(track, "P_NAME", "", false)
  return name
end

local function set_name(track, name)
  return reaper.GetSetMediaTrackInfo_String(track, "P_NAME", name, true)
end

local function depth(track)
  return math.floor(reaper.GetMediaTrackInfo_Value(track, "I_FOLDERDEPTH"))
end

local function tracks()
  local list = {}
  for index = 0, reaper.CountTracks(spike) - 1 do list[#list + 1] = reaper.GetTrack(spike, index) end
  return list
end

local function snapshot()
  local rows = {}
  for index, track in ipairs(tracks()) do
    local _, shown = reaper.GetTrackName(track, "")
    local parent = reaper.GetParentTrack(track)
    rows[index] = {
      guid = reaper.GetTrackGUID(track), raw = raw_name(track), shown = shown, depth = depth(track),
      parent = parent and reaper.GetTrackGUID(parent) or "",
      selected = reaper.IsTrackSelected(track),
      color = math.floor(reaper.GetMediaTrackInfo_Value(track, "I_CUSTOMCOLOR")),
    }
  end
  return rows
end

local function add_track(name, folder_depth)
  local index = reaper.CountTracks(spike)
  reaper.InsertTrackAtIndex(index, false)
  local track = reaper.GetTrack(spike, index)
  if name ~= "" then set_name(track, name) end
  if folder_depth and folder_depth ~= 0 then
    reaper.SetMediaTrackInfo_Value(track, "I_FOLDERDEPTH", folder_depth)
  end
  return track
end

local function clear_tracks()
  for index = reaper.CountTracks(spike) - 1, 0, -1 do
    reaper.DeleteTrack(reaper.GetTrack(spike, index))
  end
end

-- The move under test --------------------------------------------------------
-- Tracks are read as a tree of units: a track, or a group with everything in
-- it. Siblings are sorted front to back, and a unit only ever moves to just
-- before a sibling that is already there, so nothing is dropped at the open end
-- of a group.

local function tree()
  local root = {children = {}}
  local stack = {root}
  for _, track in ipairs(tracks()) do
    local node = {track = track, children = {}}
    local parent = stack[#stack]
    parent.children[#parent.children + 1] = node
    local change = depth(track)
    if change > 0 then
      stack[#stack + 1] = node
    else
      for _ = 1, -change do if #stack > 1 then stack[#stack] = nil end end
    end
  end
  return root
end

local function unit_tracks(node, list)
  list = list or {}
  list[#list + 1] = node.track
  for _, child in ipairs(node.children) do unit_tracks(child, list) end
  return list
end

local function track_index(track)
  return math.floor(reaper.GetMediaTrackInfo_Value(track, "IP_TRACKNUMBER")) - 1
end

local function sort_children(node, wanted, select_whole_unit)
  local current, moves = {}, 0
  for index, child in ipairs(node.children) do current[index] = child end
  for position = 1, #wanted - 1 do
    if current[position] ~= wanted[position] then
      reaper.SetOnlyTrackSelected(wanted[position].track)
      if select_whole_unit then
        for _, track in ipairs(unit_tracks(wanted[position])) do reaper.SetTrackSelected(track, true) end
      end
      if not reaper.ReorderSelectedTracks(track_index(current[position].track), 0) then
        error("ReorderSelectedTracks refused a move", 0)
      end
      moves = moves + 1
      for index = position, #current do
        if current[index] == wanted[position] then table.remove(current, index); break end
      end
      table.insert(current, position, wanted[position])
    end
  end
  return moves
end

local function flatten(node, order, parents, parent)
  for _, child in ipairs(node.children) do
    local guid = reaper.GetTrackGUID(child.track)
    order[#order + 1] = guid
    parents[guid] = parent
    flatten(child, order, parents, guid)
  end
  return order, parents
end

local function mismatches(order, parents)
  local wrong_order, wrong_parent = 0, 0
  for index, row in ipairs(snapshot()) do
    if order[index] ~= row.guid then wrong_order = wrong_order + 1 end
    if parents[row.guid] ~= row.parent then wrong_parent = wrong_parent + 1 end
  end
  return wrong_order, wrong_parent
end

local seed = 20261223
local function random(maximum)
  seed = (seed * 1103515245 + 12345) % 2147483648
  return math.floor(seed / 65536) % maximum + 1
end

local function shuffled(list)
  local copy = {}
  for index, value in ipairs(list) do copy[index] = value end
  for index = #copy, 2, -1 do
    local other = random(index)
    copy[index], copy[other] = copy[other], copy[index]
  end
  return copy
end

local function shuffle_tree(node, select_whole_unit)
  local wanted = shuffled(node.children)
  local moves = sort_children(node, wanted, select_whole_unit)
  node.children = wanted
  for _, child in ipairs(wanted) do
    if #child.children > 1 then moves = moves + shuffle_tree(child, select_whole_unit) end
  end
  return moves
end

-- Reading what is on a track --------------------------------------------------

local function read_sources(track, maximum)
  local found = {}
  local total = reaper.CountTrackMediaItems(track)
  for index = 0, math.min(total, maximum) - 1 do
    local take = reaper.GetActiveTake(reaper.GetTrackMediaItem(track, index))
    local entry = {has_take = take ~= nil}
    if take then
      local source = reaper.GetMediaItemTake_Source(take)
      entry.kind = reaper.GetMediaSourceType(source, "")
      entry.file = (reaper.GetMediaSourceFileName(source, "") or ""):match("[^/\\]*$")
      local parent = reaper.GetMediaSourceParent(source)
      entry.has_parent = parent ~= nil
      if parent then entry.parent_file = (reaper.GetMediaSourceFileName(parent, "") or ""):match("[^/\\]*$") end
    end
    found[#found + 1] = entry
  end
  return found
end

local function read_instrument(track)
  local index = reaper.TrackFX_GetInstrument(track)
  local entry = {index = index, effects = reaper.TrackFX_GetCount(track)}
  if index >= 0 then
    local _, shown = reaper.TrackFX_GetFXName(track, index, "")
    entry.shown = shown
    local ok, original_name = reaper.TrackFX_GetNamedConfigParm(track, index, "original_name")
    entry.original_name = ok and original_name or ""
  end
  return entry
end

-- Steps ----------------------------------------------------------------------

local function build_sample()
  local vox = add_track("Vox 2")
  reaper.SetMediaTrackInfo_Value(vox, "I_CUSTOMCOLOR", reaper.ColorToNative(12, 34, 56) | CUSTOM_COLOR)
  local audio = add_track("Audio 3")
  local item = reaper.AddMediaItemToTrack(audio)
  local take = reaper.AddTakeToMediaItem(item)
  reaper.SetMediaItemTake_Source(take, reaper.PCM_Source_CreateFromFile(WORK .. "/kick_in.wav"))
  reaper.SetMediaItemInfo_Value(item, "D_LENGTH", 0.25)
  local synth = add_track("")
  result.instrument_added = reaper.TrackFX_AddByName(synth, "ReaSynth", false, -1)
  reaper.CreateNewMIDIItemInProj(synth, 0, 1, false)
  add_track("Guitars", 1)
  add_track("Gtr L")
  add_track("Gtr R", -1)
  add_track("Mystery")
  add_track("DRUM BUS")
  add_track("Bass DI")
  reaper.AddProjectMarker2(spike, false, 10, 0, "chorus", 1, 0)
  reaper.AddProjectMarker2(spike, false, 10, 0, "chorus", 2, 0)
  reaper.Main_SaveProjectEx(spike, WORK .. "/messy-tracks.RPP", 0)
end

local function step_read()
  build_sample()
  local before = reaper.GetProjectStateChangeCount(spike)
  local rows = {}
  for index, track in ipairs(tracks()) do
    local _, shown = reaper.GetTrackName(track, "")
    rows[index] = {
      raw = raw_name(track), shown = shown, sources = read_sources(track, 8), instrument = read_instrument(track),
    }
  end
  result.steps.read = {rows = rows, changes_before = before, changes_after = reaper.GetProjectStateChangeCount(spike)}

  -- A reversed item wraps its file in a second source.
  local item = reaper.GetTrackMediaItem(reaper.GetTrack(spike, 1), 0)
  reaper.SetMediaItemSelected(item, true)
  reaper.Main_OnCommand(TOGGLE_REVERSE, 0)
  result.steps.read.reversed = read_sources(reaper.GetTrack(spike, 1), 8)
  reaper.Main_OnCommand(TOGGLE_REVERSE, 0)
  reaper.SetMediaItemSelected(item, false)
end

local function step_apply_and_undo()
  local list = tracks()
  reaper.SetOnlyTrackSelected(list[2])
  reaper.SetTrackSelected(list[5], true)
  -- The point one Undo has to come back to.
  reaper.Undo_OnStateChange2(spike, "Probe: baseline")
  local before = snapshot()
  local changes_before = reaper.GetProjectStateChangeCount(spike)

  local selected = {}
  for _, track in ipairs(list) do if reaper.IsTrackSelected(track) then selected[#selected + 1] = track end end
  local root = tree()
  local wanted = {}
  for index = #root.children, 1, -1 do wanted[#wanted + 1] = root.children[index] end
  local guitars = root.children[4]
  local order, parents = {}, {}

  reaper.Undo_BeginBlock2(spike)
  reaper.PreventUIRefresh(1)
  local ok, failure = pcall(function()
    set_name(list[2], "Kick In")
    set_name(list[3], "ReaSynth")
    reaper.SetMediaTrackInfo_Value(list[2], "I_CUSTOMCOLOR", reaper.ColorToNative(220, 68, 64) | CUSTOM_COLOR)
    sort_children(root, wanted, true)
    root.children = wanted
    local inside = {guitars.children[2], guitars.children[1]}
    sort_children(guitars, inside, true)
    guitars.children = inside
    for _, track in ipairs(list) do reaper.SetTrackSelected(track, false) end
    for _, track in ipairs(selected) do reaper.SetTrackSelected(track, true) end
  end)
  reaper.PreventUIRefresh(-1)
  reaper.Undo_EndBlock2(spike, "Ori: tidy project", -1)
  if not ok then error(failure, 0) end

  flatten(root, order, parents, "")
  local wrong_order, wrong_parent = mismatches(order, parents)
  local step = {
    before = before, after = snapshot(), wrong_order = wrong_order, wrong_parent = wrong_parent,
    changes_before = changes_before, changes_after = reaper.GetProjectStateChangeCount(spike),
    undo_label = reaper.Undo_CanUndo2(spike) or "",
  }
  step.undo_returned = reaper.Undo_DoUndo2(spike)
  step.undone = snapshot()
  step.undo_label_after = reaper.Undo_CanUndo2(spike) or ""
  result.steps.apply = step
end

local function step_matrix()
  local runs = {}
  for _, whole in ipairs({true, false}) do
    clear_tracks()
    -- Groups inside groups, a last track that closes two groups at once, and a
    -- group that ends the project.
    for _, row in ipairs({
      {"A"}, {"G1", 1}, {"G1a"}, {"G1x", 1}, {"G1x1"}, {"G1x2", -2}, {"B"}, {"G2", 1}, {"G2x", 1}, {"G2x1", -1},
      {"G2b", -1}, {"C"}, {"G3", 1}, {"G3a"}, {"G3b", -1},
    }) do add_track(row[1], row[2]) end
    local run = {whole_unit = whole, rounds = 40, moves = 0, bad_rounds = 0, first_bad = {}}
    for round = 1, run.rounds do
      local root = tree()
      run.moves = run.moves + shuffle_tree(root, whole)
      local order, parents = flatten(root, {}, {}, "")
      local wrong_order, wrong_parent = mismatches(order, parents)
      if wrong_order + wrong_parent > 0 then
        run.bad_rounds = run.bad_rounds + 1
        if not run.first_bad.round then
          run.first_bad = {round = round, wrong_order = wrong_order, wrong_parent = wrong_parent, tracks = snapshot()}
        end
      end
    end
    runs[#runs + 1] = run
  end
  result.steps.matrix = runs
end

local function step_scale()
  clear_tracks()
  reaper.PreventUIRefresh(1)
  for index = 1, 300 do
    local track = add_track("Track name " .. index)
    if index % 3 == 0 then
      for position = 1, 20 do
        local item = reaper.AddMediaItemToTrack(track)
        local take = reaper.AddTakeToMediaItem(item)
        reaper.SetMediaItemTake_Source(take, reaper.PCM_Source_CreateFromFile(WORK .. "/kick_in.wav"))
        reaper.SetMediaItemInfo_Value(item, "D_POSITION", position)
      end
    end
  end
  reaper.PreventUIRefresh(-1)
  local step = {tracks = reaper.CountTracks(spike)}
  local started = reaper.time_precise()
  for _, track in ipairs(tracks()) do read_sources(track, 8); read_instrument(track) end
  step.read_seconds = reaper.time_precise() - started

  for _, guarded in ipairs({true, false}) do
    local root = tree()
    local wanted = {}
    for index = #root.children, 1, -1 do wanted[#wanted + 1] = root.children[index] end
    started = reaper.time_precise()
    if guarded then reaper.PreventUIRefresh(1) end
    local ok, moves = pcall(sort_children, root, wanted, true)
    if guarded then reaper.PreventUIRefresh(-1) end
    if not ok then error(moves, 0) end
    step[guarded and "reverse_seconds_no_refresh" or "reverse_seconds_refresh"] = reaper.time_precise() - started
    step.moves = moves
  end
  result.steps.scale = step
end

-- Closing --------------------------------------------------------------------

local function close_spike()
  -- Loading the saved sample over the tab leaves it clean, so closing it asks
  -- nothing. Anything unexpected leaves the tab open instead of closing it.
  require_spike_tab()
  local sample = WORK .. "/messy-tracks.RPP"
  reaper.Main_openProject("noprompt:" .. sample)
  local current, path = reaper.EnumProjects(-1, "")
  if path ~= sample or current == original or reaper.IsProjectDirty(current) ~= 0 then
    error("the probe's tab could not be cleaned, so it was left open", 0)
  end
  spike = current
  result.sample_reopened = reaper.CountTracks(spike)
  reaper.Main_OnCommand(CLOSE_TAB, 0)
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
  result.tabs_after = tab_facts(nil)
  write_result()
end

local steps = {
  {"read", step_read}, {"apply", step_apply_and_undo}, {"matrix", step_matrix}, {"scale", step_scale},
}

local function run_step(index)
  if index > #steps then finish(); return end
  local ok, failure = pcall(function() require_spike_tab(); steps[index][2]() end)
  if not ok then
    result.errors[#result.errors + 1] = steps[index][1] .. ": " .. tostring(failure)
    finish()
    return
  end
  reaper.defer(function() run_step(index + 1) end)
end

original = reaper.EnumProjects(-1, "")
each_tab(function(project)
  if reaper.GetPlayStateEx(project) ~= 0 then error("REAPER is playing or recording; nothing was done", 0) end
end)
result.reaper_version = reaper.GetAppVersion()
result.tabs_before = tab_facts(nil)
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
reaper.defer(function() run_step(1) end)
