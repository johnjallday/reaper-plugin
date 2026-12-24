import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { trackLevels, trackOrder } from "./order.js";
import {
  applyVariables,
  canApply,
  canMove,
  fixedNote,
  guessPlace,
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
  normalizeProposal({
    proposal_id: "p-1",
    state: "open",
    fixable: true,
    rows,
    ...extra,
  });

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
  for (const { name, rows, groups, moves, order } of cases)
    assert.deepEqual(trackOrder(rows, groups, moves), order, name);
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
    proposal_revision: 0,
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
    proposal_revision: 0,
    selected_rows: "1-6",
    selected_count: 6,
  });
  proposal = toggleSelection(proposal, 3, false);
  proposal = toggleSelection(proposal, 5, false);
  assert.equal(applyVariables(proposal).selected_rows, "1-2,4,6");
  proposal = toggleSelection(proposal, 5, true);
  assert.deepEqual(applyVariables(proposal), {
    proposal_id: "p-1",
    proposal_revision: 0,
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
    { needed: true, chosen: null, all: [mixing], suggested: null },
  );
});

test("a suggested type is one of the types, with the plugin's own reason", () => {
  const types = [
    { id: "production", name: "Production" },
    { id: "mixing", name: "Final mix" },
  ];
  const suggested = (suggested_type) =>
    normalizeTypes({ needs_type: true, types, suggested_type }).suggested;
  const reason =
    "Final mix is suggested because this song's stage in the Base is Mixing.";
  assert.deepEqual(suggested({ id: "mixing", reason }), {
    id: "mixing",
    reason,
  });
  assert.equal(suggested({ id: "gone", reason }), null);
  assert.equal(suggested({ id: "mixing" }), null);
  assert.equal(suggested(undefined), null);
  // It changes no row, so the panel does not read the proposal again for it.
  assert.equal(
    proposalKey({ state: "open", suggested_type: { id: "mixing", reason } }),
    proposalKey({ state: "open" }),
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

// Three tracks as the plugin sends them, with their places.
const session = (extra = {}) => ({
  proposal_id: "p-1",
  state: "open",
  revision: 1,
  fixable: true,
  kinds: [
    { id: "drums", name: "Drums", color: { red: 1, green: 2, blue: 3 } },
    { id: "odd", name: "No color" },
  ],
  rows: [
    track("Kick", 1, { place: 1, kind_id: "drums" }),
    track("Snare", 1, { place: 2, kind_id: "drums" }),
    track("Mystery", 0, { place: 3 }),
  ],
  ...extra,
});

test("the ticks stay when a fix makes the proposal again", () => {
  let proposal = normalizeProposal(session());
  proposal = toggleSelection(proposal, 1, false);
  // Mystery is placed now, and a new group row comes first: every number moved.
  const next = session({
    revision: 2,
    rows: [group(1, { kind_id: "drums" }), ...session().rows],
  });
  next.rows[3] = track("Mystery", 1, { place: 3, kind_id: "drums" });
  let again = normalizeProposal(next, proposal);
  assert.deepEqual([...again.selected], [3, 4]);
  assert.deepEqual(applyVariables(again), {
    proposal_id: "p-1",
    proposal_revision: 2,
    selected_rows: "3-4",
    selected_count: 2,
  });
  again = toggleSelection(again, 1, true);
  assert.deepEqual([...normalizeProposal(next, again).selected], [1, 3, 4]);
  // Another proposal starts from its own ticks.
  assert.deepEqual(
    [...normalizeProposal({ ...next, proposal_id: "p-2" }, again).selected],
    [2, 3, 4],
  );
});

const guess = (name, kindOrder, place, extra = {}) =>
  track(name, kindOrder, {
    place,
    guess: true,
    assistant: "a guess",
    ...extra,
  });

test("a guess starts unticked and moves nothing until it is ticked", () => {
  const rows = [
    track("Vox", 5, { place: 1 }),
    track("Kick", 1, { place: 2 }),
    guess("Pad Wash", 4, 3),
    guess("Shaker Loop", 1, 4),
    track("Idea 3", 0, { place: 5, assistant: "could not place it" }),
  ];
  let proposal = open(rows, { unplaced_count: 1, assistant_note: "a note" });
  assert.equal(proposal.assistantNote, "a note");
  assert.equal(applyVariables(proposal).selected_rows, "1-2");
  const after = () => trackPlaces(proposal).map((place) => place.after);
  assert.deepEqual(after(), [2, 1, 3, 4, 5]);
  assert.equal(
    proposalMessage(proposal),
    "2 changes ready for review. 2 guesses of the REAPER Assistant start unticked: tick the ones you agree with. 1 track is left alone because no word places it.",
  );
  // Where it would go, with the ticks as they are now.
  const places = () => proposal.rows.map((row) => guessPlace(proposal, row));
  assert.deepEqual(places(), [0, 0, 2, 2, 0]);
  proposal = toggleSelection(proposal, 4, true);
  assert.deepEqual(after(), [4, 1, 3, 2, 5]);
  assert.deepEqual(places(), [0, 0, 3, 0, 0]);
  // The tick stays when a change makes the proposal again.
  assert.deepEqual([...open(rows, { x: 1 }).selected], [1, 2]);
  const raw = { proposal_id: "p-1", state: "open", rows };
  assert.deepEqual([...normalizeProposal(raw, proposal).selected], [1, 2, 4]);
});

test("a tick from before the guesses does not tick one", () => {
  const raw = (row) => ({ proposal_id: "p-1", state: "open", rows: [row] });
  // The person moved the track, ticked it, and put it back. Then a guess came.
  let before = normalizeProposal(raw(track("Pad", 0, { place: 1 })));
  before.ticks.set("track:1", true);
  const guessed = normalizeProposal(raw(guess("Pad", 4, 1)), before);
  assert.deepEqual([...guessed.selected], []);
  assert.match(proposalMessage(guessed), /rules change nothing here\. 1 guess/);
  // Another kind makes it the person's own change, which starts ticked.
  const own = track("Pad", 1, { place: 1, fixed: ["kind"] });
  assert.deepEqual([...normalizeProposal(raw(own), guessed).selected], [1]);
});

test("a name that the person types on a guess ticks it", () => {
  const rows = [guess("Pad", 4, 1, { fixed: ["name"] }), guess("Hat", 1, 2)];
  const proposal = open(rows);
  assert.deepEqual([...proposal.selected], [1]);
  assert.match(proposalMessage(proposal), /^1 change ready.* 1 guess /);
  const unticked = toggleSelection(proposal, 1, false);
  const raw = { proposal_id: "p-1", state: "open", rows };
  assert.deepEqual([...normalizeProposal(raw, unticked).selected], []);
  // A tick or an untick from before the name does not count for it.
  const before = open([guess("Pad", 4, 1), guess("Hat", 1, 2)]);
  const cleared = toggleSelection(toggleSelection(before, 1, true), 1, false);
  assert.deepEqual([...normalizeProposal(raw, cleared).selected], [1]);
});

test("a guess joins a ticked group only when it is ticked as well", () => {
  let proposal = open([
    group(1, { ticked: true }),
    track("Vox", 5, { place: 1 }),
    guess("Shaker", 1, 2, { joins: true }),
    track("Kick", 1, { place: 3, joins: true }),
    track("Snare", 1, { place: 4, joins: true }),
  ]);
  const after = () => trackPlaces(proposal).map((place) => place.after);
  const without = after();
  assert.equal(applyVariables(proposal).selected_rows, "1-2,4-5");
  // The drums are places 1 to 3, and the guess comes after them.
  assert.deepEqual([without[0], without[2]], [1, 4]);
  proposal = toggleSelection(proposal, 3, true);
  assert.equal(applyVariables(proposal).selected_rows, "1-5");
  const [drums, , ...members] = after();
  assert.deepEqual(
    members.toSorted(),
    [1, 2, 3].map((step) => drums + step),
  );
});

test("a guess with nothing to tick follows no group", () => {
  const rows = [
    group(1, { ticked: true }),
    track("Vox", 5, { place: 1 }),
    guess("Shaker", 1, 2, { selectable: false }),
    track("Kick", 1, { place: 3, joins: true }),
    track("Snare", 1, { place: 4, joins: true }),
  ];
  const places = trackPlaces(open(rows)).map((place) => place.after);
  const without = rows.toSpliced(2, 1, track("Shaker", 0, { place: 2 }));
  assert.deepEqual(
    places,
    trackPlaces(open(without)).map((place) => place.after),
  );
});

test("the answer of the assistant makes the panel read the proposal again", () => {
  const status = { state: "open", proposal_id: "p-1", guesses: "waiting" };
  assert.notEqual(
    proposalKey(status),
    proposalKey({ ...status, guesses: "late" }),
  );
});

test("a move shows in the places, and stops where it changes nothing", () => {
  let proposal = normalizeProposal(session({ moves: [{ place: 2, by: -1 }] }));
  const [kick, snare, mystery] = proposal.rows;
  assert.deepEqual(
    trackPlaces(proposal).map((place) => place.after),
    [2, 1, 3],
  );
  assert.equal(canMove(proposal, snare, -1), false);
  assert.equal(canMove(proposal, snare, 1), true);
  // A track that no word places can be moved too, and one that is left out not.
  assert.equal(canMove(proposal, mystery, -1), true);
  assert.equal(canMove(proposal, mystery, 1), false);
  proposal = toggleSelection(proposal, 1, false);
  assert.equal(canMove(proposal, kick, -1), false);
  assert.equal(
    canMove(normalizeProposal(session({ fixable: false })), snare, -1),
    false,
  );
});

test("a fixed row says what the person changed", () => {
  const note = (...fixed) =>
    fixedNote(open([track("Kick", 1, { kind: "Drums", fixed })]).rows[0]);
  assert.equal(note(), "");
  assert.equal(note("kind"), "You changed its kind.");
  assert.equal(
    note("place", "kind", "name"),
    "You changed its kind, name and place.",
  );
  assert.equal(note("color"), "You changed the color of Drums.");
  assert.equal(
    note("kind", "color"),
    "You changed its kind, and the color of Drums.",
  );
  assert.equal(note("surprise"), "");
});

test("a proposal without its tracks says how to change a row", () => {
  const message = (extra) => proposalMessage(normalizeProposal(session(extra)));
  assert.match(message({ fixable: false }), /run a fresh survey first/);
  assert.match(
    message({ state: "already_tidy", fixable: false }),
    /run a fresh survey first/,
  );
  assert.doesNotMatch(message(), /fresh survey/);
  assert.equal(
    message({ state: "already_tidy", unplaced_count: 2 }),
    "The latest survey found nothing to change. 2 tracks are left alone because no word places them.",
  );
  assert.deepEqual(
    normalizeProposal(session()).kinds.map((kind) => kind.id),
    ["drums"],
  );
});

test("a tick set while the pages arrive counts", async () => {
  let proposal = normalizeProposal(session());
  const again = await readProposal(
    async () => {
      proposal = toggleSelection(proposal, 2, false);
      return session({ revision: 2 });
    },
    () => proposal,
  );
  assert.deepEqual([...again.selected], [1]);
});

test("pages of two different proposals are never put together", async () => {
  const { rows } = session();
  await assert.rejects(
    readProposal(async ({ offset = 0 }) =>
      session({
        revision: offset ? 2 : 1,
        total_rows: 3,
        rows: rows.slice(offset, offset + 2),
      }),
    ),
    /changed while it was read/,
  );
});
