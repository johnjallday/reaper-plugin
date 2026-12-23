import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { trackLevels, trackOrder } from "./order.js";
import {
  applyVariables,
  canApply,
  normalizeProposal,
  normalizeReport,
  normalizeTypes,
  proposalKey,
  proposalMessage,
  openRows,
  readProposal,
  reportSummary,
  toggleSelection,
  trackPlaces,
} from "./model.js";

const track = (name, kindOrder, extra = {}) => ({
  selectable: kindOrder > 0,
  type: "track",
  name,
  depth: 0,
  kind_order: kindOrder,
  reason: "a reason",
  ...extra,
});

const open = (rows, extra = {}) =>
  normalizeProposal({ proposal_id: "p-1", state: "open", rows, ...extra });

test("the panel orders tracks as the plugin does", async () => {
  const cases = JSON.parse(
    await readFile(
      new URL(
        "../../internal/reaper/testdata/tidy_order_cases.json",
        import.meta.url,
      ),
      "utf8",
    ),
  );
  assert.ok(cases.length > 0);
  for (const { name, rows, groups, order } of cases)
    assert.deepEqual(trackOrder(rows, groups), order, name);
});

test("tracks inside groups are indented", () => {
  assert.deepEqual(
    trackLevels([{ depth: 1 }, { depth: 1 }, { depth: -2 }, { depth: 0 }]),
    [0, 1, 2, 0],
  );
});

test("an open proposal starts with every row that can be ticked ticked", () => {
  const proposal = open(
    [track("Vox", 5), track("Mystery", 0), track("Kick", 1)],
    { unplaced_count: 1, plan: { forbidden: true } },
  );
  assert.equal(proposal.open, true);
  assert.deepEqual([...proposal.selected], [1, 2]);
  assert.deepEqual(
    proposal.rows.map((row) => row.number),
    [1, 0, 2],
  );
  assert.equal("plan" in proposal, false);
  assert.equal(
    proposalMessage(proposal),
    "2 changes ready for review. 1 track is left alone because no word places it.",
  );
});

test("places follow the ticked rows", () => {
  let proposal = open([
    track("Vox", 5),
    track("Mystery", 0),
    track("Kick", 1),
    { selectable: true, type: "marker", label: "Marker 1", name: "chorus" },
  ]);
  assert.deepEqual(trackPlaces(proposal), [
    { before: 1, after: 3 },
    { before: 2, after: 2 },
    { before: 3, after: 1 },
    null,
  ]);
  proposal = toggleSelection(proposal, 1, false);
  assert.deepEqual(
    trackPlaces(proposal).map((place) => place?.after),
    [1, 2, 3, undefined],
  );
});

const group = (kindOrder, extra = {}) => ({
  selectable: true,
  type: "group",
  label: "New group",
  name: "Drums",
  depth: 0,
  kind_order: kindOrder,
  reason: "2 loose tracks",
  ...extra,
});

test("a group starts unticked, and its tracks can stay out of it", () => {
  let proposal = open([
    group(1),
    track("Vox", 5),
    track("Kick", 1, { joins: true }),
    track("Snare", 1, { joins: true, group_only: true }),
    track("Tom", 1, { joins: true, group_only: true }),
  ]);
  const places = () => trackPlaces(proposal).map((place) => place.after);
  assert.match(proposalMessage(proposal), /Groups start unticked/);
  // Snare and Tom have nothing to do without the group.
  assert.deepEqual([...openRows(proposal)], [1, 2, 3]);
  assert.equal(applyVariables(proposal).selected_rows, "2-3");
  assert.deepEqual(places(), [0, 2, 1, 3, 4]);

  proposal = toggleSelection(proposal, 1, true);
  assert.deepEqual(applyVariables(proposal), {
    proposal_id: "p-1",
    selected_rows: "1-5",
    selected_count: 5,
  });
  assert.deepEqual(places(), [1, 5, 2, 3, 4]);

  proposal = toggleSelection(proposal, 4, false);
  assert.equal(applyVariables(proposal).selected_rows, "1-3,5");
  // Snare stays loose, behind the group and the vocal.
  assert.deepEqual(places(), [1, 4, 2, 5, 3]);

  // One track makes no group.
  proposal = toggleSelection(proposal, 5, false);
  assert.equal(places()[0], 0);
});

test("a track joins the group that is there", () => {
  let proposal = open([
    group(1, { label: "Group", group_place: 2 }),
    track("Kick", 1, { joins: true, group_only: true }),
    track("Drums", 0, { depth: 1 }),
    track("Snare", 1, { depth: -1 }),
  ]);
  assert.equal(canApply(proposal), true);
  proposal = toggleSelection(proposal, 1, true);
  assert.deepEqual(trackPlaces(proposal), [
    { before: 2, after: 1 },
    { before: 1, after: 3 },
    { before: 2, after: 1 },
    { before: 3, after: 2 },
  ]);
});

test("the selection is sent as ranges with a count", () => {
  let proposal = open(
    Array.from({ length: 6 }, (_, index) => track(`Vox ${index}`, 5)),
  );
  assert.deepEqual(applyVariables(proposal), {
    proposal_id: "p-1",
    selected_rows: "1-6",
    selected_count: 6,
  });
  proposal = toggleSelection(proposal, 3, false);
  proposal = toggleSelection(proposal, 5, false);
  assert.equal(applyVariables(proposal).selected_rows, "1-2,4,6");
  proposal = toggleSelection(proposal, 5, true);
  assert.deepEqual(applyVariables(proposal), {
    proposal_id: "p-1",
    selected_rows: "1-2,4-6",
    selected_count: 5,
  });
  for (const number of [1, 2, 4, 5, 6])
    proposal = toggleSelection(proposal, number, false);
  assert.equal(canApply(proposal), false);
  assert.equal(applyVariables(proposal), null);
});

test("a long proposal is read page by page", async () => {
  const rows = Array.from({ length: 5 }, (_, index) => track(`${index}`, 1));
  const asked = [];
  const read = async (input) => {
    asked.push(input);
    const offset = input.offset || 0;
    return {
      proposal_id: "p-1",
      state: "open",
      total_rows: 5,
      rows: rows.slice(offset, offset + 2),
    };
  };
  const proposal = await readProposal(read);
  assert.deepEqual(
    proposal.rows.map((row) => row.name),
    ["0", "1", "2", "3", "4"],
  );
  assert.deepEqual(asked, [
    {},
    { proposal_id: "p-1", offset: 2 },
    { proposal_id: "p-1", offset: 4 },
  ]);
  await assert.rejects(
    readProposal(async () => ({ state: "open", total_rows: 2, rows: [] })),
    /incomplete/,
  );
});

test("the report says what was skipped and why nothing moved", () => {
  const report = normalizeReport({
    outcome: "partial",
    applied_count: 3,
    skipped_count: 1,
    failed_count: 0,
    order_status: "skipped",
    order_detail: "The track order or a group changed since the proposal",
    undo_summary: "One undo.",
    items: [
      { name: "Bass DI", status: "skipped", detail: "The track was renamed" },
    ],
  });
  assert.equal(
    reportSummary(report),
    "3 applied, 1 skipped. No track was moved. The track order or a group changed since the proposal.",
  );
  assert.deepEqual(report.items, [
    { name: "Bass DI", status: "skipped", detail: "The track was renamed" },
  ]);
  assert.equal(normalizeReport({ outcome: "surprise" }), null);
});

test("a group that the session rules tick starts ticked", () => {
  const rows = [
    group(1, { ticked: true }),
    track("Kick", 1, { joins: true, group_only: true }),
    track("Snare", 1, { joins: true, group_only: true }),
  ];
  const proposal = open(rows);
  assert.equal(applyVariables(proposal).selected_rows, "1-3");
  assert.match(proposalMessage(proposal), /ticked as your session rules say/);
  assert.equal(applyVariables(open([group(2), ...rows])).selected_rows, "2-4");
});

test("a proposal says why it is out of date", () => {
  const because = (outdated_by) =>
    proposalMessage(normalizeProposal({ state: "outdated", outdated_by }));
  assert.match(because("rules"), /session rules or the type/);
  assert.match(because("version"), /earlier version/);
});

test("another list of types does not read the proposal again", () => {
  const status = { state: "open", proposal_id: "p-1", item_count: 2 };
  const mixing = { id: "mixing", name: "Mixing" };
  assert.equal(
    proposalKey({ ...status, needs_type: true, types: [mixing] }),
    proposalKey({ ...status, needs_type: false, types: [] }),
  );
  assert.notEqual(
    proposalKey(status),
    proposalKey({ ...status, state: "outdated" }),
  );
  assert.deepEqual(
    normalizeTypes({ needs_type: true, types: [mixing, { id: "x" }] }),
    { needed: true, chosen: null, all: [mixing] },
  );
});

test("only an open proposal can be applied", () => {
  for (const state of [
    "already_tidy",
    "outdated",
    "dismissed",
    "superseded",
    "none",
  ]) {
    const proposal = open([track("Vox", 5)], { state });
    assert.equal(canApply(proposal), false);
    assert.match(
      proposalMessage(proposal),
      /survey|dismissed|superseded|nothing/i,
    );
  }
});
