import { trackLevels, trackOrder } from "./order.js";

const STATES = new Set([
  "none",
  "open",
  "outdated",
  "dismissed",
  "superseded",
  "already_tidy",
  "applied",
  "apply_skipped",
  "apply_failed",
]);

function safeText(value, maximum) {
  const text = typeof value === "string" ? value.trim() : "";
  return text && text.length <= maximum ? text : "";
}

function safeCount(value) {
  return Number.isInteger(value) && value > 0 ? value : 0;
}

function safeColor(value) {
  const parts = [value?.red, value?.green, value?.blue];
  return parts.every(
    (part) => Number.isInteger(part) && part >= 0 && part <= 255,
  )
    ? parts
    : null;
}

export function normalizeReport(value) {
  if (!value || typeof value !== "object") return null;
  const outcome = safeText(value.outcome, 32);
  if (!["applied", "partial", "fully_skipped", "failed"].includes(outcome))
    return null;
  return {
    outcome,
    applied: safeCount(value.applied_count),
    skipped: safeCount(value.skipped_count),
    failed: safeCount(value.failed_count),
    orderStatus: safeText(value.order_status, 16),
    orderDetail: safeText(value.order_detail, 512),
    items: (Array.isArray(value.items) ? value.items : [])
      .map((item) => ({
        name: safeText(item?.name, 1100),
        status: safeText(item?.status, 16),
        detail: safeText(item?.detail, 512),
      }))
      .filter(
        (item) => item.name && ["skipped", "failed"].includes(item.status),
      ),
    notListed: safeCount(value.not_listed),
    freshSurveyRecommended: value.fresh_survey_recommended === true,
    undoSummary: safeText(value.undo_summary, 256),
  };
}

const FIXES = ["kind", "name", "place", "color"];

function normalizeRow(row) {
  return {
    // The place names a track for a fix, as the survey read it.
    place: safeCount(row?.place),
    kindId: safeText(row?.kind_id, 64),
    fixed: FIXES.filter((fix) => row?.fixed?.includes?.(fix)),
    ruleWord: safeText(row?.rule_word, 160),
    ruleFrom: safeText(row?.rule_from, 64),
    selectable: row?.selectable === true,
    track: row?.type === "track",
    group: row?.type === "group",
    label: safeText(row?.label, 512),
    name: safeText(row?.name, 512),
    newName: safeText(row?.new_name, 512),
    removed: row?.removed === true,
    color: safeColor(row?.color),
    newColor: safeColor(row?.new_color),
    depth: Number.isInteger(row?.depth) ? row.depth : 0,
    kind: safeText(row?.kind, 64),
    kindOrder: safeCount(row?.kind_order),
    joins: row?.joins === true,
    groupOnly: row?.group_only === true,
    ticked: row?.ticked === true,
    groupPlace: safeCount(row?.group_place),
    reason: safeText(row?.reason, 1024),
    // The assistant guessed the kind, and what came of a track that it was shown.
    guess: row?.guess === true,
    assistant: safeText(row?.assistant, 200),
  };
}

// What stays the same about a row when a fix makes the proposal again.
function rowKey(row) {
  if (row.track) return `track:${row.place}`;
  if (row.group) return `group:${row.kindId || row.kindOrder}`;
  return `marker:${row.label}`;
}

// A guess that the person gave a name or a place of their own is one they work with.
function untouchedGuess(row) {
  return (
    row.guess && !row.fixed.includes("name") && !row.fixed.includes("place")
  );
}

// A tick that was set on a track before is no tick on the assistant's guess for it,
// and one on the guess is none on the name that they gave it since.
function tickKey(row) {
  if (!row.guess) return row.key;
  return `${untouchedGuess(row) ? "guess" : "own"}:${row.place}`;
}

function startsTicked(row) {
  return !untouchedGuess(row) && (!row.group || row.ticked);
}

function normalizeKind(value) {
  const id = safeText(value?.id, 64);
  const name = safeText(value?.name, 64);
  const color = safeColor(value?.color);
  return id && name && color ? { id, name, color } : null;
}

// The rows stay as the plugin sent them: a row is picked by its number among
// the ones that can be ticked, so dropping one would pick another track. Every
// row starts ticked but the assistant's guesses and the groups that the session
// rules do not tick. The ticks that the person set on the same proposal before stay.
export function normalizeProposal(value = {}, before = null) {
  const state = STATES.has(value.state) ? value.state : "none";
  const id = safeText(value.proposal_id, 64);
  const rows = (Array.isArray(value.rows) ? value.rows : []).map(normalizeRow);
  let number = 0;
  for (const row of rows) row.number = row.selectable ? (number += 1) : 0;
  const tracks = rows.filter((row) => row.track);
  trackLevels(tracks).forEach((level, index) => {
    tracks[index].level = level;
  });
  for (const row of rows) row.key = rowKey(row);
  const open = state === "open" && Boolean(id) && number > 0;
  const ticks = new Map(before && before.id === id ? before.ticks : []);
  return {
    id,
    revision: safeCount(value.revision),
    fixable: value.fixable === true && (open || state === "already_tidy"),
    kinds: (Array.isArray(value.kinds) ? value.kinds : [])
      .map(normalizeKind)
      .filter(Boolean),
    moves: (Array.isArray(value.moves) ? value.moves : [])
      .filter((move) => safeCount(move?.place) && Number.isInteger(move?.by))
      .map((move) => ({ at: move.place - 1, by: move.by })),
    ticks,
    state,
    outdatedBy: value.outdated_by === "rules" ? "rules" : "version",
    open,
    conventionsNote: safeText(value.conventions_note, 2048),
    assistantNote: safeText(value.assistant_note, 1500),
    unplaced: safeCount(value.unplaced_count),
    rows,
    selectable: number,
    selected: new Set(
      open
        ? rows
            .filter(
              (row) =>
                row.number && (ticks.get(tickKey(row)) ?? startsTicked(row)),
            )
            .map((row) => row.number)
        : [],
    ),
    lastReport: normalizeReport(value.last_report),
  };
}

// Reads every page of a proposal through read(input).
// before() is asked at the end, so that a tick set while the pages arrive counts.
export async function readProposal(read, before = () => null) {
  const first = await read({});
  const rows = [...(first.rows || [])];
  while (rows.length < (first.total_rows || 0)) {
    const page = await read({
      proposal_id: first.proposal_id,
      offset: rows.length,
    });
    if ((page.revision || 0) !== (first.revision || 0))
      throw new Error("The proposal changed while it was read.");
    if (!page.rows?.length) throw new Error("The proposal is incomplete.");
    rows.push(...page.rows);
  }
  return normalizeProposal({ ...first, rows }, before());
}

export function toggleSelection(proposal, number, checked) {
  const selected = new Set(proposal.selected);
  if (checked) selected.add(number);
  else selected.delete(number);
  const ticks = new Map(proposal.ticks);
  const row = proposal.rows.find((candidate) => candidate.number === number);
  if (row) ticks.set(tickKey(row), checked);
  return { ...proposal, selected, ticks };
}

// The kinds whose group row is ticked.
function tickedGroups(proposal) {
  return proposal.rows.filter(
    (row) => row.group && proposal.selected.has(row.number),
  );
}

// The rows that can be ticked now. A track that only its group would change has
// nothing to do until the group's row is ticked.
export function openRows(proposal) {
  const kinds = new Set(tickedGroups(proposal).map((row) => row.kindOrder));
  return new Set(
    proposal.rows
      .filter(
        (row) => row.number && (!row.groupOnly || kinds.has(row.kindOrder)),
      )
      .map((row) => row.number),
  );
}

// What an apply would carry out, as rising row numbers.
export function selection(proposal) {
  return [...openRows(proposal)].filter((number) =>
    proposal.selected.has(number),
  );
}

export function canApply(proposal) {
  return Boolean(proposal?.open && selection(proposal).length > 0);
}

function arrangedTracks(proposal, moves, forced = null) {
  const ticked = new Set(selection(proposal));
  const open = openRows(proposal);
  return trackOrder(
    proposal.rows
      .filter((row) => row.track)
      .map((row) => ({
        depth: row.depth,
        kind: row.kindOrder,
        ticked: row === forced || ticked.has(row.number),
        // A guess that is not ticked is like a track that nothing places.
        idle: !row.guess && !open.has(row.number),
        joins: row.joins,
      })),
    tickedGroups(proposal).map((row) => ({
      kind: row.kindOrder,
      at: row.groupPlace - 1,
    })),
    moves,
  );
}

// Whether one step up (-1) or down (1) changes anything. A row that is left out
// stays where it is, and a group's tracks do not leave it.
export function canMove(proposal, row, by) {
  if (!proposal.open || !proposal.fixable || !row.track) return false;
  if (row.number && !proposal.selected.has(row.number)) return false;
  const before = arrangedTracks(proposal, proposal.moves, row);
  const after = arrangedTracks(
    proposal,
    [...proposal.moves, { at: row.place - 1, by }],
    row,
  );
  return before.some((index, place) => index !== after[place]);
}

// The place that a guess would get if it were ticked now as well, or 0 for a row
// that is no guess or is ticked already.
export function guessPlace(proposal, row) {
  if (!row.guess || !row.number || selection(proposal).includes(row.number))
    return 0;
  const tracks = proposal.rows.filter((candidate) => candidate.track);
  const order = arrangedTracks(proposal, proposal.moves, row);
  return order.indexOf(tracks.indexOf(row)) + 1;
}

// Place before and after for each row, counted from 1; null for a marker. A new
// group has no place before, and none after until enough of its tracks join.
export function trackPlaces(proposal) {
  const tracks = proposal.rows.filter((row) => row.track);
  const groups = tickedGroups(proposal);
  const after = [];
  arrangedTracks(proposal, proposal.moves).forEach(
    (index, place) => (after[index] = place + 1),
  );
  let index = -1;
  return proposal.rows.map((row) => {
    if (row.group) {
      const position = groups.indexOf(row);
      const made = position < 0 ? 0 : after[tracks.length + position] || 0;
      return {
        before: row.groupPlace,
        after: row.groupPlace ? after[row.groupPlace - 1] : made,
      };
    }
    if (!row.track) return null;
    index += 1;
    return { before: index + 1, after: after[index] };
  });
}

// "1-40,42": short enough for an assistant to copy, with a count to check it.
export function selectedRows(proposal) {
  const numbers = selection(proposal);
  const ranges = [];
  for (const number of numbers) {
    const last = ranges.at(-1);
    if (last && last[1] === number - 1) last[1] = number;
    else ranges.push([number, number]);
  }
  return {
    selected_rows: ranges
      .map(([first, last]) =>
        first === last ? `${first}` : `${first}-${last}`,
      )
      .join(","),
    selected_count: numbers.length,
  };
}

// The revision holds the numbers to the rows that are shown.
export function applyVariables(proposal) {
  if (!canApply(proposal)) return null;
  return {
    proposal_id: proposal.id,
    proposal_revision: proposal.revision,
    ...selectedRows(proposal),
  };
}

export function reportSummary(report) {
  const parts = [`${report.applied} applied`];
  if (report.skipped) parts.push(`${report.skipped} skipped`);
  if (report.failed) parts.push(`${report.failed} failed`);
  const order = {
    applied: " Tracks were put in order.",
    skipped: ` No track was moved. ${report.orderDetail}.`,
    failed: ` The track order failed. ${report.orderDetail}`,
  }[report.orderStatus];
  return `${parts.join(", ")}.${order || ""}`;
}

function unplacedNote(count) {
  if (!count) return "";
  return count === 1
    ? " 1 track is left alone because no word places it."
    : ` ${count} tracks are left alone because no word places them.`;
}

function guessNote(count) {
  if (!count) return "";
  return count === 1
    ? " 1 guess of the REAPER Assistant starts unticked: tick it if you agree."
    : ` ${count} guesses of the REAPER Assistant start unticked: tick the ones you agree with.`;
}

function surveyFirst(proposal) {
  return proposal.fixable || !proposal.rows.length
    ? ""
    : " To change a row yourself, run a fresh survey first.";
}

// What the person changed on a row, or nothing.
export function fixedNote(row) {
  const own = row.fixed.filter((fix) => fix !== "color");
  const parts = [];
  if (own.length)
    parts.push(
      `its ${own.length > 1 ? `${own.slice(0, -1).join(", ")} and ` : ""}${own.at(-1)}`,
    );
  if (row.fixed.includes("color")) parts.push(`the color of ${row.kind}`);
  return parts.length ? `You changed ${parts.join(", and ")}.` : "";
}

export function proposalMessage(proposal) {
  switch (proposal?.state) {
    case "open": {
      const guesses = proposal.rows.filter(
        (row) => untouchedGuess(row) && row.number,
      ).length;
      const count = proposal.selectable - guesses;
      const groupRows = proposal.rows.filter((row) => row.group);
      let groups = "";
      if (groupRows.some((row) => !row.ticked))
        groups = groupRows.some((row) => row.ticked)
          ? " Groups are ticked as your session rules say: tick one to put its tracks in it."
          : " Groups start unticked: tick one to put its tracks in it.";
      else if (groupRows.length)
        groups = " Groups are ticked as your session rules say.";
      const changes = count
        ? `${count} change${count === 1 ? "" : "s"} ready for review.${groups}`
        : "Your session rules change nothing here.";
      return `${changes}${guessNote(guesses)}${unplacedNote(proposal.unplaced)}${surveyFirst(proposal)}`;
    }
    case "outdated":
      return proposal.outdatedBy === "rules"
        ? "This proposal is out of date: the session rules or the type of this project changed after it was made. Run a fresh survey."
        : "This proposal was made by an earlier version. Run a fresh survey.";
    case "already_tidy":
      return `The latest survey found nothing to change.${unplacedNote(proposal.unplaced)}${surveyFirst(proposal)}`;
    case "dismissed":
      return "The latest proposal was dismissed. REAPER was not changed.";
    case "superseded":
      return "This proposal was superseded by a newer survey.";
    case "applied":
      return "The reviewed proposal has been applied.";
    case "apply_skipped":
      return "No selected row was changed. Run a fresh survey.";
    case "apply_failed":
      return "The latest apply reported failures. Review the report below.";
    default:
      return "Run a survey to compare the open project with your session rules.";
  }
}

export function normalizeTypes(status) {
  const typeOf = (value) => {
    const id = safeText(value?.id, 64);
    const name = safeText(value?.name, 64);
    return id && name ? { id, name } : null;
  };
  const all = (Array.isArray(status?.types) ? status.types : [])
    .map(typeOf)
    .filter(Boolean);
  // Which type is suggested, and why, is the plugin's answer: nothing is worked
  // out here.
  const id = safeText(status?.suggested_type?.id, 64);
  const reason = safeText(status?.suggested_type?.reason, 300);
  return {
    needed: status?.needs_type === true,
    chosen: typeOf(status?.project_type),
    all,
    suggested:
      reason && all.some((type) => type.id === id) ? { id, reason } : null,
  };
}

// What makes the panel read the proposal again. The types are left out: another
// list of them changes no row.
export function proposalKey(status) {
  return JSON.stringify({
    ...status,
    needs_type: undefined,
    project_type: undefined,
    types: undefined,
    suggested_type: undefined,
  });
}
