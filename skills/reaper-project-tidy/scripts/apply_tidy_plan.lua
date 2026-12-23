-- ori-runner-mode: tidy-applier-v1
-- Canonical REAPER Project Tidy applier. This chunk performs bounded JSON
-- parsing, whole-plan validation, and every stale-target check before returning
-- the two-phase execution contract consumed by the trusted runner. It needs
-- runner version 4.

local SCHEMA_VERSION = 3
local MAX_PLAN_BYTES = 2 * 1024 * 1024
local MAX_RESULT_BYTES = 1024 * 1024
local MAX_ITEMS = 1024
local MAX_TRACKS = 2048
local MAX_FOLDER_DEPTH = 128
local MAX_MARKERS = 4096
local MAX_ID_BYTES = 64
local MAX_NAME_BYTES = 512
local MAX_PATH_BYTES = 4096
local MAX_REASON_BYTES = 1024
local MAX_RESULT_TEXT_BYTES = 2048
local MAX_MARKER_ID = 2147483647
local MAX_CHANGE_COUNT = 9007199254740991
local MAX_POSITION_SECONDS = 315576000
local MAX_JSON_DEPTH = 32
local MAX_JSON_TOKENS = 60000
local CUSTOM_COLOR_FLAG = 0x1000000

local VERBS = {
  tidy_track = true,
  rename_marker = true,
  rename_region = true,
  delete_marker = true,
  group_tracks = true,
}

local JSON_NULL = {}
local JSON_ARRAYS = {}

local function fail(message)
  error("tidy applier: " .. tostring(message), 0)
end

local function read_bounded(path, maximum)
  local file, open_error = io.open(path, "rb")
  if not file then fail("open plan: " .. tostring(open_error)) end
  local size, seek_error = file:seek("end")
  if not size then file:close(); fail("measure plan: " .. tostring(seek_error)) end
  if size < 1 or size > maximum then file:close(); fail("plan size is invalid") end
  assert(file:seek("set", 0))
  local body = file:read("*a")
  file:close()
  if not body or #body ~= size then fail("read plan failed") end
  return body
end

local function utf8_character(codepoint)
  if codepoint <= 0x7F then
    return string.char(codepoint)
  elseif codepoint <= 0x7FF then
    return string.char(0xC0 | (codepoint >> 6), 0x80 | (codepoint & 0x3F))
  elseif codepoint <= 0xFFFF then
    return string.char(
      0xE0 | (codepoint >> 12),
      0x80 | ((codepoint >> 6) & 0x3F),
      0x80 | (codepoint & 0x3F)
    )
  elseif codepoint <= 0x10FFFF then
    return string.char(
      0xF0 | (codepoint >> 18),
      0x80 | ((codepoint >> 12) & 0x3F),
      0x80 | ((codepoint >> 6) & 0x3F),
      0x80 | (codepoint & 0x3F)
    )
  end
  fail("JSON Unicode code point is invalid")
end

local function parse_json(text)
  local parser = {text = text, length = #text, position = 1, depth = 0, tokens = 0}

  function parser:error(message)
    fail("invalid plan JSON at byte " .. tostring(self.position) .. ": " .. message)
  end

  function parser:skip_space()
    while self.position <= self.length do
      local byte = self.text:byte(self.position)
      if byte ~= 0x20 and byte ~= 0x09 and byte ~= 0x0A and byte ~= 0x0D then break end
      self.position = self.position + 1
    end
  end

  function parser:token()
    self.tokens = self.tokens + 1
    if self.tokens > MAX_JSON_TOKENS then self:error("too many values") end
  end

  function parser:hex4()
    local value = 0
    for _ = 1, 4 do
      local byte = self.text:byte(self.position)
      if not byte then self:error("incomplete Unicode escape") end
      local digit
      if byte >= 48 and byte <= 57 then digit = byte - 48
      elseif byte >= 65 and byte <= 70 then digit = byte - 55
      elseif byte >= 97 and byte <= 102 then digit = byte - 87
      else self:error("invalid Unicode escape") end
      value = value * 16 + digit
      self.position = self.position + 1
    end
    return value
  end

  function parser:string()
    if self.text:byte(self.position) ~= 34 then self:error("expected string") end
    self.position = self.position + 1
    local output = {}
    local output_bytes = 0
    local segment_start = self.position
    local function add(value)
      output_bytes = output_bytes + #value
      if output_bytes > MAX_PATH_BYTES then self:error("string exceeds limit") end
      output[#output + 1] = value
    end
    while self.position <= self.length do
      local byte = self.text:byte(self.position)
      if byte == 34 then
        if self.position > segment_start then add(self.text:sub(segment_start, self.position - 1)) end
        self.position = self.position + 1
        return table.concat(output)
      elseif byte == 92 then
        if self.position > segment_start then add(self.text:sub(segment_start, self.position - 1)) end
        self.position = self.position + 1
        local escape = self.text:sub(self.position, self.position)
        self.position = self.position + 1
        local simple = {['"'] = '"', ['\\'] = '\\', ['/'] = '/', b = '\b', f = '\f', n = '\n', r = '\r', t = '\t'}
        if simple[escape] then
          add(simple[escape])
        elseif escape == "u" then
          local codepoint = self:hex4()
          if codepoint >= 0xD800 and codepoint <= 0xDBFF then
            if self.text:sub(self.position, self.position + 1) ~= "\\u" then self:error("missing low surrogate") end
            self.position = self.position + 2
            local low = self:hex4()
            if low < 0xDC00 or low > 0xDFFF then self:error("invalid low surrogate") end
            codepoint = 0x10000 + ((codepoint - 0xD800) << 10) + (low - 0xDC00)
          elseif codepoint >= 0xDC00 and codepoint <= 0xDFFF then
            self:error("unexpected low surrogate")
          end
          add(utf8_character(codepoint))
        else
          self:error("invalid string escape")
        end
        segment_start = self.position
      elseif byte < 0x20 then
        self:error("unescaped control character")
      else
        self.position = self.position + 1
      end
    end
    self:error("unterminated string")
  end

  function parser:number()
    local start = self.position
    if self.text:sub(self.position, self.position) == "-" then self.position = self.position + 1 end
    local first = self.text:byte(self.position)
    if first == 48 then
      self.position = self.position + 1
      local following = self.text:byte(self.position)
      if following and following >= 48 and following <= 57 then self:error("leading zero") end
    elseif first and first >= 49 and first <= 57 then
      repeat
        self.position = self.position + 1
        first = self.text:byte(self.position)
      until not first or first < 48 or first > 57
    else
      self:error("invalid number")
    end
    if self.text:sub(self.position, self.position) == "." then
      self.position = self.position + 1
      local digit = self.text:byte(self.position)
      if not digit or digit < 48 or digit > 57 then self:error("invalid fraction") end
      repeat
        self.position = self.position + 1
        digit = self.text:byte(self.position)
      until not digit or digit < 48 or digit > 57
    end
    local exponent = self.text:sub(self.position, self.position)
    if exponent == "e" or exponent == "E" then
      self.position = self.position + 1
      local sign = self.text:sub(self.position, self.position)
      if sign == "+" or sign == "-" then self.position = self.position + 1 end
      local digit = self.text:byte(self.position)
      if not digit or digit < 48 or digit > 57 then self:error("invalid exponent") end
      repeat
        self.position = self.position + 1
        digit = self.text:byte(self.position)
      until not digit or digit < 48 or digit > 57
    end
    local value = tonumber(self.text:sub(start, self.position - 1))
    if not value or value ~= value or value == math.huge or value == -math.huge then self:error("number is out of range") end
    return value
  end

  function parser:value()
    self:skip_space()
    self:token()
    local character = self.text:sub(self.position, self.position)
    if character == '"' then return self:string() end
    if character == "-" or character:match("%d") then return self:number() end
    if self.text:sub(self.position, self.position + 3) == "true" then self.position = self.position + 4; return true end
    if self.text:sub(self.position, self.position + 4) == "false" then self.position = self.position + 5; return false end
    if self.text:sub(self.position, self.position + 3) == "null" then self.position = self.position + 4; return JSON_NULL end
    if character ~= "{" and character ~= "[" then self:error("unexpected token") end

    self.depth = self.depth + 1
    if self.depth > MAX_JSON_DEPTH then self:error("nesting exceeds limit") end
    local result = {}
    if character == "[" then
      JSON_ARRAYS[result] = true
      self.position = self.position + 1
      self:skip_space()
      if self.text:sub(self.position, self.position) ~= "]" then
        while true do
          result[#result + 1] = self:value()
          self:skip_space()
          local separator = self.text:sub(self.position, self.position)
          if separator == "]" then break end
          if separator ~= "," then self:error("expected array separator") end
          self.position = self.position + 1
        end
      end
      self.position = self.position + 1
    else
      self.position = self.position + 1
      self:skip_space()
      if self.text:sub(self.position, self.position) ~= "}" then
        while true do
          self:skip_space()
          local key = self:string()
          if result[key] ~= nil then self:error("duplicate object field " .. key) end
          self:skip_space()
          if self.text:sub(self.position, self.position) ~= ":" then self:error("expected object colon") end
          self.position = self.position + 1
          result[key] = self:value()
          self:skip_space()
          local separator = self.text:sub(self.position, self.position)
          if separator == "}" then break end
          if separator ~= "," then self:error("expected object separator") end
          self.position = self.position + 1
        end
      end
      self.position = self.position + 1
    end
    self.depth = self.depth - 1
    return result
  end

  local value = parser:value()
  parser:skip_space()
  if parser.position <= parser.length then parser:error("trailing content") end
  return value
end

local function is_object(value)
  return type(value) == "table" and value ~= JSON_NULL and not JSON_ARRAYS[value]
end

local function is_array(value)
  return type(value) == "table" and JSON_ARRAYS[value] == true
end

local function exact_object(value, fields, label)
  if not is_object(value) then fail(label .. " must be an object") end
  local allowed = {}
  for _, field in ipairs(fields) do allowed[field] = true end
  local count = 0
  for key, _ in pairs(value) do
    if not allowed[key] then fail(label .. " has unknown field " .. tostring(key)) end
    count = count + 1
  end
  if count ~= #fields then
    for _, field in ipairs(fields) do
      if value[field] == nil then fail(label .. " is missing " .. field) end
    end
    fail(label .. " field count is invalid")
  end
end

local function valid_text(value, maximum, required, label)
  if type(value) ~= "string" or #value > maximum or value:find("\0", 1, true) or
      (required and value:match("^%s*$")) then
    fail(label .. " is invalid")
  end
  return value
end

local function valid_integer(value, minimum, maximum, label)
  if type(value) ~= "number" or value ~= math.floor(value) or value < minimum or value > maximum then
    fail(label .. " is invalid")
  end
  return math.floor(value)
end

local function valid_position(value, label)
  if type(value) ~= "number" or value ~= value or value == math.huge or value == -math.huge or
      value < 0 or value > MAX_POSITION_SECONDS then
    fail(label .. " is invalid")
  end
  return value
end

local function valid_stable_id(value, label)
  valid_text(value, MAX_ID_BYTES, true, label)
  if not value:match("^[A-Za-z0-9][A-Za-z0-9._-]*$") then fail(label .. " has invalid characters") end
  return value
end

local function valid_guid(value)
  valid_text(value, 38, true, "track GUID")
  if not value:match('^%{%x%x%x%x%x%x%x%x%-%x%x%x%x%-%x%x%x%x%-%x%x%x%x%-%x%x%x%x%x%x%x%x%x%x%x%x%}$') then
    fail("track GUID is malformed")
  end
  return value
end

local function valid_rgb(value)
  exact_object(value, {"red", "green", "blue"}, "color")
  return {
    red = valid_integer(value.red, 0, 255, "color red"),
    green = valid_integer(value.green, 0, 255, "color green"),
    blue = valid_integer(value.blue, 0, 255, "color blue"),
  }
end

-- Folder depths read as a tree: a positive depth opens a group, a negative one
-- closes that many after the track. Returns the parent of every track.
local function group_parents(list)
  local parents, stack = {}, {}
  for _, entry in ipairs(list) do
    parents[entry.guid] = stack[#stack] or ""
    if entry.folder_depth > 0 then
      stack[#stack + 1] = entry.guid
    else
      for _ = 1, math.min(-entry.folder_depth, #stack) do stack[#stack] = nil end
    end
  end
  return parents, #stack == 0
end

-- Track GUIDs, and in the proposed order the IDs of new groups.
local function valid_name_list(value, maximum, known, label)
  if not is_array(value) or #value > maximum then fail(label .. " is invalid") end
  local list, seen = {}, {}
  for index, name in ipairs(value) do
    if type(name) ~= "string" or seen[name] or not known[name] then fail(label .. " has an unknown or repeated track") end
    seen[name] = true
    list[index] = name
  end
  return list
end

-- Lists what moves: whatever changes group, and whatever changes slot among the
-- ones that stay beside it. A new group counts from the slot of its first track,
-- where it is made.
local function moved_tracks(order)
  local slots, next_slot, moved, listed = {}, {}, {}, {}
  local function is_new(name) return name ~= "" and not order.parents[name] end
  local function stays(name) return order.parents[name] == order.wanted[name] end
  for _, entry in ipairs(order.current) do
    local parent, name = order.parents[entry.guid], entry.guid
    if not stays(name) then name = order.wanted[name] end
    if name == entry.guid or is_new(name) and not listed[name] then
      listed[name] = true
      slots[parent] = slots[parent] or {}
      table.insert(slots[parent], name)
    end
  end
  for _, name in ipairs(order.proposed) do
    if stays(name) or is_new(name) then
      local parent = order.wanted[name]
      next_slot[parent] = (next_slot[parent] or 0) + 1
      moved[name] = is_new(name) or slots[parent][next_slot[parent]] ~= name
    else
      moved[name] = true
    end
  end
  return moved
end

local function valid_track_order(value, items)
  exact_object(value, {"current", "proposed", "movable", "groups"}, "track order")
  if not is_array(value.current) or #value.current < 1 or #value.current > MAX_TRACKS then
    fail("current track order is invalid")
  end
  local order, known = {current = {}, groups = {}}, {}
  for index, raw in ipairs(value.current) do
    exact_object(raw, {"guid", "folder_depth"}, "current track")
    local guid = valid_guid(raw.guid)
    if known[guid] then fail("current track order repeats a track") end
    known[guid] = true
    order.current[index] = {
      guid = guid, folder_depth = valid_integer(raw.folder_depth, -MAX_FOLDER_DEPTH, MAX_FOLDER_DEPTH, "folder depth"),
    }
  end
  local is_movable = {}
  order.movable = valid_name_list(value.movable, MAX_TRACKS, known, "movable tracks")
  for _, guid in ipairs(order.movable) do is_movable[guid] = true end

  local closed
  order.parents, closed = group_parents(order.current)
  if not closed then fail("the last group is not closed, so no track can be moved") end
  local is_group = {}
  for _, parent in pairs(order.parents) do is_group[parent] = true end

  -- wanted is each track's group afterwards. Only the group items that the order
  -- names may change it, and only for single tracks: loose ones, or ones that are
  -- one group deep and join a group that is there.
  local by_id, joined = {}, {}
  order.wanted = {}
  for guid, parent in pairs(order.parents) do order.wanted[guid] = parent end
  for _, item in ipairs(items) do if item.verb == "group_tracks" then by_id[item.id] = item end end
  if not is_array(value.groups) or #value.groups > MAX_ITEMS then fail("groups to make are invalid") end
  for index, id in ipairs(value.groups) do
    local item = type(id) == "string" and by_id[id]
    if not item or item.in_order then fail("the track order names an unknown or repeated group") end
    item.in_order = true
    order.groups[index] = item
    local existing = item.target.track_guid
    item.group = existing or item.id
    if existing and not is_group[existing] then fail("the group to join is not a group") end
    if #item.payload.tracks < (existing and 1 or 2) then fail("a group has too few tracks") end
    if not existing then
      if known[item.id] then fail("a new group has the name of a track") end
      known[item.id] = true
      order.wanted[item.id] = ""
    end
    for _, guid in ipairs(item.payload.tracks) do
      local parent = order.parents[guid]
      if not parent or joined[guid] or is_group[guid] or not is_movable[guid] or parent == existing or
          (parent ~= "" and (not existing or order.parents[parent] ~= "")) then
        fail("a track cannot join the group")
      end
      joined[guid] = true
      order.wanted[guid] = item.group
    end
  end

  order.proposed = valid_name_list(value.proposed, MAX_TRACKS + MAX_ITEMS, known, "proposed track order")
  local total = 0
  for _ in pairs(order.wanted) do total = total + 1 end
  if #order.proposed ~= total then fail("proposed track order is incomplete") end
  -- Every group must be one block in the proposed order: a track's parent is
  -- the group that is open when the track is listed.
  local remaining, open_groups = {}, {}
  for _, parent in pairs(order.wanted) do remaining[parent] = (remaining[parent] or 0) + 1 end
  for _, name in ipairs(order.proposed) do
    while #open_groups > 0 and remaining[open_groups[#open_groups]] == 0 do open_groups[#open_groups] = nil end
    local parent = order.wanted[name]
    if (open_groups[#open_groups] or "") ~= parent then fail("proposed track order would change a group") end
    remaining[parent] = remaining[parent] - 1
    if remaining[name] then open_groups[#open_groups + 1] = name end
  end
  order.moved = moved_tracks(order)
  return order
end

-- What a group row does: its tracks, and for a new group its name and color.
local function valid_group_payload(value, is_new, label)
  if not is_object(value) then fail(label .. " payload must be an object") end
  local payload, seen = {tracks = {}}, {}
  for key, raw in pairs(value) do
    if key == "tracks" and is_array(raw) and #raw <= MAX_TRACKS then
      for index, guid in ipairs(raw) do
        payload.tracks[index] = valid_guid(guid)
        if seen[guid] then fail(label .. " repeats a track") end
        seen[guid] = true
      end
    elseif is_new and key == "new_name" then
      payload.new_name = valid_text(raw, MAX_NAME_BYTES, true, label .. " new name")
    elseif is_new and key == "color" then
      payload.color = valid_rgb(raw)
    else
      fail(label .. " payload has unknown field " .. tostring(key))
    end
  end
  if is_new and not (payload.new_name and payload.color) then fail(label .. " has no name or color") end
  return payload
end

-- The Go service leaves out a payload field that does not change.
local function valid_track_payload(value, snapshot_name, label)
  if not is_object(value) then fail(label .. " payload must be an object") end
  local payload = {}
  for key, raw in pairs(value) do
    if key == "color" then
      payload.color = valid_rgb(raw)
    elseif key == "new_name" then
      payload.new_name = valid_text(raw, MAX_NAME_BYTES, true, label .. " new name")
      if payload.new_name == snapshot_name then fail(label .. " rename is a no-op") end
    elseif key == "move" and raw == true then
      payload.move = true
    else
      fail(label .. " payload has unknown field " .. tostring(key))
    end
  end
  if next(payload) == nil then fail(label .. " payload changes nothing") end
  return payload
end

local function validate_plan(value)
  if not is_object(value) then fail("plan must be an object") end
  local fields = {"schema_version", "plan_id", "inspected_project", "items"}
  if value.track_order ~= nil then fields[#fields + 1] = "track_order" end
  exact_object(value, fields, "plan")
  if value.schema_version ~= SCHEMA_VERSION then fail("unsupported schema version") end
  local plan = {schema_version = SCHEMA_VERSION, plan_id = valid_stable_id(value.plan_id, "plan ID")}

  exact_object(value.inspected_project, {"name", "path", "project_change_count"}, "inspected project")
  plan.inspected_project = {
    name = valid_text(value.inspected_project.name, MAX_NAME_BYTES, true, "project name"),
    path = valid_text(value.inspected_project.path, MAX_PATH_BYTES, false, "project path"),
    project_change_count = valid_integer(
      value.inspected_project.project_change_count, 0, MAX_CHANGE_COUNT, "inspected project change count"
    ),
  }

  if not is_array(value.items) or #value.items < 1 or #value.items > MAX_ITEMS then fail("items array is invalid") end
  plan.items = {}
  local item_ids, mutation_targets = {}, {}
  for index, raw in ipairs(value.items) do
    local label = "item " .. tostring(index)
    exact_object(raw, {"id", "verb", "target", "payload", "reason"}, label)
    local item = {
      id = valid_stable_id(raw.id, label .. " ID"),
      verb = valid_text(raw.verb, 32, true, label .. " verb"),
      reason = valid_text(raw.reason, MAX_REASON_BYTES, true, label .. " reason"),
    }
    if item_ids[item.id] then fail("duplicate item ID " .. item.id) end
    item_ids[item.id] = true
    if not VERBS[item.verb] then fail("unknown verb " .. item.verb) end

    if item.verb == "tidy_track" then
      exact_object(raw.target, {"track_guid", "snapshot_name"}, label .. " target")
      item.target = {
        track_guid = valid_guid(raw.target.track_guid),
        snapshot_name = valid_text(raw.target.snapshot_name, MAX_NAME_BYTES, false, label .. " snapshot name"),
      }
      item.payload = valid_track_payload(raw.payload, item.target.snapshot_name, label)
      item.mutation_key = "track:" .. item.target.track_guid
    elseif item.verb == "group_tracks" then
      if not is_object(raw.target) then fail(label .. " target must be an object") end
      local is_new = next(raw.target) == nil
      item.target = {}
      if not is_new then
        exact_object(raw.target, {"track_guid", "snapshot_name"}, label .. " target")
        item.target = {
          track_guid = valid_guid(raw.target.track_guid),
          snapshot_name = valid_text(raw.target.snapshot_name, MAX_NAME_BYTES, false, label .. " snapshot name"),
        }
      end
      item.payload = valid_group_payload(raw.payload, is_new, label)
      item.mutation_key = "group:" .. item.id
    elseif item.verb == "rename_marker" or item.verb == "rename_region" then
      exact_object(raw.target, {"marker_id", "snapshot_name"}, label .. " target")
      exact_object(raw.payload, {"new_name"}, label .. " payload")
      item.target = {
        marker_id = valid_integer(raw.target.marker_id, 0, MAX_MARKER_ID, label .. " marker ID"),
        snapshot_name = valid_text(raw.target.snapshot_name, MAX_NAME_BYTES, false, label .. " snapshot name"),
      }
      item.payload = {new_name = valid_text(raw.payload.new_name, MAX_NAME_BYTES, true, label .. " new name")}
      if item.payload.new_name == item.target.snapshot_name then fail(label .. " rename is a no-op") end
      item.mutation_key = (item.verb == "rename_region" and "region:" or "marker:") .. tostring(item.target.marker_id)
    else
      exact_object(raw.target, {"marker_id", "snapshot_name", "snapshot_position_seconds"}, label .. " target")
      exact_object(raw.payload, {"survivor_marker_id"}, label .. " payload")
      item.target = {
        marker_id = valid_integer(raw.target.marker_id, 0, MAX_MARKER_ID, label .. " marker ID"),
        snapshot_name = valid_text(raw.target.snapshot_name, MAX_NAME_BYTES, false, label .. " snapshot name"),
        snapshot_position_seconds = valid_position(raw.target.snapshot_position_seconds, label .. " snapshot position"),
      }
      item.payload = {
        survivor_marker_id = valid_integer(raw.payload.survivor_marker_id, 0, MAX_MARKER_ID, label .. " survivor ID"),
      }
      if item.payload.survivor_marker_id == item.target.marker_id then fail(label .. " survivor is the deletion target") end
      item.mutation_key = "marker:" .. tostring(item.target.marker_id)
    end
    if mutation_targets[item.mutation_key] then fail("duplicate mutation target " .. item.mutation_key) end
    mutation_targets[item.mutation_key] = true
    plan.items[#plan.items + 1] = item
  end
  if value.track_order ~= nil then plan.track_order = valid_track_order(value.track_order, plan.items) end
  return plan
end

local function marker_key(is_region, id)
  return (is_region and "region:" or "marker:") .. tostring(id)
end

-- BEGIN SOUND CHECKS. The same text is in the inspector and in the applier.
local function config_number(name)
  local ok, value = reaper.get_config_var_string(name)
  return ok and tonumber(value) or nil
end

-- One bit for each track group in which the track follows a VCA leader. This is
-- the only form of these two calls that the runner's audit accepts: a mask of
-- zero sets nothing. When a call fails the track counts as a follower, because
-- nothing says that it is not.
local function follows_vca(track)
  if reaper.GetSetTrackGroupMembership(track, "VOLUME_VCA_FOLLOW", 0, 0) ~= 0 then return true end
  for offset = 32, 96, 32 do
    local ok, bits = pcall(function()
      return reaper.GetSetTrackGroupMembershipEx(track, "VOLUME_VCA_FOLLOW", offset, 0, 0)
    end)
    if not ok or bits ~= 0 then return true end
  end
  return false
end

-- What on a group's own track changes the sound of the tracks in it. The renders
-- in scripts/spikes/reaper-track-group settled the list; whatever they could not
-- rule out is on it.
local function sound_changes(track)
  local changes = {}
  local function value(key) return reaper.GetMediaTrackInfo_Value(track, key) end
  local function same(code, neutral)
    if not neutral then changes[#changes + 1] = code end
  end
  same("effect", reaper.TrackFX_GetCount(track) == 0)
  same("input_effect", reaper.TrackFX_GetRecCount(track) == 0)
  same("fader", value("D_VOL") == 1)
  same("pan", value("D_PAN") == 0 and value("D_DUALPANL") == -1 and value("D_DUALPANR") == 1)
  same("width", value("D_WIDTH") == 1)
  same("mute", value("B_MUTE") == 0)
  same("phase", value("B_PHASE") == 0)
  same("solo", value("I_SOLO") == 0)
  same("solo_defeat", value("B_SOLO_DEFEAT") == 0)
  same("master_send", value("B_MAINSEND") == 1 and value("C_MAINSEND_OFFS") == 0 and value("C_MAINSEND_NCH") == 0)
  same("send", reaper.GetTrackNumSends(track, 0) == 0)
  same("hardware_output", reaper.GetTrackNumSends(track, 1) == 0)
  same("envelope", reaper.CountTrackEnvelopes(track) == 0)
  same("vca", not follows_vca(track))
  local mode, law, taper = value("I_PANMODE"), value("D_PANLAW"), value("I_PANLAW_FLAGS")
  if mode < 0 then mode = config_number("panmode") end
  if law < 0 then law = config_number("panlaw") end
  if taper < 0 then taper = config_number("panlawflags") end
  same("pan_mode", mode == 0 or mode == 3 or mode == 5 or mode == 6)
  same("pan_law", law == 1 or law ~= nil and math.abs(law - math.sqrt(2)) < 1e-4 and mode == 3 and taper == 3)
  return changes
end

-- The highest channel that the track's master send reaches.
local function send_channels(track)
  local count = reaper.GetMediaTrackInfo_Value(track, "C_MAINSEND_NCH")
  if count <= 0 then count = reaper.GetMediaTrackInfo_Value(track, "I_NCHAN") end
  return math.floor(reaper.GetMediaTrackInfo_Value(track, "C_MAINSEND_OFFS") + count)
end
-- END SOUND CHECKS.

local home = os.getenv("HOME") or os.getenv("USERPROFILE")
if not home or home == "" then fail("home directory is unavailable") end
local plan_path = home .. "/.ori-reaper/plan.json"
local result_path = home .. "/.ori-reaper/apply_result.json"
local plan = validate_plan(parse_json(read_bounded(plan_path, MAX_PLAN_BYTES)))

local project, project_path = reaper.EnumProjects(-1, "")
if not project then fail("no open project") end
local name_ok, project_name = reaper.GetProjectName(project, "")
if not name_ok or type(project_name) ~= "string" or project_name:match("^%s*$") then project_name = "[Unsaved project]" end
if project_name ~= plan.inspected_project.name or (project_path or "") ~= plan.inspected_project.path then
  fail("open project does not match the inspected project")
end
local before_count = valid_integer(reaper.GetProjectStateChangeCount(project), 0, MAX_CHANGE_COUNT, "project change count")

-- The live track list, front to back.
local function read_tracks()
  local list = {}
  local track_count = valid_integer(reaper.CountTracks(project), 0, MAX_TRACKS, "track count")
  for index = 0, track_count - 1 do
    local track = reaper.GetTrack(project, index)
    if not track then fail("track disappeared") end
    local ok, name = reaper.GetTrackName(track, "")
    -- REAPER shows a track that has no name as "Track" and its number.
    if not ok or name == "Track " .. tostring(index + 1) then name = "" end
    list[index + 1] = {
      track = track, guid = valid_guid(reaper.GetTrackGUID(track)), name = name,
      folder_depth = math.floor(reaper.GetMediaTrackInfo_Value(track, "I_FOLDERDEPTH")),
    }
  end
  return list
end

local live_tracks = read_tracks()
local tracks = {}
for _, entry in ipairs(live_tracks) do
  if tracks[entry.guid] then fail("duplicate live track GUID") end
  tracks[entry.guid] = entry
end

local markers = {}
local marker_count = valid_integer(reaper.CountProjectMarkers(project), 0, MAX_MARKERS, "marker count")
for enumeration_index = 0, marker_count - 1 do
  local found, is_region, position, region_end, name, id, color = reaper.EnumProjectMarkers3(project, enumeration_index)
  if found == 0 then fail("marker disappeared during preparation") end
  id = valid_integer(id, 0, MAX_MARKER_ID, "live marker ID")
  position = valid_position(position, "live marker position")
  local key = marker_key(is_region, id)
  if markers[key] then fail("duplicate typed live marker ID") end
  markers[key] = {
    id = id,
    is_region = is_region,
    position = position,
    region_end = is_region and valid_position(region_end, "live region end") or 0,
    name = valid_text(name or "", MAX_NAME_BYTES, false, "live marker name"),
    color = math.floor(tonumber(color) or 0),
  }
end

local prepared = {}
local has_mutations = false
local function skipped(item, reason)
  prepared[#prepared + 1] = {id = item.id, verb = item.verb, status = "skipped", reason = reason}
end
local function pending(item, operation)
  prepared[#prepared + 1] = {id = item.id, verb = item.verb, status = "pending", operation = operation}
  has_mutations = true
end

local stale_tracks = {}
local live_parents = group_parents(live_tracks)
local master_channels = reaper.GetMediaTrackInfo_Value(reaper.GetMasterTrack(project), "I_NCHAN")

-- Why a group cannot be made or joined now, or nil. These sentences reach an
-- assistant, so none names anything in the project.
local function group_problem(item)
  local existing = item.target.track_guid
  if #item.payload.tracks == 0 then return "None of its tracks were ticked" end
  if not existing and #item.payload.tracks < 2 then return "Fewer than two of its tracks were ticked" end
  if existing then
    if not tracks[existing] then return "The group is no longer in the project" end
    if tracks[existing].name ~= item.target.snapshot_name then return "The group was renamed since the proposal" end
  end
  for _, entry in ipairs(live_tracks) do
    if reaper.GetMediaTrackInfo_Value(entry.track, "I_SOLO") ~= 0 then
      return "A track is soloed, so a group could change the sound"
    end
  end
  for _, guid in ipairs(item.payload.tracks) do
    local live = tracks[guid]
    if not live then return "A track of the group is no longer in the project" end
    if stale_tracks[guid] then return "A track of the group was renamed since the proposal" end
    if reaper.GetMediaTrackInfo_Value(live.track, "B_SOLO_DEFEAT") ~= 0 then
      return "A track of the group has solo defeat on, so the group would change the sound"
    end
    -- Every group that the move adds to the track's way to the master or takes
    -- from it; one on both ways changes nothing.
    local around, joins = {}, {}
    local group = live_parents[guid]
    while group ~= "" do around[group] = true; group = live_parents[group] end
    group = existing or ""
    while group ~= "" do joins[group] = true; group = live_parents[group] end
    for _, pair in ipairs({{around, joins}, {joins, around}}) do
      for name in pairs(pair[1]) do
        if not pair[2][name] then
          local owner = tracks[name].track
          if #sound_changes(owner) > 0 then
            return "A group that a track would join or leave now changes the sound"
          end
          -- What the group feeds: the group around it, or the master.
          local outer = tracks[live_parents[name]]
          local fed = outer and reaper.GetMediaTrackInfo_Value(outer.track, "I_NCHAN") or master_channels
          if send_channels(live.track) > 2 and reaper.GetMediaTrackInfo_Value(owner, "I_NCHAN") ~= fed then
            return "A track of the group sends more channels than the group passes on"
          end
        end
      end
    end
  end
  return nil
end

-- Moves are one decision: the proposed order was worked out for one track list,
-- so it is applied whole or not at all.
local order = {status = "none"}
for _, item in ipairs(plan.items) do
  if item.verb == "tidy_track" then
    local live = tracks[item.target.track_guid]
    if not live or live.name ~= item.target.snapshot_name then stale_tracks[item.target.track_guid] = true end
  end
end
if plan.track_order then
  order.status = "pending"
  local same = #live_tracks == #plan.track_order.current
  for index, entry in ipairs(plan.track_order.current) do
    local live = live_tracks[index]
    same = same and live ~= nil and live.guid == entry.guid and live.folder_depth == entry.folder_depth
  end
  if not same then
    order.status, order.reason = "skipped", "The track order or a group changed since the proposal"
  else
    for _, guid in ipairs(plan.track_order.movable) do
      if stale_tracks[guid] then
        order.status, order.reason = "skipped", "A track to move was renamed since the proposal"
      end
    end
    for _, item in ipairs(plan.track_order.groups) do
      if group_problem(item) then
        order.status, order.reason = "skipped", "A group to make or join changed since the proposal"
      end
    end
  end
  if order.status == "pending" then has_mutations = true end
end

local in_skipped_group = {}
for _, item in ipairs(plan.items) do
  if item.verb == "group_tracks" and not item.in_order then
    for _, guid in ipairs(item.payload.tracks) do in_skipped_group[guid] = true end
  end
end

for _, item in ipairs(plan.items) do
  if item.verb == "tidy_track" then
    local live = tracks[item.target.track_guid]
    local payload = item.payload
    if not live then
      skipped(item, "The track is no longer in the project")
    elseif stale_tracks[item.target.track_guid] then
      skipped(item, "The track was renamed since the proposal")
    elseif payload.color or payload.new_name then
      local native = payload.color and
        (reaper.ColorToNative(payload.color.red, payload.color.green, payload.color.blue) | CUSTOM_COLOR_FLAG)
      pending(item, function()
        if native and not reaper.SetMediaTrackInfo_Value(live.track, "I_CUSTOMCOLOR", native) then return false end
        if payload.new_name then
          return (reaper.GetSetMediaTrackInfo_String(live.track, "P_NAME", payload.new_name, true))
        end
        return true
      end)
      prepared[#prepared].moves = payload.move
    elseif order.status == "skipped" then
      skipped(item, order.reason)
    elseif order.status == "pending" and plan.track_order.moved[item.target.track_guid] then
      -- Settled by the move itself.
      prepared[#prepared + 1] = {id = item.id, verb = item.verb, status = "pending", moves = true}
    elseif in_skipped_group[item.target.track_guid] then
      skipped(item, "Its group was skipped")
    else
      -- Its place was its only change, and the rows left out keep it there.
      skipped(item, "Nothing to move with the rows that were ticked")
    end
  elseif item.verb == "group_tracks" then
    local problem = group_problem(item)
    if problem then
      skipped(item, problem)
    elseif item.in_order and order.status == "pending" then
      prepared[#prepared + 1] = {id = item.id, verb = item.verb, status = "pending", moves = true}
    else
      skipped(item, order.reason or "The group changed since the proposal")
    end
  elseif item.verb == "rename_marker" or item.verb == "rename_region" then
    local is_region = item.verb == "rename_region"
    local current = markers[marker_key(is_region, item.target.marker_id)]
    if not current then
      skipped(item, is_region and "region ID no longer exists" or "marker ID no longer exists")
    elseif current.name ~= item.target.snapshot_name then
      skipped(item, "snapshot name changed")
    else
      local new_name = item.payload.new_name
      pending(item, function()
        return reaper.SetProjectMarker3(
          project, current.id, current.is_region, current.position, current.region_end, new_name, current.color
        )
      end)
    end
  else
    local current = markers[marker_key(false, item.target.marker_id)]
    local survivor = markers[marker_key(false, item.payload.survivor_marker_id)]
    if not current then
      skipped(item, "marker ID no longer exists")
    elseif current.name ~= item.target.snapshot_name then
      skipped(item, "snapshot name changed")
    elseif current.position ~= item.target.snapshot_position_seconds then
      skipped(item, "snapshot position changed")
    elseif not survivor then
      skipped(item, "surviving marker no longer exists")
    elseif survivor.position ~= current.position then
      skipped(item, "markers are no longer at the exact same position")
    elseif survivor.name ~= current.name and survivor.name ~= "" and current.name ~= "" then
      skipped(item, "markers are no longer exact duplicates")
    else
      pending(item, function()
        return reaper.DeleteProjectMarker(project, current.id, false)
      end)
    end
  end
end

-- Moves the children of one group, front to back, each to just before the
-- sibling that holds its place. Nothing is ever dropped at the open end of a
-- group, so REAPER keeps every group as it is (see the track-order spike).
local function move_children(siblings, wanted)
  for position = 1, #wanted - 1 do
    if siblings[position] ~= wanted[position] then
      reaper.SetOnlyTrackSelected(tracks[wanted[position]].track)
      local before = reaper.GetMediaTrackInfo_Value(tracks[siblings[position]].track, "IP_TRACKNUMBER") - 1
      if not reaper.ReorderSelectedTracks(math.floor(before), 0) then error("REAPER refused to move a track", 0) end
      for index = position, #siblings do
        if siblings[index] == wanted[position] then table.remove(siblings, index); break end
      end
      table.insert(siblings, position, wanted[position])
    end
  end
end

-- Makes the group of an item where its first track is and puts it in tracks under
-- the item's ID. It is empty and neutral: no defaults, 0 dB, a pan law of its own,
-- because a project's pan law would lower everything in it, and as many channels
-- as the master.
local new_tracks = {}
local function make_group(item)
  local first = tracks[item.payload.tracks[1]].track
  local index = math.floor(reaper.GetMediaTrackInfo_Value(first, "IP_TRACKNUMBER")) - 1
  reaper.InsertTrackAtIndex(index, false)
  local group = reaper.GetTrack(project, index)
  local guid = group and valid_guid(reaper.GetTrackGUID(group))
  if not guid or tracks[guid] then error("REAPER did not make the group", 0) end
  new_tracks[#new_tracks + 1] = {track = group, guid = guid, item = item}
  tracks[item.id] = new_tracks[#new_tracks]
  local color = item.payload.color
  local native = reaper.ColorToNative(color.red, color.green, color.blue) | CUSTOM_COLOR_FLAG
  if not (reaper.GetSetMediaTrackInfo_String(group, "P_NAME", item.payload.new_name, true)) or
      not reaper.SetMediaTrackInfo_Value(group, "I_CUSTOMCOLOR", native) or
      not reaper.SetMediaTrackInfo_Value(group, "D_PANLAW", 1) or
      not reaper.SetMediaTrackInfo_Value(group, "I_NCHAN", master_channels) then
    error("REAPER refused to set up the group", 0)
  end
end

-- Puts a track in a group: before the first track in it, or, when the group has
-- none, right behind the group's own track, which REAPER then makes a group.
local function join_group(guid, group)
  local first
  local list = read_tracks()
  local parents = group_parents(list)
  local group_guid = tracks[group].guid
  for _, entry in ipairs(list) do
    if parents[entry.guid] == group_guid then first = entry.track; break end
  end
  local before = reaper.GetMediaTrackInfo_Value(first or tracks[group].track, "IP_TRACKNUMBER")
  if first then before = before - 1 end
  reaper.SetOnlyTrackSelected(tracks[guid].track)
  if not reaper.ReorderSelectedTracks(math.floor(before), first and 0 or 1) then error("REAPER refused to move a track", 0) end
end

local function move_tracks()
  local plan_order = plan.track_order
  for _, item in ipairs(plan_order.groups) do
    if not item.target.track_guid then make_group(item) end
    -- Each goes to the front, so the last one first leaves them in order.
    for index = #item.payload.tracks, 1, -1 do join_group(item.payload.tracks[index], item.group) end
  end

  local names = {}
  for _, entry in ipairs(new_tracks) do names[entry.guid] = entry.item.id end
  local list = read_tracks()
  local parents = group_parents(list)
  local siblings, wanted, groups = {}, {}, {}
  for _, entry in ipairs(list) do
    local name = names[entry.guid] or entry.guid
    local parent = names[parents[entry.guid]] or parents[entry.guid]
    if parent ~= plan_order.wanted[name] then error("a track did not end up in its group", 0) end
    if not siblings[parent] then siblings[parent], wanted[parent] = {}, {}; groups[#groups + 1] = parent end
    table.insert(siblings[parent], name)
  end
  for _, name in ipairs(plan_order.proposed) do table.insert(wanted[plan_order.wanted[name]], name) end
  for _, group in ipairs(groups) do move_children(siblings[group], wanted[group]) end

  local moved = read_tracks()
  local moved_parents = group_parents(moved)
  if #moved ~= #plan_order.proposed then error("the tracks did not end up in the proposed order", 0) end
  for index, name in ipairs(plan_order.proposed) do
    local guid = moved[index].guid
    local parent = moved_parents[guid]
    if (names[guid] or guid) ~= name or (names[parent] or parent) ~= plan_order.wanted[name] then
      error("the tracks did not end up in the proposed order", 0)
    end
  end
  for _, entry in ipairs(new_tracks) do
    if #sound_changes(entry.track) > 0 or
        reaper.GetMediaTrackInfo_Value(entry.track, "I_NCHAN") ~= master_channels then
      error("the new group would change the sound", 0)
    end
  end
end

local function apply_order()
  local selected = {}
  for _, entry in ipairs(live_tracks) do selected[entry.guid] = reaper.IsTrackSelected(entry.track) end
  reaper.PreventUIRefresh(1)
  local ok, move_error = pcall(move_tracks)
  local restored, restore_error = pcall(function()
    for _, entry in ipairs(live_tracks) do reaper.SetTrackSelected(entry.track, selected[entry.guid]) end
    for _, entry in ipairs(new_tracks) do reaper.SetTrackSelected(entry.track, false) end
  end)
  reaper.PreventUIRefresh(-1)
  if ok and restored then
    order.status = "applied"
  else
    order.status = "failed"
    order.error = tostring(not ok and move_error or restore_error)
  end
end

local function apply()
  for _, item in ipairs(prepared) do
    if item.status == "pending" and item.operation then
      local ok, result = pcall(item.operation)
      item.operation = nil
      if ok and result ~= false then
        item.status = "applied"
      else
        item.status = "failed"
        item.error = tostring(ok and "REAPER API refused the change" or result)
      end
    end
  end
  if order.status == "pending" then apply_order() end
  for _, item in ipairs(prepared) do
    if item.moves and (item.status == "pending" or item.status == "applied") then
      if order.status == "failed" then
        item.status, item.error = "failed", order.error
      elseif item.status == "pending" then
        item.status = "applied"
      end
    end
  end
end

local function json_string(value)
  return '"' .. tostring(value):gsub('[%z\1-\31\\"]', function(character)
    local escapes = {['"'] = '\\"', ['\\'] = '\\\\', ['\b'] = '\\b', ['\f'] = '\\f', ['\n'] = '\\n', ['\r'] = '\\r', ['\t'] = '\\t'}
    return escapes[character] or string.format('\\u%04x', string.byte(character))
  end) .. '"'
end

local function result_text(value, fallback)
  local text = tostring(value or "")
  if text:match("^%s*$") then text = fallback end
  if #text > MAX_RESULT_TEXT_BYTES then text = text:sub(1, MAX_RESULT_TEXT_BYTES) end
  return text
end

local function write_result_atomic(body)
  if #body > MAX_RESULT_BYTES then fail("apply result exceeds limit") end
  local token = tostring(project):gsub("[^%w]", "") .. "-" .. tostring(os.time())
  local temp_path = home .. "/.ori-reaper/.apply_result.json.tmp-" .. token
  os.remove(temp_path)
  local file, open_error = io.open(temp_path, "wb")
  if not file then fail("temporary apply result: " .. tostring(open_error)) end
  local wrote, write_error = file:write(body)
  if not wrote then file:close(); os.remove(temp_path); fail("write apply result: " .. tostring(write_error)) end
  local closed, close_error = file:close()
  if not closed then os.remove(temp_path); fail("close apply result: " .. tostring(close_error)) end
  local renamed, rename_error = os.rename(temp_path, result_path)
  if not renamed then os.remove(temp_path); fail("replace apply result: " .. tostring(rename_error)) end
end

local function finalize(after_count, fatal_error)
  after_count = valid_integer(after_count, before_count, MAX_CHANGE_COUNT, "final project change count")
  if fatal_error then
    for _, item in ipairs(prepared) do
      if item.status == "pending" then
        item.status = "failed"
        item.error = result_text(fatal_error, "tidy apply failed")
      end
    end
    if order.status == "pending" then order.status, order.error = "failed", fatal_error end
  end
  if order.status == "pending" then fail("apply result contains a pending order") end

  local parts = {
    '{"schema_version":', tostring(SCHEMA_VERSION), ',"plan_id":', json_string(plan.plan_id),
    ',"project_change_count_before":', tostring(before_count),
    ',"project_change_count_after":', tostring(after_count),
    ',"order":{"status":', json_string(order.status),
  }
  if order.status == "skipped" then
    parts[#parts + 1] = ',"reason":' .. json_string(result_text(order.reason, "track order changed"))
  elseif order.status == "failed" then
    parts[#parts + 1] = ',"error":' .. json_string(result_text(order.error, "REAPER API failed"))
  end
  parts[#parts + 1] = '},"items":['
  for index, item in ipairs(prepared) do
    if item.status == "pending" then fail("apply result contains a pending item") end
    if index > 1 then parts[#parts + 1] = ',' end
    parts[#parts + 1] = '{"id":' .. json_string(item.id) .. ',"verb":' .. json_string(item.verb) ..
      ',"status":' .. json_string(item.status)
    if item.status == "skipped" then
      parts[#parts + 1] = ',"reason":' .. json_string(result_text(item.reason, "target changed"))
    elseif item.status == "failed" then
      parts[#parts + 1] = ',"error":' .. json_string(result_text(item.error, "REAPER API failed"))
    end
    parts[#parts + 1] = '}'
  end
  parts[#parts + 1] = ']}\n'
  write_result_atomic(table.concat(parts))
end

return {
  project = project,
  has_mutations = has_mutations,
  apply = apply,
  finalize = finalize,
}
