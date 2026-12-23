import {
  LIMITS,
  NAME_STYLES,
  PALETTE,
  colorName,
  createRulesModel,
  newRuleId,
} from "./rules.js";

const EVERY = "every";

// Builds a node. Text goes in as text, never as markup.
function h(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(props)) {
    if (value === undefined || value === false) continue;
    if (name.startsWith("on")) node.addEventListener(name.slice(2), value);
    else if (name === "value" || name === "checked" || name === "disabled")
      node[name] = value;
    else node.setAttribute(name, value === true ? "" : value);
  }
  node.append(...children.flat().filter((child) => child || child === 0));
  return node;
}

const css = (color) => `rgb(${color.red}, ${color.green}, ${color.blue})`;
const plural = (count, one) => `${count} ${one}${count === 1 ? "" : "s"}`;

function chip(color) {
  const node = h("span", { class: "swatch", "aria-hidden": "true" });
  if (color) node.style.backgroundColor = css(color);
  else node.classList.add("is-none");
  return node;
}

export const SONG_OPERATIONS = Object.freeze({
  read: "tidy.rules.read",
  preview: "tidy.rules.preview",
  save: "tidy.rules.save",
});

// The page of session rules. It is a second screen of a song's pop-up, and the
// whole pop-up in REAPER Studio (ui/session-rules), which names its own
// operations: they need no project file. It works without REAPER and without a
// proposal.
export function createRulesPage({
  root,
  sdk,
  operations = SONG_OPERATIONS,
  sampleNote = "Sample tracks: no survey has read this song yet.",
  onLeave = () => {},
  onSaved = async () => {},
}) {
  const part = (name) => root.querySelector(`[data-rules-${name}]`);
  const nodes = {
    notice: part("notice"),
    body: part("body"),
    tabs: part("tabs"),
    editor: part("editor"),
    previewAs: part("preview-as"),
    preview: part("preview"),
    bar: part("bar"),
    said: part("said"),
  };
  let model = null;
  let view = null;
  let tab = EVERY;
  let previewType = "";
  // What is open in the editor: a palette, or a question before a removal.
  let openPalette = "";
  let asking = "";
  let leaving = null;
  let saving = false;
  let previewTimer = null;
  let previewTurn = 0;
  let dragged = "";

  function say(message, error = false) {
    nodes.said.textContent = message;
    nodes.said.classList.toggle("is-error", error);
  }

  // Words typed and not entered yet. They count as a change, and Save enters
  // them.
  function typedWords() {
    return [...nodes.editor.querySelectorAll("[data-word-for]")].filter(
      (input) => input.value.trim(),
    );
  }
  const changes = () =>
    model && !view.unreadable ? model.changes() + typedWords().length : 0;

  // Redraws around the control that has the focus: each has a key that stays
  // the same, so moving a row with its arrow leaves the focus on that arrow.
  function draw(focus = "") {
    const key = focus || document.activeElement?.dataset?.key || "";
    const typed = typedWords().map((input) => [
      input.dataset.wordFor,
      input.value,
    ]);
    if (tab !== EVERY && !model.type(tab)) tab = EVERY;
    drawTabs();
    nodes.editor.replaceChildren(
      ...(tab === EVERY ? kindsEditor() : typeEditor()),
    );
    for (const [id, value] of typed) {
      const input = nodes.editor.querySelector(`[data-word-for="${id}"]`);
      if (input) input.value = value;
    }
    drawPreviewAs();
    drawBar();
    askPreview();
    focusOn(key);
  }

  function focusOn(key) {
    if (!key) return;
    const target = root.querySelector(`[data-key="${CSS.escape(key)}"]`);
    if (target?.disabled) {
      // The last step to an end turns the arrow off, so its pair takes over.
      const pair = key.startsWith("up:") ? "down:" : "up:";
      root
        .querySelector(
          `[data-key="${CSS.escape(key.replace(/^(up|down):/, pair))}"]`,
        )
        ?.focus();
      return;
    }
    target?.focus();
    if (target?.dataset.select && target.value === target.dataset.select)
      target.select();
  }

  function drawTabs() {
    const button = (id, name) =>
      h(
        "button",
        {
          type: "button",
          class: "rules-tab",
          "aria-pressed": String(tab === id),
          "data-key": `tab:${id}`,
          onclick: () => {
            enterTypedWords();
            tab = id;
            openPalette = asking = "";
            draw();
          },
        },
        name,
      );
    nodes.tabs.replaceChildren(
      button(EVERY, "Every session"),
      ...model.draft.types.map((type) =>
        button(type.id, type.name.trim() || "Untitled type"),
      ),
      h(
        "button",
        {
          type: "button",
          class: "rules-tab is-add",
          "data-key": "add-type",
          disabled: model.draft.types.length >= LIMITS.types,
          onclick: () => {
            enterTypedWords();
            const id = newRuleId("type");
            model.addType(id);
            tab = id;
            asking = "";
            draw(`type-name:${id}`);
          },
        },
        "+ Add a type",
      ),
    );
  }

  // One rule's mark. "you set" is also the way back to the standard.
  function mark(what, isSet, reset, key) {
    if (!isSet)
      return h(
        "span",
        { class: "rule-mark" },
        what && h("b", {}, `${what} `),
        "standard",
      );
    if (!reset)
      return h(
        "span",
        { class: "rule-mark is-yours" },
        what && h("b", {}, `${what} `),
        "you set",
      );
    return h(
      "button",
      {
        type: "button",
        class: "rule-mark is-yours",
        "data-key": key,
        title: "Back to standard",
        "aria-label": `${what}: you set. Back to standard`,
        onclick: () => {
          reset();
          draw();
          say(`${what} is back to the standard.`);
        },
      },
      h("b", {}, `${what} `),
      "you set ",
      h("u", {}, "back to standard"),
    );
  }

  // A removal asks once, in place of the row's own buttons.
  function removal(key, question, action, remove) {
    if (asking !== key)
      return h(
        "button",
        {
          type: "button",
          class: "rules-link",
          "data-key": `remove:${key}`,
          "aria-label": action,
          onclick: () => {
            asking = key;
            draw(`really:${key}`);
          },
        },
        "Remove",
      );
    return h(
      "div",
      { class: "rules-ask", role: "group", "aria-label": action },
      h("p", { id: `ask-${key}` }, question),
      h(
        "button",
        {
          type: "button",
          class: "rules-button is-danger",
          "data-key": `really:${key}`,
          "aria-describedby": `ask-${key}`,
          onclick: () => {
            asking = "";
            remove();
          },
        },
        action,
      ),
      h(
        "button",
        {
          type: "button",
          class: "rules-button",
          onclick: () => {
            asking = "";
            draw(`remove:${key}`);
          },
        },
        "Keep it",
      ),
    );
  }

  function nameInput(own, what, key, onInput) {
    const input = h("input", {
      type: "text",
      class: "rules-input",
      maxlength: String(LIMITS.text),
      value: own.name,
      "aria-label": what,
      "data-key": key,
      "data-select": own.name.startsWith("New ") ? own.name : undefined,
      "aria-invalid": String(!own.name.trim()),
      // The name changes in place. A redraw here would swallow the next press.
      oninput: () => {
        own.name = input.value;
        input.setAttribute("aria-invalid", String(!input.value.trim()));
        onInput(input.value.trim());
        drawBar();
        askPreview();
      },
      onchange: () => say(input.value.trim() ? "" : `${what} is empty.`, true),
    });
    return input;
  }

  function kindsEditor() {
    const removed = model.removedKinds();
    return [
      h("h3", {}, "Kinds, their colors, and the words that place a track"),
      h(
        "p",
        { class: "rules-hint" },
        "These are the same in every type of session. Press Return to add a word.",
      ),
      model.draft.kinds.length
        ? h("div", { class: "kind-list" }, model.draft.kinds.map(kindRow))
        : h(
            "p",
            { class: "rules-hint" },
            "No kinds are left, so Tidy places no track.",
          ),
      h(
        "div",
        { class: "rules-actions" },
        h(
          "button",
          {
            type: "button",
            class: "rules-button",
            "data-key": "add-kind",
            disabled: model.draft.kinds.length >= LIMITS.kinds,
            onclick: () => {
              const id = newRuleId("kind");
              model.addKind(id);
              draw(`name:${id}`);
            },
          },
          "+ Add a kind",
        ),
        removed.map((base) =>
          putBack(base, () => {
            model.putBackKind(base.id);
            draw(`name:${base.id}`);
          }),
        ),
        model.removedTypes().map((base) =>
          putBack({ name: `the ${base.name} type` }, () => {
            model.putBackType(base.id);
            tab = base.id;
            draw(`type-name:${base.id}`);
          }),
        ),
      ),
      everythingBack(),
    ];
  }

  function putBack(base, act) {
    return h(
      "button",
      { type: "button", class: "rules-link", onclick: act },
      `Put ${base.name} back`,
    );
  }

  function everythingBack() {
    return h(
      "div",
      { class: "rules-actions" },
      asking === "all"
        ? removal(
            "all",
            "Every kind, word, color and type goes back to the standard, and what you added goes. Nothing is saved until you press Save rules.",
            "Put everything back",
            () => {
              model.resetAll();
              tab = EVERY;
              draw("tab:every");
              say(
                "Every rule is back to the standard. Press Save rules to keep that.",
              );
            },
          )
        : h(
            "button",
            {
              type: "button",
              class: "rules-link",
              "data-key": "remove:all",
              onclick: () => {
                asking = "all";
                draw("really:all");
              },
            },
            "Put every rule back to standard",
          ),
    );
  }

  function kindRow(kind) {
    const { id } = kind;
    const base = model.standardKind(id);
    const set = model.kindSet(id);
    const shown = () => kind.name.trim() || "this kind";
    const swatch = h("button", {
      type: "button",
      class: "kind-color",
      "data-key": `color:${id}`,
      "aria-expanded": String(openPalette === id),
      "aria-label": `Color of ${shown()}: ${colorName(kind.color, base?.color)}. Change`,
      onclick: () => {
        openPalette = openPalette === id ? "" : id;
        draw(openPalette ? `pick:${id}:0` : `color:${id}`);
      },
    });
    swatch.style.backgroundColor = css(kind.color);
    const marks = h("div", { class: "rule-marks" });
    const drawMarks = () => {
      const now = model.kindSet(id);
      marks.replaceChildren(
        ...(set.added
          ? [mark("", true)]
          : [
              ["name", "Name"],
              ["color", "Color"],
              ["words", "Words"],
            ].map(([rule, what]) =>
              mark(
                what,
                now[rule],
                () => model.resetKind(id, rule),
                `reset:${id}:${rule}`,
              ),
            )),
      );
    };
    drawMarks();
    // The name is typed in place, so what is named after the kind follows it.
    const rename = () => {
      drawMarks();
      row.setAttribute("aria-label", shown());
      const label = (selector, text) =>
        row.querySelector(selector)?.setAttribute("aria-label", text);
      label(
        ".kind-color",
        `Color of ${shown()}: ${colorName(kind.color, base?.color)}. Change`,
      );
      label("[data-word-for]", `Add a word for ${shown()}`);
      label(".rules-link", `Remove ${shown()}`);
    };
    const row = h(
      "div",
      { class: "kind-row", role: "group", "aria-label": shown() },
      swatch,
      nameInput(kind, "Name of this kind", `name:${id}`, rename),
      words(kind, base, shown()),
      marks,
      removal(
        id,
        `Remove ${shown()}? ${kind.words.length ? `Its ${plural(kind.words.length, "word")} go${kind.words.length === 1 ? "es" : ""} with it, and` : "With it gone,"} Tidy no longer places its tracks.`,
        `Remove ${shown()}`,
        () => {
          model.removeKind(id);
          draw("add-kind");
          say(`${shown()} is removed.`);
        },
      ),
      openPalette === id && palette(kind, base),
    );
    return row;
  }

  function palette(kind, base) {
    const colors = [...PALETTE];
    if (base) colors.push({ name: "the standard color", color: base.color });
    return h(
      "div",
      {
        class: "palette",
        role: "group",
        "aria-label": "Pick a color",
        onkeydown: (event) => {
          if (event.key !== "Escape") return;
          event.preventDefault();
          openPalette = "";
          draw(`color:${kind.id}`);
        },
      },
      colors.map(({ name, color }, index) => {
        const button = h("button", {
          type: "button",
          "aria-label": name,
          title: name,
          "aria-pressed": String(css(color) === css(kind.color)),
          "data-key": `pick:${kind.id}:${index}`,
          onclick: () => {
            kind.color = { ...color };
            openPalette = "";
            draw(`color:${kind.id}`);
          },
        });
        button.style.backgroundColor = css(color);
        return button;
      }),
    );
  }

  function words(kind, base, shown) {
    const input = h("input", {
      type: "text",
      class: "word-input",
      placeholder: "+ word",
      maxlength: String(LIMITS.text),
      "aria-label": `Add a word for ${shown}`,
      "data-key": `word:${kind.id}`,
      "data-word-for": kind.id,
      oninput: drawBar,
      onkeydown: (event) => {
        if (event.key !== "Enter" || event.isComposing) return;
        event.preventDefault();
        if (enterWord(input)) draw(`word:${kind.id}`);
      },
    });
    const standardWords = new Set(base?.words);
    return h(
      "div",
      { class: "words" },
      kind.words.map((word) =>
        h(
          "span",
          { class: standardWords.has(word) ? "word" : "word is-yours" },
          word,
          h(
            "button",
            {
              type: "button",
              "aria-label": `Remove the word ${word}`,
              onclick: () => {
                model.removeWord(kind.id, word);
                draw(`word:${kind.id}`);
                say(`“${word}” is removed from ${shown}.`);
              },
            },
            "×",
          ),
        ),
      ),
      input,
    );
  }

  function enterWord(input) {
    if (!input.value.trim()) return false;
    const { problem, word, from } = model.addWord(
      input.dataset.wordFor,
      input.value,
    );
    if (problem) {
      say(problem, true);
      return false;
    }
    input.value = "";
    const to = model.kind(input.dataset.wordFor).name;
    say(
      from
        ? `“${word}” moved from ${from} to ${to}. A word belongs to one kind.`
        : `“${word}” now places a track under ${to}.`,
    );
    return true;
  }

  // Returns false when a typed word cannot be entered. It stays in its field.
  function enterTypedWords() {
    return typedWords().every(enterWord);
  }

  function typeEditor() {
    const type = model.type(tab);
    const { id } = type;
    const set = model.typeSet(id);
    const nameMark = h("span", {});
    const drawNameMark = () =>
      nameMark.replaceChildren(
        mark(
          "Name",
          model.typeSet(id).name,
          set.added ? null : () => model.resetType(id, "name"),
          `reset:${id}:name`,
        ),
      );
    drawNameMark();
    const input = nameInput(
      type,
      "Name of this type",
      `type-name:${id}`,
      (name) => {
        const button = nodes.tabs.querySelector(
          `[data-key="${CSS.escape(`tab:${id}`)}"]`,
        );
        if (button) button.textContent = name || "Untitled type";
        drawNameMark();
        drawPreviewAs();
      },
    );
    return [
      h("label", { class: "type-name" }, h("span", {}, "Type name"), input),
      nameMark,
      h(
        "h3",
        {},
        "Order, top to bottom ",
        mark(
          "Order",
          set.order,
          () => model.resetType(id, "order"),
          `reset:${id}:order`,
        ),
      ),
      h(
        "p",
        { class: "rules-hint" },
        "Drag a row, or use the arrows. Tick Group to have a kind's group arrive ticked in a proposal. ",
        set.groups.length
          ? mark(
              "Groups",
              true,
              () => model.resetType(id, "groups"),
              `reset:${id}:groups`,
            )
          : "",
      ),
      h(
        "ol",
        { class: "order-list" },
        type.order.map((kindId, index) => orderRow(type, kindId, index, set)),
      ),
      h(
        "h3",
        { id: "names-title" },
        "Track names ",
        mark(
          "Track names",
          set.nameStyle,
          () => model.resetType(id, "nameStyle"),
          `reset:${id}:style`,
        ),
      ),
      h(
        "div",
        { role: "radiogroup", "aria-labelledby": "names-title" },
        NAME_STYLES.map((style) =>
          h(
            "label",
            { class: "name-style" },
            h("input", {
              type: "radio",
              name: "name-style",
              value: style.id,
              checked: type.name_style === style.id,
              "data-key": `style:${style.id}`,
              onchange: () => {
                type.name_style = style.id;
                draw();
              },
            }),
            h("span", {}, h("b", {}, style.name), h("small", {}, style.hint)),
          ),
        ),
      ),
      h(
        "p",
        { class: "rules-hint" },
        "Colors and words are the same in every session. Change them under Every session.",
      ),
      h(
        "div",
        { class: "rules-actions" },
        removal(
          id,
          `Remove ${type.name.trim() || "this type"}? Tidy asks again for the type of each project that has it.`,
          "Remove this type",
          () => {
            const { name } = type;
            model.removeType(id);
            tab = EVERY;
            draw("tab:every");
            say(`${name.trim() || "The type"} is removed.`);
          },
        ),
      ),
    ];
  }

  function orderRow(type, kindId, index, set) {
    const kind = model.kind(kindId);
    const name = kind.name.trim() || "(no name)";
    const move = (to, key) => {
      if (!model.move(type.id, kindId, to)) return;
      draw(key);
      say(`${name} is number ${to + 1} of ${type.order.length}.`);
    };
    const arrow = (direction, to, sign) =>
      h(
        "button",
        {
          type: "button",
          class: "arrow",
          "data-key": `${direction}:${kindId}`,
          "aria-label": `Move ${name} ${direction}`,
          disabled: to < 0 || to >= type.order.length,
          onclick: () => move(to, `${direction}:${kindId}`),
        },
        sign,
      );
    const row = h(
      "li",
      {
        draggable: "true",
        ondragstart: (event) => {
          dragged = kindId;
          event.dataTransfer.effectAllowed = "move";
          event.dataTransfer.setData("text/plain", name);
        },
        ondragover: (event) => {
          if (!dragged) return;
          event.preventDefault();
          row.classList.add("is-over");
        },
        ondragleave: () => row.classList.remove("is-over"),
        ondrop: (event) => {
          event.preventDefault();
          row.classList.remove("is-over");
          const kindDropped = dragged;
          dragged = "";
          if (!kindDropped || !model.move(type.id, kindDropped, index)) return;
          draw();
          say(
            `${model.kind(kindDropped).name} is number ${index + 1} of ${type.order.length}.`,
          );
        },
        ondragend: () => (dragged = ""),
      },
      h("span", { class: "grip", "aria-hidden": "true" }, "≡"),
      chip(kind.color),
      h("span", { class: "order-name" }, name),
      model.canGroup(kindId)
        ? h(
            "label",
            {
              class: `group-tick${set.groups.includes(kindId) ? " is-yours" : ""}`,
            },
            h("input", {
              type: "checkbox",
              checked: type.groups.includes(kindId),
              "aria-label": `Group ${name}`,
              "data-key": `group:${kindId}`,
              onchange: (event) => {
                model.setGroup(type.id, kindId, event.target.checked);
                draw();
              },
            }),
            "Group",
            h(
              "small",
              {},
              set.groups.includes(kindId) ? "you set" : "standard",
            ),
          )
        : h("span", { class: "group-tick is-never" }, "never grouped"),
      h(
        "span",
        { class: "arrows" },
        arrow("up", index - 1, "↑"),
        arrow("down", index + 1, "↓"),
      ),
    );
    return row;
  }

  const shownType = () =>
    model.type(tab) || model.type(previewType) || model.draft.types[0] || null;

  function drawPreviewAs() {
    const type = shownType();
    if (!type) {
      nodes.previewAs.replaceChildren("with the rules for every session");
      return;
    }
    if (tab !== EVERY) {
      nodes.previewAs.replaceChildren(
        "as ",
        h("b", {}, type.name.trim() || "Untitled type"),
      );
      return;
    }
    const select = h(
      "select",
      {
        "aria-label": "Preview as",
        "data-key": "preview-as",
        onchange: () => {
          previewType = select.value;
          askPreview();
        },
      },
      model.draft.types.map((own) =>
        h("option", { value: own.id }, own.name.trim() || "Untitled type"),
      ),
    );
    select.value = type.id;
    nodes.previewAs.replaceChildren("as ", select);
  }

  function askPreview() {
    clearTimeout(previewTimer);
    previewTimer = setTimeout(() => void loadPreview(), 150);
  }

  // The plugin places the tracks, with the code that a proposal uses.
  async function loadPreview() {
    const turn = (previewTurn += 1);
    const type = shownType();
    try {
      const preview = await sdk.invoke(operations.preview, {
        rules: model.forPreview(),
        ...(type ? { type_id: type.id } : {}),
      });
      if (turn === previewTurn) drawPreview(preview);
    } catch {
      if (turn !== previewTurn) return;
      nodes.preview.replaceChildren(
        h("p", { class: "rules-hint" }, "The preview is not available."),
      );
    }
  }

  function drawPreview(preview) {
    if (preview.too_large) {
      nodes.preview.replaceChildren(
        h(
          "p",
          { class: "rules-hint" },
          "This song has more tracks than a preview can lay out.",
        ),
      );
      return;
    }
    nodes.preview.replaceChildren(
      h(
        "p",
        { class: "rules-hint" },
        preview.sample
          ? sampleNote
          : "This song's tracks, as the latest survey read them.",
      ),
      h(
        "ol",
        { class: "preview-list" },
        preview.tracks.map((track, index) => {
          let note = "name kept";
          if (track.new) note = "new group";
          else if (track.was) note = `was “${track.was}”`;
          else if (!track.kind) note = "not placed, left where it is";
          const row = h(
            "li",
            { class: track.kind ? "" : "is-unplaced" },
            h("span", { class: "row-place" }, String(index + 1)),
            chip(track.color),
            h(
              "span",
              { class: "preview-name" },
              h("b", {}, track.name || "(no name)"),
              h("small", {}, note),
            ),
          );
          row.style.setProperty("--level", String(Math.min(track.level, 6)));
          return row;
        }),
      ),
      preview.not_listed
        ? h(
            "p",
            { class: "rules-hint" },
            `${preview.not_listed} more not listed.`,
          )
        : "",
    );
  }

  function drawBar() {
    const count = changes();
    if (!count) leaving = null;
    nodes.bar.hidden = !count;
    root.classList.toggle("has-changes", count > 0);
    if (!count) {
      nodes.bar.replaceChildren();
      return;
    }
    const button = (name, className, act, key) =>
      h(
        "button",
        {
          type: "button",
          class: className,
          "data-key": key,
          disabled: saving,
          onclick: act,
        },
        name,
      );
    const save = (next) =>
      button(
        saving ? "Saving…" : "Save rules",
        "rules-button is-main",
        () => void saveRules(next),
        "save",
      );
    if (leaving) {
      const leave = leaving;
      nodes.bar.replaceChildren(
        h(
          "span",
          { role: "alert" },
          `${plural(count, "change")} not saved. Leave this page?`,
        ),
        button(
          "Stay",
          "rules-button",
          () => {
            leaving = null;
            drawBar();
            focusOn("save");
          },
          "stay",
        ),
        button("Leave without saving", "rules-button is-danger", () => {
          discard();
          leave();
        }),
        save(leave),
      );
      return;
    }
    nodes.bar.replaceChildren(
      h("span", {}, `${plural(count, "change")} not saved`),
      button("Discard", "rules-button", () => {
        discard();
        draw(`tab:${model.type(tab) ? tab : EVERY}`);
        say("The changes are discarded.");
      }),
      save(null),
    );
  }

  function discard() {
    for (const input of typedWords()) input.value = "";
    model.discard();
    openPalette = asking = "";
    leaving = null;
  }

  async function saveRules(next) {
    if (saving || !enterTypedWords()) return;
    // Nothing can be edited meanwhile: the answer replaces what the page holds.
    saving = true;
    nodes.body.disabled = true;
    drawBar();
    let result;
    try {
      result = await sdk.invoke(operations.save, {
        revision: model.revision,
        rules: model.draft,
      });
    } catch (error) {
      result = {
        outcome: "failed",
        summary: error.message || "The rules could not be saved.",
      };
    }
    saving = false;
    nodes.body.disabled = false;
    if (result.outcome === "saved") {
      leaving = null;
      model.saved(result);
      draw("tab:" + tab);
      say(result.summary);
      await onSaved();
      next?.();
      return;
    }
    leaving = null;
    draw("save");
    if (result.outcome === "changed_elsewhere") {
      say("");
      notice(
        `${result.summary} Reloading shows those rules, and your changes on this page go.`,
      );
      focusOn("reload");
    } else if (result.outcome === "unreadable") {
      say("");
      notice(
        `${result.summary} Reloading shows the standard, and your changes on this page go.`,
      );
      focusOn("reload");
    } else say(result.summary, true);
  }

  function notice(message) {
    nodes.notice.hidden = !message;
    if (!message) return;
    nodes.notice.replaceChildren(
      h("p", { role: "alert" }, message),
      h(
        "button",
        {
          type: "button",
          class: "rules-button",
          "data-key": "reload",
          onclick: () => void load("The rules are as they are saved now."),
        },
        "Reload rules",
      ),
    );
  }

  async function load(message = "") {
    say("Reading the rules…");
    try {
      view = await sdk.invoke(operations.read, {});
    } catch (error) {
      nodes.body.hidden = true;
      say("");
      notice(error.message || "The rules are not available.");
      return;
    }
    for (const input of typedWords()) input.value = "";
    model = createRulesModel(view);
    previewType = view.project_type?.id || previewType;
    openPalette = asking = "";
    leaving = null;
    nodes.body.hidden = false;
    nodes.body.disabled = view.unreadable;
    notice(
      view.unreadable
        ? `The session rules could not be read, so this is the standard, and Tidy follows it. The file was left as it is, and nothing can be saved until it can be read or is gone: ${view.file}`
        : "",
    );
    draw();
    say(message);
  }

  return {
    async open() {
      tab = EVERY;
      say("");
      await load();
      root.querySelector("h1")?.focus();
    },
    // Runs leave at once, or asks first when something is not saved.
    leave(leave = onLeave) {
      if (!changes()) {
        leave();
        return;
      }
      leaving = leave;
      drawBar();
      focusOn("stay");
    },
  };
}
