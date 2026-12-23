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

function normalizeRow(row) {
  return {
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
  };
}

// The rows stay as the plugin sent them: a row is picked by its number among
// the ones that can be ticked, so dropping one would pick another track. Every
// row starts ticked but the groups that the session rules do not tick.
export function normalizeProposal(value = {}) {
  const state = STATES.has(value.state) ? value.state : "none";
  const id = safeText(value.proposal_id, 64);
  const rows = (Array.isArray(value.rows) ? value.rows : []).map(normalizeRow);
  let number = 0;
  for (const row of rows) row.number = row.selectable ? (number += 1) : 0;
  const tracks = rows.filter((row) => row.track);
  trackLevels(tracks).forEach((level, index) => {
    tracks[index].level = level;
  });
  const open = state === "open" && Boolean(id) && number > 0;
  return {
    id,
    state,
    outdatedBy: value.outdated_by === "rules" ? "rules" : "version",
    open,
    conventionsNote: safeText(value.conventions_note, 2048),
    unplaced: safeCount(value.unplaced_count),
    rows,
    selectable: number,
    selected: new Set(
      open
        ? rows
            .filter((row) => row.number && (!row.group || row.ticked))
            .map((row) => row.number)
        : [],
    ),
    lastReport: normalizeReport(value.last_report),
  };
}

// Reads every page of a proposal through read(input).
export async function readProposal(read) {
  const first = await read({});
  const rows = [...(first.rows || [])];
  while (rows.length < (first.total_rows || 0)) {
    const page = await read({
      proposal_id: first.proposal_id,
      offset: rows.length,
    });
    if (!page.rows?.length) throw new Error("The proposal is incomplete.");
    rows.push(...page.rows);
  }
  return normalizeProposal({ ...first, rows });
}

export function toggleSelection(proposal, number, checked) {
  const selected = new Set(proposal.selected);
  if (checked) selected.add(number);
  else selected.delete(number);
  return { ...proposal, selected };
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

// Place before and after for each row, counted from 1; null for a marker. A new
// group has no place before, and none after until enough of its tracks join.
export function trackPlaces(proposal) {
  const tracks = proposal.rows.filter((row) => row.track);
  const groups = tickedGroups(proposal);
  const ticked = new Set(selection(proposal));
  const open = openRows(proposal);
  const after = [];
  trackOrder(
    tracks.map((row) => ({
      depth: row.depth,
      kind: row.kindOrder,
      ticked: ticked.has(row.number),
      idle: !open.has(row.number),
      joins: row.joins,
    })),
    groups.map((row) => ({ kind: row.kindOrder, at: row.groupPlace - 1 })),
  ).forEach((index, place) => (after[index] = place + 1));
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
export function applyVariables(proposal) {
  if (!canApply(proposal)) return null;
  const numbers = selection(proposal);
  const ranges = [];
  for (const number of numbers) {
    const last = ranges.at(-1);
    if (last && last[1] === number - 1) last[1] = number;
    else ranges.push([number, number]);
  }
  return {
    proposal_id: proposal.id,
    selected_rows: ranges
      .map(([first, last]) =>
        first === last ? `${first}` : `${first}-${last}`,
      )
      .join(","),
    selected_count: numbers.length,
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

export function proposalMessage(proposal) {
  switch (proposal?.state) {
    case "open": {
      const count = proposal.selectable;
      const groupRows = proposal.rows.filter((row) => row.group);
      let groups = "";
      if (groupRows.some((row) => !row.ticked))
        groups = groupRows.some((row) => row.ticked)
          ? " Groups are ticked as your session rules say: tick one to put its tracks in it."
          : " Groups start unticked: tick one to put its tracks in it.";
      else if (groupRows.length)
        groups = " Groups are ticked as your session rules say.";
      const changes = `${count} change${count === 1 ? "" : "s"} ready for review.${groups}`;
      if (!proposal.unplaced) return changes;
      return `${changes} ${proposal.unplaced} track${proposal.unplaced === 1 ? " is" : "s are"} left alone because no word places ${proposal.unplaced === 1 ? "it" : "them"}.`;
    }
    case "outdated":
      return proposal.outdatedBy === "rules"
        ? "This proposal is out of date: the session rules or the type of this project changed after it was made. Run a fresh survey."
        : "This proposal was made by an earlier version. Run a fresh survey.";
    case "already_tidy":
      return "The latest survey found nothing to change.";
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
  return {
    needed: status?.needs_type === true,
    chosen: typeOf(status?.project_type),
    all: (Array.isArray(status?.types) ? status.types : [])
      .map(typeOf)
      .filter(Boolean),
  };
}

// What makes the panel read the proposal again. The types are left out: another
// list of them changes no row, and a read ticks every row again.
export function proposalKey(status) {
  return JSON.stringify({
    ...status,
    needs_type: undefined,
    project_type: undefined,
    types: undefined,
  });
}
