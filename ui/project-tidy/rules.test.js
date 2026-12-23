import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import {
  completeOrder,
  createRulesModel,
  naturalOrder,
  newRuleId,
  wordKey,
} from "./rules.js";

const NO_GROUP = ["bus_fx", "reference"];
const color = (red) => ({ red, green: 0, blue: 0 });

function page(change = () => {}) {
  const order = ["drums", "bass", "vocals", "bus_fx"];
  const standard = {
    kinds: [
      { id: "drums", name: "Drums", color: color(1), words: ["kick", "808"] },
      { id: "bass", name: "Bass", color: color(2), words: ["bass"] },
      { id: "vocals", name: "Vocals", color: color(3), words: ["lead vox"] },
      { id: "bus_fx", name: "Buses", color: color(4), words: ["bus"] },
    ],
    types: ["Production", "Mixing"].map((name) => ({
      id: name.toLowerCase(),
      name,
      order: [...order],
      name_style: "keep",
      groups: [],
    })),
  };
  const rules = structuredClone(standard);
  change(rules);
  return createRulesModel({
    standard,
    rules,
    revision: "r1",
    no_group: NO_GROUP,
  });
}

test("the page orders kinds as the plugin does", async () => {
  const cases = JSON.parse(
    await readFile(
      new URL(
        "../../internal/reaper/testdata/tidy_kind_order_cases.json",
        import.meta.url,
      ),
      "utf8",
    ),
  );
  assert.ok(cases.length > 0);
  for (const { name, standard, kinds, order, natural, complete } of cases) {
    const got = naturalOrder(standard, kinds, NO_GROUP);
    assert.deepEqual(got, natural, name);
    assert.deepEqual(completeOrder(order, got), complete, name);
  }
});

test("the acceptance demo's edit counts as four changes", () => {
  const model = page();
  model.kind("drums").color = color(99);
  assert.equal(model.move("mixing", "vocals", 0), true);
  model.type("mixing").name_style = "upper";
  model.setGroup("mixing", "drums", true);
  assert.equal(model.changes(), 4);
  assert.deepEqual(model.kindSet("drums"), {
    added: false,
    name: false,
    color: true,
    words: false,
  });
  assert.deepEqual(model.typeSet("mixing"), {
    added: false,
    name: false,
    order: true,
    nameStyle: true,
    groups: ["drums"],
  });
  assert.equal(model.typeSet("production").order, false);

  model.saved({ rules: structuredClone(model.draft), revision: "r2" });
  assert.equal(model.changes(), 0);
  assert.equal(model.revision, "r2");
  assert.equal(model.kindSet("drums").color, true);

  for (const rule of ["order", "nameStyle", "groups"])
    model.resetType("mixing", rule);
  model.resetKind("drums", "color");
  assert.equal(model.changes(), 4);
  assert.deepEqual(model.draft, model.standard);
  model.discard();
  assert.equal(model.changes(), 0);
  assert.equal(model.type("mixing").order[0], "vocals");
});

test("a word belongs to one kind", () => {
  const model = page();
  assert.deepEqual(model.addWord("bass", " 808 "), {
    word: "808",
    from: "Drums",
  });
  assert.deepEqual(model.kind("drums").words, ["kick"]);
  assert.equal(model.changes(), 2);
  assert.match(model.addWord("bass", "808").problem, /already/);
  assert.match(model.addWord("bass", "--").problem, /letter/);
  assert.equal(model.addWord("drums", "Lead-Vox").from, "Vocals");

  // Either kind's way back returns the word to the kind that has it.
  model.resetKind("bass", "words");
  assert.deepEqual(model.kind("bass").words, ["bass"]);
  assert.equal(model.kind("drums").words.includes("808"), true);
  model.addWord("bass", "808");
  model.resetKind("drums", "words");
  assert.deepEqual(
    model.draft.kinds.map((kind) => kind.words),
    model.standard.kinds.map((kind) => kind.words),
  );
});

test("kinds and types can be added, removed and put back", () => {
  const model = page();
  model.addKind("kind-aaaa");
  assert.deepEqual(model.type("mixing").order, [
    "drums",
    "bass",
    "vocals",
    "kind-aaaa",
    "bus_fx",
  ]);
  assert.equal(model.changes(), 1);
  assert.equal(model.typeSet("mixing").order, false);
  model.addKind("kind-bbbb");
  assert.equal(model.kind("kind-bbbb").name, "New kind 2");
  model.setGroup("mixing", "drums", true);
  model.addWord("bass", "kick");
  model.removeKind("drums");
  assert.deepEqual(model.type("mixing").groups, []);
  assert.deepEqual(
    model.removedKinds().map((kind) => kind.id),
    ["drums"],
  );
  model.putBackKind("drums");
  assert.deepEqual(model.kind("drums").words, ["808"]);
  assert.equal(model.type("mixing").order[0], "drums");

  for (const { id } of [...model.draft.kinds]) model.removeKind(id);
  for (const { id } of [...model.draft.types]) model.removeType(id);
  assert.deepEqual(model.draft, { kinds: [], types: [] });
  assert.equal(model.changes(), 6);
  model.putBackType("mixing");
  model.putBackType("production");
  assert.deepEqual(
    model.draft.types.map((type) => [type.id, type.order]),
    [
      ["production", []],
      ["mixing", []],
    ],
  );
  model.addType("type-aaaa");
  assert.equal(model.typeSet("type-aaaa").added, true);
  model.resetAll();
  assert.deepEqual(model.draft, model.standard);
});

test("a name that is being typed does not stop the preview", () => {
  const model = page();
  model.kind("drums").name = "  ";
  assert.equal(model.forPreview().kinds[0].name, "(no name)");
  assert.equal(model.draft.kinds[0].name, "  ");
});

test("words are compared, and IDs made, as the plugin takes them", () => {
  assert.equal(wordKey("  Lead_Vox-2 "), "lead vox 2");
  assert.equal(wordKey("Élan"), "élan");
  assert.match(newRuleId("kind"), /^kind-[a-z0-9]{4,32}$/);
  assert.notEqual(newRuleId("type"), newRuleId("type"));
});
