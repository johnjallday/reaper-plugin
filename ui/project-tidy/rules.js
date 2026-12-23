// The session rules as the page edits them. Nothing here is saved: the page sends
// a whole rule set to the plugin, which decides what the owner set.

export const PALETTE = [
  { name: "red", color: { red: 229, green: 72, blue: 77 } },
  { name: "orange", color: { red: 240, green: 140, blue: 46 } },
  { name: "yellow", color: { red: 229, green: 192, blue: 75 } },
  { name: "green", color: { red: 76, green: 175, blue: 122 } },
  { name: "teal", color: { red: 45, green: 168, blue: 160 } },
  { name: "blue", color: { red: 74, green: 141, blue: 240 } },
  { name: "purple", color: { red: 157, green: 107, blue: 255 } },
  { name: "pink", color: { red: 229, green: 107, blue: 176 } },
  { name: "grey", color: { red: 138, green: 144, blue: 156 } },
];

export const NAME_STYLES = [
  {
    id: "keep",
    name: "Leave names alone",
    hint: "only a track with no name gets one",
  },
  { id: "title", name: "Title Case", hint: "“lead vox” becomes “Lead Vox”" },
  { id: "upper", name: "UPPER CASE", hint: "“lead vox” becomes “LEAD VOX”" },
];

export const LIMITS = { kinds: 32, types: 16, words: 64, text: 40 };

const byId = (list, id) => list.find((entry) => entry.id === id);
const ids = (list) => list.map((entry) => entry.id);
const same = (first, second) =>
  JSON.stringify(first) === JSON.stringify(second);
const sameColor = (first, second) =>
  first.red === second.red &&
  first.green === second.green &&
  first.blue === second.blue;

export const copyRules = (rules) => structuredClone(rules);

// Two spellings of one word, as the plugin compares them.
export function wordKey(word) {
  return word
    .toLowerCase()
    .split(/[^\p{L}\p{Nd}]+/u)
    .filter(Boolean)
    .join(" ");
}

const hasWord = (words, word) =>
  words.some((other) => wordKey(other) === wordKey(word));
const wordsWithout = (words, others) =>
  words.filter((word) => !hasWord(others, word));

export function colorName(color, standard) {
  const known = PALETTE.find((entry) => sameColor(entry.color, color));
  if (known) return known.name;
  if (standard && sameColor(standard, color)) return "the standard color";
  return `${color.red}, ${color.green}, ${color.blue}`;
}

// The plugin has the same two functions, and the same cases hold both to one
// answer: naturalTidyOrder and completeTidyOrder in tidy_rules.go.
export function naturalOrder(standard, kinds, noGroup) {
  const known = standard.filter((id) => kinds.includes(id));
  const added = kinds.filter((id) => !standard.includes(id));
  const last = known.findIndex((id) => noGroup.includes(id));
  known.splice(last < 0 ? known.length : last, 0, ...added);
  return known;
}

export function completeOrder(order, natural) {
  const complete = order.filter(
    (id, index) => natural.includes(id) && order.indexOf(id) === index,
  );
  for (let index = natural.length - 1; index >= 0; index -= 1) {
    if (complete.includes(natural[index])) continue;
    const next = natural
      .slice(index + 1)
      .find((following) => complete.includes(following));
    const slot = next === undefined ? complete.length : complete.indexOf(next);
    complete.splice(slot, 0, natural[index]);
  }
  return complete;
}

// Puts the kinds in the standard's order and gives every type an order that
// names each of them once.
function settle(rules, standard, noGroup) {
  const natural = naturalOrder(ids(standard.kinds), ids(rules.kinds), noGroup);
  rules.kinds = natural.map((id) => byId(rules.kinds, id));
  for (const type of rules.types) {
    type.order = completeOrder(type.order, natural);
    type.groups = natural.filter((id) => type.groups.includes(id));
  }
  return rules;
}

export function createRulesModel(view) {
  const standard = view.standard;
  const noGroup = view.no_group;
  let saved = copyRules(view.rules);
  let draft = copyRules(view.rules);
  let revision = view.revision;

  const kind = (id) => byId(draft.kinds, id);
  const type = (id) => byId(draft.types, id);
  const standardKind = (id) => byId(standard.kinds, id);
  const standardType = (id) => byId(standard.types, id);
  const natural = () =>
    naturalOrder(ids(standard.kinds), ids(draft.kinds), noGroup);

  // Takes a word away from the kind that has it, and names that kind.
  function takeWord(word, except) {
    for (const other of draft.kinds) {
      if (other.id === except || !hasWord(other.words, word)) continue;
      other.words = wordsWithout(other.words, [word]);
      return other.name;
    }
    return "";
  }

  // What the owner set on a kind or a type: the names of the rules that differ
  // from the standard. One the owner added differs in everything.
  function kindSet(id) {
    const own = kind(id);
    const base = standardKind(id);
    return {
      added: !base,
      name: own.name !== base?.name,
      color: !base || !sameColor(own.color, base.color),
      words:
        !base ||
        wordsWithout(own.words, base.words).length > 0 ||
        wordsWithout(base.words, own.words).length > 0,
    };
  }
  function typeSet(id) {
    const own = type(id);
    const base = standardType(id);
    const groups = base?.groups || [];
    return {
      added: !base,
      name: own.name !== base?.name,
      order: !same(own.order, natural()),
      nameStyle: own.name_style !== (base?.name_style || "keep"),
      groups: ids(draft.kinds).filter(
        (kindId) => own.groups.includes(kindId) !== groups.includes(kindId),
      ),
    };
  }

  return {
    standard,
    get draft() {
      return draft;
    },
    get revision() {
      return revision;
    },
    kind,
    type,
    standardKind,
    kindSet,
    typeSet,
    canGroup: (id) => !noGroup.includes(id),

    // One for each rule that a save would change.
    changes() {
      let count = 0;
      const compare = (before, after, rules) => {
        for (const own of after) {
          const old = byId(before, own.id);
          count += old ? rules(old, own).filter(Boolean).length : 1;
        }
        count += before.filter((old) => !byId(after, old.id)).length;
      };
      compare(saved.kinds, draft.kinds, (old, own) => [
        old.name !== own.name,
        !sameColor(old.color, own.color),
        !same(old.words.map(wordKey).sort(), own.words.map(wordKey).sort()),
      ]);
      const both = (id) => byId(saved.kinds, id) && byId(draft.kinds, id);
      compare(saved.types, draft.types, (old, own) => [
        old.name !== own.name,
        old.name_style !== own.name_style,
        !same(old.order.filter(both), own.order.filter(both)),
        ...ids(draft.kinds)
          .filter(both)
          .map((id) => old.groups.includes(id) !== own.groups.includes(id)),
      ]);
      return count;
    },
    discard() {
      draft = copyRules(saved);
    },
    saved(result) {
      saved = copyRules(result.rules);
      draft = copyRules(result.rules);
      revision = result.revision;
    },

    addWord(id, text) {
      const word = text.trim();
      if (!wordKey(word)) return { problem: "Type a word with a letter." };
      const own = kind(id);
      if (hasWord(own.words, word))
        return { problem: `“${word}” is under ${own.name} already.` };
      if (own.words.length >= LIMITS.words)
        return { problem: `${own.name} has as many words as it can hold.` };
      const from = takeWord(word, id);
      own.words.push(word);
      return { word, from };
    },
    removeWord(id, word) {
      kind(id).words = wordsWithout(kind(id).words, [word]);
    },
    addKind(id) {
      draft.kinds.push({
        id,
        name: freeName(draft.kinds, "New kind"),
        color: { ...PALETTE.at(-1).color },
        words: [],
      });
      settle(draft, standard, noGroup);
    },
    removeKind(id) {
      draft.kinds = draft.kinds.filter((own) => own.id !== id);
      settle(draft, standard, noGroup);
    },
    // The standard's kinds and types that were removed.
    removedKinds: () => standard.kinds.filter((base) => !kind(base.id)),
    removedTypes: () => standard.types.filter((base) => !type(base.id)),
    // A word that another kind has by now stays there.
    putBackKind(id) {
      const base = copyRules(standardKind(id));
      const taken = draft.kinds.flatMap((own) => own.words);
      base.words = wordsWithout(base.words, taken);
      draft.kinds.push(base);
      settle(draft, standard, noGroup);
    },
    putBackType(id) {
      const at = standard.types.findIndex((base) => base.id === id);
      draft.types.splice(at, 0, copyRules(standard.types[at]));
      settle(draft, standard, noGroup);
    },
    resetKind(id, rule) {
      const own = kind(id);
      const base = standardKind(id);
      if (rule !== "words") {
        own[rule] = structuredClone(base[rule]);
        return;
      }
      // Each word goes back to the kind that has it in the standard.
      const left = wordsWithout(own.words, base.words);
      for (const word of base.words) takeWord(word, id);
      own.words = [...base.words];
      for (const word of left) {
        const home = standard.kinds.find((other) => hasWord(other.words, word));
        const spelled = home?.words.find((own) => hasWord([own], word));
        if (home && kind(home.id)) kind(home.id).words.push(spelled);
      }
    },

    addType(id) {
      draft.types.push({
        id,
        name: freeName(draft.types, "New type"),
        order: natural(),
        name_style: "keep",
        groups: [],
      });
    },
    removeType(id) {
      draft.types = draft.types.filter((own) => own.id !== id);
    },
    resetType(id, rule) {
      const base = standardType(id);
      if (rule === "order") type(id).order = natural();
      else if (rule === "groups")
        type(id).groups = natural().filter((kindId) =>
          base?.groups.includes(kindId),
        );
      else if (rule === "nameStyle")
        type(id).name_style = base?.name_style || "keep";
      else type(id).name = base.name;
    },
    resetAll() {
      draft = settle(copyRules(standard), standard, noGroup);
    },
    // Moves a kind to a place counted from 0, and says whether it moved.
    move(typeId, id, to) {
      const { order } = type(typeId);
      const from = order.indexOf(id);
      if (from < 0 || to < 0 || to >= order.length || from === to) return false;
      order.splice(from, 1);
      order.splice(to, 0, id);
      return true;
    },
    setGroup(typeId, id, ticked) {
      type(typeId).groups = natural().filter((kindId) =>
        kindId === id ? ticked : type(typeId).groups.includes(kindId),
      );
    },

    // What the preview is asked with. A name that is still being typed must not
    // stop it.
    forPreview() {
      const rules = copyRules(draft);
      for (const own of [...rules.kinds, ...rules.types])
        own.name = own.name.trim() || "(no name)";
      return rules;
    },
  };
}

function freeName(list, name) {
  const taken = new Set(list.map((entry) => entry.name.trim().toLowerCase()));
  let free = name;
  for (let number = 2; taken.has(free.toLowerCase()); number += 1)
    free = `${name} ${number}`;
  return free;
}

export function newRuleId(prefix, cryptoImpl = globalThis.crypto) {
  const bytes = cryptoImpl.getRandomValues(new Uint8Array(8));
  const hex = [...bytes].map((byte) => byte.toString(16).padStart(2, "0"));
  return `${prefix}-${hex.join("")}`;
}
