import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const read = (name) => readFile(new URL(name, import.meta.url), "utf8");

test("the Studio's page is the song's rules page and nothing else of the song", async () => {
  const [html, app, song] = await Promise.all(
    ["./index.html", "./app.js", "../project-tidy/index.html"].map(read),
  );
  // Both screens give the page the same parts, so the one page fits both.
  const parts = (source) =>
    [...source.matchAll(/data-rules-(?!back|screen)[a-z-]+/g)]
      .map(([part]) => part)
      .sort();
  assert.deepEqual(parts(html), parts(song));
  assert.ok(parts(html).length >= 8);
  for (const absent of [
    "data-rules-back",
    "data-survey",
    "data-apply",
    "data-type",
    "data-setup",
    "Edit rules",
  ])
    assert.equal(html.includes(absent), false, absent);
  // Only the Studio's own operations, which need no project file.
  assert.deepEqual(
    [...app.matchAll(/"((?:studio|tidy)\.[a-z.]+)"/g)].map(([, id]) => id),
    ["studio.rules.read", "studio.rules.preview", "studio.rules.save"],
  );
  assert.equal(/setState|localStorage|fetch\(|openSetup/.test(app), false);
  assert.equal(/has read this song/.test(app), false);
});

test("the rules page asks for no operation by name outside its options", async () => {
  const page = await read("../project-tidy/rules-page.js");
  assert.deepEqual(
    [...page.matchAll(/sdk\.invoke\(([^,]+),/g)].map(([, name]) => name).sort(),
    ["operations.preview", "operations.read", "operations.save"],
  );
});
