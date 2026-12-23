import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { SONG_OPERATIONS } from "../project-tidy/rules-page.js";
import { KEEP_OPEN_MS, STUDIO_OPERATIONS, startSession } from "./session.js";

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
  assert.equal(/setState|localStorage|fetch\(|openSetup/.test(app), false);
  assert.equal(/has read this song/.test(app), false);
  assert.match(app, /operations: STUDIO_OPERATIONS/);
  assert.match(app, /startSession\(\{ sdk, page \}\)/);
});

test("the Studio and a song each call their own operations", async () => {
  for (const [operations, prefix] of [
    [SONG_OPERATIONS, "tidy.rules."],
    [STUDIO_OPERATIONS, "studio.rules."],
  ])
    assert.deepEqual(
      { ...operations },
      {
        read: `${prefix}read`,
        preview: `${prefix}preview`,
        save: `${prefix}save`,
      },
    );
  const page = await read("../project-tidy/rules-page.js");
  assert.match(page, /operations = SONG_OPERATIONS/);
  assert.deepEqual(
    [...page.matchAll(/sdk\.invoke\(([^,]+),/g)].map(([, name]) => name).sort(),
    ["operations.preview", "operations.read", "operations.save"],
  );
});

test("the page opens when Ori is ready, and its session is kept open", async () => {
  const listeners = {};
  const calls = [];
  let opened = 0;
  let tick = null;
  const timers = {
    setInterval: (run, every) => {
      assert.equal(every, KEEP_OPEN_MS);
      tick = run;
      return 7;
    },
    clearInterval: (id) => {
      if (id === 7) tick = null;
    },
  };
  startSession({
    sdk: {
      on: (type, listener) => (listeners[type] = listener),
      invoke: (operation) => {
        calls.push(operation);
        return Promise.reject(new Error("Ori is restarting"));
      },
    },
    page: { open: () => (opened += 1) },
    timers,
  });
  assert.equal(opened, 0);
  listeners.ready();
  assert.equal(opened, 1);
  // Well inside the 15 minutes after which Ori ends an idle session.
  assert.ok(KEEP_OPEN_MS <= 7 * 60 * 1000);
  tick();
  await new Promise((resolve) => setImmediate(resolve)); // a failure is quiet
  assert.deepEqual(calls, ["studio.rules.read"]);
  assert.equal(opened, 1, "keeping the session open redrew the page");
  listeners.invalidated();
  assert.equal(tick, null);
});
