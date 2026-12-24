import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

test("project tidy surface is accessible, sandbox-only, and keeps raw plans hidden", async () => {
  const [html, app, rules, rulesPage] = await Promise.all(
    ["index.html", "app.js", "rules.js", "rules-page.js"].map((name) =>
      readFile(new URL(`./${name}`, import.meta.url), "utf8"),
    ),
  );
  for (const expected of [
    "aria-live",
    "aria-labelledby",
    "data-survey",
    "data-apply",
    "data-dismiss",
    "Apply selected",
  ]) {
    assert.match(html, new RegExp(expected));
  }
  for (const forbidden of [
    "innerHTML",
    "parent.document",
    "window.parent.",
    "fetch(",
    "OriAskRouting",
    "askOri",
    "ask_ori",
    "Ask Ori",
    "track_guid",
    "snapshot_position_seconds",
    "plan.json",
  ]) {
    for (const source of [html, app, rules, rulesPage])
      assert.equal(source.includes(forbidden), false, forbidden);
  }
  // The rules are never kept in the surface's own state, which is per song.
  assert.equal(/setState|localStorage/.test(app + rulesPage), false);
  assert.equal(app.includes('createTask("survey"'), true);
  assert.equal(app.includes('createTask("apply"'), true);
  assert.equal(app.includes('sdk.invoke("tidy.proposal.dismiss"'), true);
});

test("proposal checklist uses safe text nodes and disables empty apply", async () => {
  const app = await readFile(new URL("./app.js", import.meta.url), "utf8");
  assert.equal(app.includes("node.textContent = text"), true);
  assert.equal(
    app.includes("nodes.apply.disabled = !canApply(proposal)"),
    true,
  );
  assert.equal(app.includes('mark.type = "checkbox"'), true);
  assert.equal(
    app.includes("mark.checked = proposal.selected.has(item.number)"),
    true,
  );
  assert.match(app, /markNodes\[index\]\.disabled = !open\.has\(number\)/);
  assert.match(app, /proposal\.state === "already_tidy" \? proposal\.rows/);
});

test("a guess says in words what it is, inside the label of its tick", async () => {
  const app = await readFile(new URL("./app.js", import.meta.url), "utf8");
  assert.match(
    app,
    /function nameNode\(item\)[\s\S]*if \(item\.guess\)\s*line\.append\(element\("span", "row-guess", "Assistant's guess"\)\)/,
  );
  assert.match(app, /item\.assistant\)\);/);
  assert.match(app, /nodes\.assistant\.textContent = proposal\.assistantNote/);
});

test("a suggested type says so in words, and only a press keeps a type", async () => {
  const [html, app] = await Promise.all(
    ["index.html", "app.js"].map((name) =>
      readFile(new URL(`./${name}`, import.meta.url), "utf8"),
    ),
  );
  assert.match(html, /<p id="type-reason" data-type-reason hidden><\/p>/);
  assert.match(
    app,
    /button\.append\(" ", element\("span", "type-suggested", "Suggested"\)\);\s*button\.setAttribute\("aria-describedby", nodes\.typeReason\.id\)/,
  );
  assert.equal(app.match(/void chooseType\(/g).length, 1);
  // The rule is the plugin's: the panel knows no stage and no standard type.
  assert.doesNotMatch(app, /"(mixing|mastering|production)"|project_stage/);
});

test("the poll reads the proposal only when its status changed", async () => {
  const app = await readFile(new URL("./app.js", import.meta.url), "utf8");
  assert.match(
    app,
    /sdk\.invoke\("tidy\.status"[\s\S]*if \(status !== shownStatus\)[\s\S]*sdk\.invoke\("tidy\.proposal\.read"/,
  );
});

test("a change names the proposal it was made on, one at a time", async () => {
  const app = await readFile(new URL("./app.js", import.meta.url), "utf8");
  assert.match(app, /if \(changing\) return;\n {2}changing = true;/);
  assert.match(
    app,
    /proposal_id: proposal\.id,\n {6}revision: proposal\.revision,/,
  );
  // Nothing becomes a rule without the press on its button.
  assert.equal(app.match(/void saveRule\(/g).length, 2);
  assert.equal(app.match(/"tidy\.proposal\.save_rule"/g).length, 1);
});
