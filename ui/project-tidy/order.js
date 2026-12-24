// The same order as internal/reaper/tidy_order.go, so the panel can show each
// track's place while rows are ticked. Both are held to
// internal/reaper/testdata/tidy_order_cases.json; the plugin works the order
// out again before anything moves.

function trackTree(rows) {
  const root = { index: -1, children: [] };
  const stack = [root];
  rows.forEach((row, index) => {
    const node = { index, children: [], level: stack.length - 1 };
    node.parent = stack.at(-1);
    node.parent.children.push(node);
    if (row.depth > 0) stack.push(node);
    else
      for (let depth = row.depth; depth < 0 && stack.length > 1; depth += 1)
        stack.pop();
  });
  return { root, closed: stack.length === 1 };
}

function sortByKind(node, rows) {
  const slots = [];
  const moving = [];
  node.children.forEach((child, slot) => {
    sortByKind(child, rows);
    if (rows[child.index].ticked && rows[child.index].kind > 0) {
      slots.push(slot);
      moving.push(child);
    }
  });
  moving.sort((left, right) => rows[left.index].kind - rows[right.index].kind);
  slots.forEach((slot, position) => {
    node.children[slot] = moving[position];
  });
}

// Carries out the person's moves. A move past either end stops there.
function shift(root, rows, moves) {
  if (!moves.length) return;
  const nodes = [];
  walk(root, (node, parent) => (nodes[node.index] = { node, parent }));
  for (const { at, by } of moves) {
    if (!rows[at]?.ticked) continue;
    const { node, parent } = nodes[at];
    const slot = parent.children.indexOf(node);
    parent.children.splice(slot, 1);
    const last = parent.children.length;
    parent.children.splice(Math.max(0, Math.min(slot + by, last)), 0, node);
  }
}

function walk(node, visit) {
  for (const child of node.children) {
    visit(child, node);
    walk(child, visit);
  }
}

// Puts the tracks of each ticked group row in their group. True when any was
// made: a new group needs two tracks, one that is there needs one.
function joinGroups(root, rows, groups) {
  const nodes = [];
  walk(root, (node) => {
    nodes[node.index] = node;
    node.isGroup = node.children.length > 0;
  });
  let made = false;
  groups.forEach((group, position) => {
    const isNew = group.at < 0;
    if (!isNew && !nodes[group.at]?.isGroup) return;
    const members = nodes.filter(
      (node, index) =>
        rows[index].joins &&
        rows[index].ticked &&
        rows[index].kind === group.kind &&
        !node.isGroup &&
        (!isNew || node.parent === root),
    );
    if (members.length < (isNew ? 2 : 1)) return;
    let target = nodes[group.at];
    if (isNew) {
      target = { index: rows.length + position, children: [] };
      root.children.splice(root.children.indexOf(members[0]), 0, target);
    }
    for (const member of members) {
      const siblings = member.parent.children;
      siblings.splice(siblings.indexOf(member), 1);
      target.children.push(member);
    }
    made = true;
  });
  return made;
}

// Rows are { depth, kind, ticked, idle, joins }, groups { kind, at } with -1 for
// a new one, moves { at, by } in the order they were made. The result is the current index of the track that belongs at each
// place; a new group counts on after the tracks, by its position in groups.
export function trackOrder(rows, groups = [], moves = []) {
  const { root, closed } = trackTree(rows);
  if (closed) {
    const made = joinGroups(root, rows, groups);
    sortByKind(root, [
      ...rows.map((row) => ({
        kind: row.kind,
        ticked: row.ticked || (made && row.idle),
      })),
      ...groups.map((group) => ({ kind: group.kind, ticked: true })),
    ]);
    shift(root, rows, moves);
  }
  const order = [];
  walk(root, (node) => order.push(node.index));
  return order;
}

// How many groups each track is inside.
export function trackLevels(rows) {
  const levels = [];
  walk(trackTree(rows).root, (node) => (levels[node.index] = node.level));
  return levels;
}
