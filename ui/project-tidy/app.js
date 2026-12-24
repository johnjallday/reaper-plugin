import { createWorkspaceSurfaceSDK } from "./workspace-surface-sdk.js";
import {
  applyVariables,
  canApply,
  canMove,
  fixedNote,
  guessPlace,
  normalizeProposal,
  normalizeTypes,
  openRows,
  proposalKey,
  proposalMessage,
  readProposal,
  reportSummary,
  selectedRows,
  selection,
  toggleSelection,
  trackPlaces,
} from "./model.js";
import { createRulesPage } from "./rules-page.js";
import { PALETTE } from "./rules.js";

const sdk = createWorkspaceSurfaceSDK();
const nodes = {
  heading: document.querySelector("[data-heading]"),
  message: document.querySelector("[data-message]"),
  conventions: document.querySelector("[data-conventions]"),
  assistant: document.querySelector("[data-assistant]"),
  proposal: document.querySelector("[data-proposal]"),
  items: document.querySelector("[data-items]"),
  count: document.querySelector("[data-count]"),
  apply: document.querySelector("[data-apply]"),
  dismiss: document.querySelector("[data-dismiss]"),
  survey: document.querySelector("[data-survey]"),
  empty: document.querySelector("[data-empty]"),
  emptyMessage: document.querySelector("[data-empty-message]"),
  stays: document.querySelector("[data-stays]"),
  stayItems: document.querySelector("[data-stay-items]"),
  report: document.querySelector("[data-report]"),
  reportTitle: document.querySelector("[data-report-title]"),
  reportSummary: document.querySelector("[data-report-summary]"),
  reportItems: document.querySelector("[data-report-items]"),
  undoNote: document.querySelector("[data-undo-note]"),
  outcome: document.querySelector("[data-outcome]"),
  tidyScreen: document.querySelector("[data-tidy-screen]"),
  rulesScreen: document.querySelector("[data-rules-screen]"),
  editRules: document.querySelector("[data-edit-rules]"),
  typeLine: document.querySelector("[data-type-line]"),
  typeName: document.querySelector("[data-type-name]"),
  typeChange: document.querySelector("[data-type-change]"),
  typeQuestion: document.querySelector("[data-type-question]"),
  typeTitle: document.querySelector("[data-type-title]"),
  typeReason: document.querySelector("[data-type-reason]"),
  typeChoices: document.querySelector("[data-type-choices]"),
};
let types = normalizeTypes();
// Whether a survey follows the answer to the type question.
let surveyNext = false;
let proposal = normalizeProposal();
let placeNodes = [];
let markNodes = [];
let guessNodes = [];
let shownStatus = "";
let readFailed = false;
let visible = true;
let refreshing = null;
// The row whose editor is open, what is typed in it, and what the last change said.
let editing = "";
let drafts = {};
let said = null;
// One change at a time: the next one counts on what this one makes.
let changing = false;
let pollTimer = null;

function setOutcome(message, error = false) {
  if (!nodes.outcome) return;
  nodes.outcome.textContent = String(message || "");
  nodes.outcome.classList.toggle("is-error", error);
}

function element(tag, className, text = "") {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function renderReport() {
  const report = proposal.lastReport;
  nodes.report.hidden = !report;
  nodes.reportItems.replaceChildren();
  if (!report) return;
  nodes.undoNote.textContent = report.undoSummary;
  nodes.undoNote.hidden = !report.undoSummary;
  nodes.reportTitle.textContent = report.freshSurveyRecommended
    ? "Fresh survey needed"
    : `Tidy report · ${report.outcome.replaceAll("_", " ")}`;
  nodes.reportSummary.textContent = reportSummary(report);
  for (const item of report.items) {
    const row = element("article", `report-item is-${item.status}`);
    row.append(
      element("strong", "", item.status),
      element("span", "", `${item.name} — ${item.detail}`),
    );
    nodes.reportItems.append(row);
  }
  if (report.notListed)
    nodes.reportItems.append(
      element("p", "report-more", `${report.notListed} more not listed.`),
    );
}

function swatch(color) {
  const node = element("span", color ? "swatch" : "swatch is-none");
  node.setAttribute("role", "img");
  node.setAttribute(
    "aria-label",
    color ? `color ${color.join(", ")}` : "no color",
  );
  if (color) node.style.backgroundColor = `rgb(${color.join(", ")})`;
  return node;
}

function button(className, text, key, onClick) {
  const node = element("button", className, text);
  node.type = "button";
  node.dataset.key = key;
  node.addEventListener("click", onClick);
  return node;
}

function nameNode(item) {
  const line = element("span", "row-name");
  line.style.setProperty("--level", String(Math.min(item.level || 0, 6)));
  if (item.label) line.append(element("span", "row-label", item.label));
  line.append(
    element("span", item.name ? "" : "row-blank", item.name || "(no name)"),
  );
  if (item.removed) line.append(element("span", "row-new", "→ removed"));
  else if (item.newName)
    line.append(element("span", "row-new", `→ ${item.newName}`));
  if (item.guess)
    line.append(element("span", "row-guess", "Assistant's guess"));
  return line;
}

function colorNode(item) {
  const cell = element("span", "row-color");
  const isNew = item.group && !item.groupPlace;
  if (!item.track && !item.group) return cell;
  if (!isNew) cell.append(swatch(item.color));
  if (item.newColor && !isNew) cell.append(element("span", "row-arrow", "→"));
  if (item.newColor) cell.append(swatch(item.newColor));
  return cell;
}

function field(title, ...content) {
  const node = element("div", "fix-field");
  node.append(element("span", "fix-title", title), ...content);
  return node;
}

function kindField(item) {
  const select = element("select", "fix-input");
  select.dataset.key = "kind";
  select.setAttribute("aria-label", `Kind of ${item.name || "this track"}`);
  if (!item.kindId) {
    const none = element("option", "", "No kind");
    none.disabled = true;
    none.value = "";
    select.append(none);
  }
  for (const kind of proposal.kinds) {
    const option = element("option", "", kind.name);
    option.value = kind.id;
    select.append(option);
  }
  select.value = item.kindId;
  select.addEventListener(
    "change",
    () => void fix({ fix: "kind", place: item.place, kind: select.value }),
  );
  return field("Kind", select);
}

// Typed text is kept in drafts, so a poll that renders the list again loses none.
function textField(key, label, value, submitLabel, submit) {
  const input = element("input", "fix-input");
  input.type = "text";
  input.maxLength = 512;
  input.dataset.key = key;
  input.setAttribute("aria-label", label);
  input.value = drafts[key] ?? value;
  input.addEventListener("input", () => (drafts[key] = input.value));
  input.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" || event.isComposing) return;
    event.preventDefault();
    submit(input.value);
  });
  const save = button("rules-button", submitLabel, `${key}-save`, () =>
    submit(input.value),
  );
  return [input, save];
}

function nameField(item) {
  return field(
    "New name",
    ...textField(
      "name",
      `New name of ${item.name || "this track"}`,
      item.newName || item.name,
      "Use this name",
      (name) => void fix({ fix: "name", place: item.place, name }, ["name"]),
    ),
  );
}

function moveField(item) {
  const arrow = (by, sign, word) => {
    const node = button("arrow", sign, word, () => {
      const ticks = selectedRows(proposal);
      void fix({ fix: "move", place: item.place, by, ...ticks }, []);
    });
    const name = item.name || "this track";
    node.setAttribute("aria-label", `Move ${name} ${word}`);
    node.dataset.by = String(by);
    node.disabled = !canMove(proposal, item, by);
    return node;
  };
  return field("Place", arrow(-1, "↑", "up"), arrow(1, "↓", "down"));
}

function colorField(item) {
  const own = proposal.kinds.find((kind) => kind.id === item.kindId);
  const palette = element("div", "fix-palette");
  palette.setAttribute("role", "group");
  palette.setAttribute("aria-label", `Color of ${item.kind}`);
  for (const { name, color } of PALETTE) {
    const parts = [color.red, color.green, color.blue].join(", ");
    const node = button(
      "",
      "",
      `color-${name}`,
      () => void fix({ fix: "color", kind: item.kindId, color }, []),
    );
    node.style.backgroundColor = `rgb(${parts})`;
    node.setAttribute("aria-label", name);
    node.title = name;
    node.setAttribute("aria-pressed", String(own?.color.join(", ") === parts));
    palette.append(node);
  }
  return field(`Color of every ${item.kind} row`, palette);
}

function wordRule(item) {
  const note = element("p", "fix-hint");
  const explain = (word) => {
    const typed = word.trim().toLowerCase();
    let more = "";
    // The plugin says which kind only for the word that it proposed.
    if (typed !== item.ruleWord.toLowerCase())
      more = " If another kind has the word now, it moves over.";
    else if (item.ruleFrom)
      more = ` It stops being a word of ${item.ruleFrom}.`;
    // The name of a guess can go with it, and the answer says so.
    if (
      !item.guess &&
      item.newName &&
      !item.newName.toLowerCase().includes(typed)
    )
      more += ` The new name “${item.newName}” does not have it.`;
    note.textContent = `Tracks with this word go under ${item.kind}, in every session.${more}`;
  };
  const [input, save] = textField(
    "word",
    `Word that means ${item.kind}`,
    item.ruleWord,
    "Save as a rule",
    (word) => void saveRule({ place: item.place, word }),
  );
  input.addEventListener("input", () => explain(input.value));
  explain(input.value);
  const node = field("Word", input, save, note);
  node.classList.add("is-rule");
  return node;
}

function colorRule(item) {
  const save = button(
    "rules-button",
    "Save as a rule",
    "color-save",
    () => void saveRule({ kind: item.kindId }),
  );
  const note = `${item.kind} gets this color in every session.`;
  const node = field("Color", save, element("p", "fix-hint", note));
  node.classList.add("is-rule");
  return node;
}

function editorNode(item) {
  const node = element("fieldset", "fix-editor");
  node.id = "row-editor";
  const title = `Change ${item.name || "this row"}`;
  node.append(element("legend", "sr-only", title));
  // At the top, where the list does not cut it off.
  if (said) {
    const message = element("p", "fix-said", said.text);
    message.classList.toggle("is-error", said.failed);
    node.append(message);
  }
  if (item.track) {
    node.append(kindField(item));
    if (item.guess || item.fixed.includes("kind")) node.append(wordRule(item));
    node.append(nameField(item));
    // Without a proposal the list has only some of the tracks.
    if (proposal.open) node.append(moveField(item));
  }
  if (item.kindId) node.append(colorField(item));
  if (item.fixed.includes("color")) node.append(colorRule(item));
  node.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    event.preventDefault();
    toggleEditor(item);
  });
  return node;
}

function toggleEditor(item) {
  if (changing) return;
  editing = editing === item.key ? "" : item.key;
  drafts = {};
  said = null;
  render(`change-${item.key}`);
  document.getElementById("row-editor")?.scrollIntoView({ block: "nearest" });
}

// The way from a guess to a rule: the editor, at the word that is to place the track.
function guessLine(item) {
  if (!item.guess || editing === item.key) return null;
  const line = element("p", "row-fixed is-guess");
  const open = button(
    "rules-link",
    "Save as a rule…",
    `rule-${item.key}`,
    () => {
      if (changing) return;
      toggleEditor(item);
      document.querySelector('#row-editor [data-key="word"]')?.focus();
    },
  );
  const name = item.name || `track ${item.place}`;
  open.setAttribute("aria-label", `Save ${item.kind} for ${name} as a rule`);
  line.append(open);
  return line;
}

function fixedLine(item) {
  const note = fixedNote(item);
  if (!note) return null;
  const line = element("p", "row-fixed", note);
  if (item.fixed.some((name) => name !== "color")) {
    const clears = item.key === editing ? ["name", "word"] : [];
    const back = { fix: "put_back", place: item.place };
    line.append(
      button("rules-link", "Put it back", `back-${item.key}`, () =>
        fix(back, clears),
      ),
    );
  }
  if (item.fixed.includes("color")) {
    const back = { fix: "put_back_color", kind: item.kindId };
    line.append(
      button("rules-link", "Put the color back", `color-back-${item.key}`, () =>
        fix(back, []),
      ),
    );
  }
  return line;
}

// A row with what can be changed about it. The controls are outside the label, so
// that they never tick the row.
function entryNode(item) {
  const entry = element("div", "proposal-entry");
  entry.append(rowNode(item));
  if (!proposal.fixable || !(item.track || (item.group && item.kindId)))
    return entry;
  const open = editing === item.key;
  const change = button(
    "rules-link row-change",
    open ? "Done" : "Change",
    `change-${item.key}`,
    () => toggleEditor(item),
  );
  const name = item.name || `track ${item.place}`;
  change.setAttribute(
    "aria-label",
    `${open ? "Done with" : "Change"} ${item.group ? "group " : ""}${name}`,
  );
  change.setAttribute("aria-expanded", String(open));
  if (open) change.setAttribute("aria-controls", "row-editor");
  entry.append(change);
  for (const line of [fixedLine(item), guessLine(item)])
    if (line) entry.append(line);
  if (open) entry.append(editorNode(item));
  return entry;
}

function rowNode(item) {
  const row = element(item.selectable ? "label" : "div", "proposal-item");
  row.classList.toggle("is-group", item.group);
  row.classList.toggle("is-guess", item.guess);
  const mark = document.createElement(item.selectable ? "input" : "span");
  if (item.selectable) {
    mark.type = "checkbox";
    mark.checked = proposal.selected.has(item.number);
    mark.addEventListener("change", () => {
      proposal = toggleSelection(proposal, item.number, mark.checked);
      renderSelection();
    });
  } else {
    row.classList.add("is-fixed");
  }
  const place = element("span", "row-place");
  placeNodes.push(place);
  markNodes.push(mark);
  row.append(
    mark,
    place,
    nameNode(item),
    colorNode(item),
    element("small", "proposal-reason", item.reason),
  );
  if (item.assistant)
    row.append(element("small", "proposal-reason", item.assistant));
  const guessed = item.guess && element("small", "proposal-reason");
  if (guessed) row.append(guessed);
  guessNodes.push(guessed);
  return row;
}

// An arrow that has reached the end leaves the focus with its pair. Any other
// control that is gone, or cannot be used any more, leaves it with the button of
// its row.
function restoreFocus(key) {
  if (!key) return;
  const find = (wanted) =>
    [...document.querySelectorAll("[data-key]")].find(
      (node) => node.dataset.key === wanted && !node.disabled,
    );
  const row = key.includes("back-") ? key.replace(/^.*?back-/, "") : editing;
  const pair = { up: "down", down: "up" }[key];
  (find(key) || find(pair) || find(`change-${row}`))?.focus();
}

// Rendering makes the list again, so its scroll position and the focus are put
// back.
function render(focusKey = document.activeElement?.dataset?.key) {
  const open = proposal.open;
  const lists = [nodes.items, nodes.stayItems];
  const tops = lists.map((list) => list.scrollTop);
  if (!proposal.rows.some((row) => row.key === editing)) editing = "";
  nodes.proposal.hidden = !open;
  nodes.empty.hidden = open;
  nodes.heading.textContent = open
    ? "A pass is ready"
    : "Project care, on your terms";
  nodes.message.textContent = proposalMessage(proposal);
  nodes.emptyMessage.textContent = proposalMessage(proposal);
  nodes.conventions.hidden = !proposal.conventionsNote;
  nodes.conventions.textContent = proposal.conventionsNote;
  nodes.assistant.hidden = !proposal.assistantNote;
  nodes.assistant.textContent = proposal.assistantNote;
  placeNodes = [];
  markNodes = [];
  guessNodes = [];
  nodes.items.replaceChildren(...(open ? proposal.rows.map(entryNode) : []));
  // With nothing to change, the tracks that are left alone still say why.
  const stays = proposal.state === "already_tidy" ? proposal.rows : [];
  nodes.stays.hidden = !stays.length;
  nodes.stayItems.replaceChildren(...stays.map(entryNode));
  renderSelection();
  renderReport();
  lists.forEach((list, index) => (list.scrollTop = tops[index]));
  restoreFocus(focusKey);
}

function renderSelection() {
  const open = openRows(proposal);
  nodes.count.textContent = `${selection(proposal).length} of ${open.size} selected`;
  nodes.apply.disabled = !canApply(proposal);
  if (changing) nodes.apply.disabled = true;
  nodes.dismiss.disabled = changing;
  if (!proposal.open) return;
  const edited = proposal.rows.find((row) => row.key === editing);
  for (const arrow of edited ? nodes.items.querySelectorAll("[data-by]") : [])
    arrow.disabled = !canMove(proposal, edited, Number(arrow.dataset.by));
  trackPlaces(proposal).forEach((place, index) => {
    const { number } = proposal.rows[index];
    if (number) markNodes[index].disabled = !open.has(number);
    if (guessNodes[index]) {
      const wanted = guessPlace(proposal, proposal.rows[index]);
      guessNodes[index].hidden = !wanted;
      guessNodes[index].textContent =
        wanted === place.before
          ? "If you tick it, it stays at its place."
          : `If you tick it, it goes to place ${wanted}.`;
    }
    if (!place) return;
    const moves = place.after > 0 && place.before !== place.after;
    const before = place.before || "new";
    placeNodes[index].textContent = moves
      ? `${before} → ${place.after}`
      : `${before}`;
    placeNodes[index].classList.toggle("is-moved", moves);
  });
}

// The poll asks only for the status, and reads the proposal when that changed.
function refresh() {
  if (!visible) return Promise.resolve();
  refreshing ??= readStatus().finally(() => (refreshing = null));
  return refreshing;
}

// A read that began before a change can show the rows from before it.
async function refreshAfterChange() {
  await refreshing;
  await refresh();
}

async function readStatus() {
  try {
    const answer = await sdk.invoke("tidy.status", {});
    renderTypes(normalizeTypes(answer));
    const status = proposalKey(answer);
    if (status !== shownStatus) {
      proposal = await readProposal(
        (input) => sdk.invoke("tidy.proposal.read", input),
        () => proposal,
      );
      render();
      shownStatus = status;
    }
    if (readFailed) setOutcome("");
    readFailed = false;
  } catch (error) {
    readFailed = true;
    setOutcome(error.message || "Proposal unavailable.", true);
  }
}

// Sends one change of the person's and shows the proposal that the plugin made of
// it. A refusal keeps what they typed.
async function change(operation, input, clears, failure) {
  if (changing) return;
  changing = true;
  const focusKey = document.activeElement?.dataset?.key;
  for (const editor of document.querySelectorAll(".fix-editor"))
    editor.disabled = true;
  renderSelection();
  let text = "";
  let failed = true;
  try {
    const result = await sdk.invoke(operation, {
      proposal_id: proposal.id,
      revision: proposal.revision,
      ...input,
    });
    text = result.summary;
    failed = !["fixed", "unchanged", "saved"].includes(result.outcome);
    if (!failed) for (const key of clears) delete drafts[key];
    await refreshAfterChange();
  } catch (error) {
    text = text || error.message || failure;
  } finally {
    changing = false;
    said = { text, failed };
    setOutcome(text, failed);
    render(focusKey);
  }
  // Ori reloads its own badge. The next change does not wait for that.
  if (!failed) await sdk.statusChanged().catch(() => {});
}

// A word that was typed for one kind is not the word for another.
function fix(input, clears = ["word"]) {
  return change(
    "tidy.proposal.fix",
    input,
    clears,
    "The row could not be changed.",
  );
}

function saveRule(input) {
  return change(
    "tidy.proposal.save_rule",
    input,
    ["word"],
    "The rule could not be saved.",
  );
}

async function createTask(templateId, variables, pendingMessage) {
  setOutcome(pendingMessage);
  try {
    const result = await sdk.createTask(templateId, variables);
    setOutcome(
      result.started
        ? "Task started. This panel will refresh when it finishes."
        : "Task created.",
    );
    await sdk.statusChanged();
    await refresh();
  } catch (error) {
    setOutcome(error.message || "Task could not be started.", true);
  }
}

function renderTypes(next) {
  const changed = JSON.stringify(next) !== JSON.stringify(types);
  types = next;
  nodes.typeLine.hidden = !types.all.length;
  nodes.typeName.textContent = types.chosen?.name || "not chosen yet";
  nodes.typeChange.textContent = types.chosen ? "Change" : "Choose";
  if (changed && !nodes.typeQuestion.hidden) renderTypeChoices();
}

function renderTypeChoices() {
  // The stage can change in the Base while the question is open, so the button
  // that has the focus keeps it.
  const focused = nodes.typeChoices.contains(document.activeElement)
    ? document.activeElement.dataset.type
    : "";
  nodes.typeReason.textContent = types.suggested?.reason || "";
  nodes.typeReason.hidden = !types.suggested;
  nodes.typeChoices.replaceChildren(
    ...types.all.map(({ id, name }) => {
      const button = element("button", "rules-button", name);
      button.type = "button";
      button.dataset.type = id;
      button.setAttribute("aria-pressed", String(types.chosen?.id === id));
      if (types.suggested?.id === id) {
        button.append(" ", element("span", "type-suggested", "Suggested"));
        button.setAttribute("aria-describedby", nodes.typeReason.id);
      }
      button.addEventListener("click", () => void chooseType(id));
      return button;
    }),
  );
  if (!focused) return;
  const again = [...nodes.typeChoices.children].find(
    (button) => button.dataset.type === focused,
  );
  (again || nodes.typeTitle).focus();
}

function askType(thenSurvey) {
  surveyNext = thenSurvey;
  renderTypeChoices();
  nodes.typeQuestion.hidden = false;
  setOutcome("");
  nodes.typeTitle.focus();
}

function closeTypeQuestion() {
  nodes.typeQuestion.hidden = true;
  (surveyNext ? nodes.survey : nodes.typeChange).focus();
}

function startSurvey() {
  return createTask("survey", {}, "Starting a read-only survey…");
}

async function chooseType(id) {
  const buttons = [...nodes.typeChoices.querySelectorAll("button")];
  if (buttons.some((button) => button.disabled)) return;
  for (const button of buttons) button.disabled = true;
  try {
    const result = await sdk.invoke("tidy.type.choose", { type_id: id });
    if (result.outcome !== "chosen") {
      await refresh();
      setOutcome(result.summary, true);
      return;
    }
    closeTypeQuestion();
    await refresh();
    if (surveyNext) await startSurvey();
    else {
      setOutcome(result.summary);
      await sdk.statusChanged();
    }
  } catch (error) {
    setOutcome(error.message || "The type could not be kept.", true);
  } finally {
    for (const button of buttons) button.disabled = false;
  }
}

// The types may have changed in another window since the last poll.
async function survey() {
  try {
    renderTypes(normalizeTypes(await sdk.invoke("tidy.status", {})));
  } catch (error) {
    setOutcome(error.message || "Proposal unavailable.", true);
    return;
  }
  if (types.needed) askType(true);
  else await startSurvey();
}

function showScreen(rules) {
  nodes.tidyScreen.hidden = rules;
  nodes.rulesScreen.hidden = !rules;
  window.scrollTo(0, 0);
}

const rulesPage = createRulesPage({
  root: nodes.rulesScreen,
  sdk,
  onLeave: () => {
    showScreen(false);
    nodes.editRules.focus();
    void refresh();
  },
  onSaved: async () => {
    await sdk.statusChanged();
    await refresh();
  },
});

nodes.editRules?.addEventListener("click", () => {
  showScreen(true);
  void rulesPage.open();
});
document
  .querySelector("[data-rules-back]")
  ?.addEventListener("click", () => rulesPage.leave());
nodes.typeChange?.addEventListener("click", () => askType(false));
document
  .querySelector("[data-type-cancel]")
  ?.addEventListener("click", closeTypeQuestion);
nodes.survey?.addEventListener("click", () => void survey());
nodes.apply?.addEventListener("click", () => {
  const variables = applyVariables(proposal);
  if (variables)
    void createTask("apply", variables, "Starting the approved pass…");
});
nodes.dismiss?.addEventListener("click", async () => {
  if (!proposal.open || changing) return;
  setOutcome("Dismissing proposal…");
  try {
    await sdk.invoke("tidy.proposal.dismiss", { proposal_id: proposal.id });
    await sdk.statusChanged();
    await refresh();
    setOutcome("Proposal dismissed. REAPER was not changed.");
  } catch (error) {
    setOutcome(error.message || "Proposal could not be dismissed.", true);
  }
});
document
  .querySelector("[data-setup]")
  ?.addEventListener("click", () => void sdk.openSetup());
document
  .querySelector("[data-close]")
  ?.addEventListener("click", () => void sdk.close());

sdk.on("ready", () => {
  void refresh();
  clearInterval(pollTimer);
  pollTimer = setInterval(() => void refresh(), 2000);
});
sdk.on("visibility", ({ visible: next }) => {
  visible = next;
  if (visible) void refresh();
});
sdk.on("invalidated", () => clearInterval(pollTimer));
