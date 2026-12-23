import { createWorkspaceSurfaceSDK } from "./workspace-surface-sdk.js";
import {
  applyVariables,
  canApply,
  normalizeProposal,
  normalizeTypes,
  openRows,
  proposalKey,
  proposalMessage,
  readProposal,
  reportSummary,
  selection,
  toggleSelection,
  trackPlaces,
} from "./model.js";
import { createRulesPage } from "./rules-page.js";

const sdk = createWorkspaceSurfaceSDK();
const nodes = {
  heading: document.querySelector("[data-heading]"),
  message: document.querySelector("[data-message]"),
  conventions: document.querySelector("[data-conventions]"),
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
  typeChoices: document.querySelector("[data-type-choices]"),
};
let types = normalizeTypes();
// Whether a survey follows the answer to the type question.
let surveyNext = false;
let proposal = normalizeProposal();
let placeNodes = [];
let markNodes = [];
let shownStatus = "";
let readFailed = false;
let visible = true;
let refreshing = false;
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

function rowNode(item) {
  const row = element(item.selectable ? "label" : "div", "proposal-item");
  row.classList.toggle("is-group", item.group);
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
  return row;
}

function render() {
  const open = proposal.open;
  nodes.proposal.hidden = !open;
  nodes.empty.hidden = open;
  nodes.heading.textContent = open
    ? "A pass is ready"
    : "Project care, on your terms";
  nodes.message.textContent = proposalMessage(proposal);
  nodes.emptyMessage.textContent = proposalMessage(proposal);
  nodes.conventions.hidden = !proposal.conventionsNote;
  nodes.conventions.textContent = proposal.conventionsNote;
  placeNodes = [];
  markNodes = [];
  nodes.items.replaceChildren(...(open ? proposal.rows.map(rowNode) : []));
  // With nothing to change, the tracks left out of a group still say why.
  const stays = proposal.state === "already_tidy" ? proposal.rows : [];
  nodes.stays.hidden = !stays.length;
  nodes.stayItems.replaceChildren(...stays.map(rowNode));
  renderSelection();
  renderReport();
}

function renderSelection() {
  const open = openRows(proposal);
  nodes.count.textContent = `${selection(proposal).length} of ${open.size} selected`;
  nodes.apply.disabled = !canApply(proposal);
  if (!proposal.open) return;
  trackPlaces(proposal).forEach((place, index) => {
    const { number } = proposal.rows[index];
    if (number) markNodes[index].disabled = !open.has(number);
    if (!place) return;
    const moves = place.after > 0 && place.before !== place.after;
    const before = place.before || "new";
    placeNodes[index].textContent = moves
      ? `${before} → ${place.after}`
      : `${before}`;
    placeNodes[index].classList.toggle("is-moved", moves);
  });
}

// The poll asks only for the status. Reading the proposal again would tick
// every row the person has just left out.
async function refresh() {
  if (!visible || refreshing) return;
  refreshing = true;
  try {
    const answer = await sdk.invoke("tidy.status", {});
    renderTypes(normalizeTypes(answer));
    const status = proposalKey(answer);
    if (status !== shownStatus) {
      proposal = await readProposal((input) =>
        sdk.invoke("tidy.proposal.read", input),
      );
      render();
      shownStatus = status;
    }
    if (readFailed) setOutcome("");
    readFailed = false;
  } catch (error) {
    readFailed = true;
    setOutcome(error.message || "Proposal unavailable.", true);
  } finally {
    refreshing = false;
  }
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
  nodes.typeChoices.replaceChildren(
    ...types.all.map(({ id, name }) => {
      const button = element("button", "rules-button", name);
      button.type = "button";
      button.setAttribute("aria-pressed", String(types.chosen?.id === id));
      button.addEventListener("click", () => void chooseType(id));
      return button;
    }),
  );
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
  if (!proposal.open) return;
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
