// The same order as internal/reaper/tidy_order.go, so the panel can show each
// track's place while rows are ticked. Both are held to
// internal/reaper/testdata/tidy_order_cases.json; the plugin works the order
// out again before anything moves.

function trackTree(rows) {
  const root = { children: [] };
  const stack = [root];
  rows.forEach((row, index) => {
    const node = { index, children: [], level: stack.length - 1 };
    stack.at(-1).children.push(node);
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

function walk(node, visit) {
  for (const child of node.children) {
    visit(child);
    walk(child, visit);
  }
}

// Rows are { depth, kind, ticked }. The result is the current index of the
// track that belongs at each place.
export function trackOrder(rows) {
  const { root, closed } = trackTree(rows);
  if (closed) sortByKind(root, rows);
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
