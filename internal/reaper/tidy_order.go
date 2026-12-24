package reaper

import (
	"slices"
	"sort"
)

// TidyTrackOrder is the whole track list before and after. The applier moves
// nothing unless the live list still equals Current, and refuses a Proposed
// list that would put a track in another group, except for the tracks that the
// plan items in Groups name. Proposed has a new group by its item's ID. Movable
// names the ticked tracks the order was worked out from; if one of them changed
// meanwhile, the order no longer holds.
type TidyTrackOrder struct {
	Current  []TidyOrderTrack `json:"current"`
	Proposed []string         `json:"proposed"`
	Movable  []string         `json:"movable"`
	Groups   []string         `json:"groups"`
}

type TidyOrderTrack struct {
	GUID        string `json:"guid"`
	FolderDepth int    `json:"folder_depth"`
}

// tidyNoGroup is the parent of a track outside any group, and the place of a
// group that is not there yet.
const tidyNoGroup = -1

// tidyArrangement is a TidyTrackOrder by index: before and after hold the group
// of each track, and the new groups count on after the tracks.
type tidyArrangement struct {
	before, after, order []int
}

// arrangement checks the order against the plan items it names.
func (o TidyTrackOrder) arrangement(items []TidyPlanItem) (tidyArrangement, error) {
	count := len(o.Current)
	if count < 1 || count > maxTidyTracks {
		return tidyArrangement{}, ErrInvalidTidyPlan
	}
	depths := make([]int, count)
	known := make(map[string]int, count+len(o.Groups))
	for index, track := range o.Current {
		if !validTidyTrackGUID(track.GUID) || track.FolderDepth < -maxTidyFolderDepth || track.FolderDepth > maxTidyFolderDepth {
			return tidyArrangement{}, ErrInvalidTidyPlan
		}
		if _, duplicate := known[track.GUID]; duplicate {
			return tidyArrangement{}, ErrInvalidTidyPlan
		}
		known[track.GUID] = index
		depths[index] = track.FolderDepth
	}
	movable, ok := tidyIndexes(o.Movable, known)
	if !ok {
		return tidyArrangement{}, ErrInvalidTidyPlan
	}

	root, closed := tidyTrackTree(depths)
	before := root.parents(count)
	after := slices.Clone(before)
	isJoined := make([]bool, count)
	total := count
	for _, id := range o.Groups {
		position := slices.IndexFunc(items, func(item TidyPlanItem) bool { return item.ID == id && item.Verb == TidyVerbGroupTracks })
		if _, duplicate := known[id]; duplicate || position < 0 || !closed {
			return tidyArrangement{}, ErrInvalidTidyPlan
		}
		item := items[position]
		members, ok := tidyIndexes(item.Payload.Tracks, known)
		target, isNew := total, item.Target.TrackGUID == ""
		if isNew {
			total++
			after = append(after, tidyNoGroup)
			known[id] = target
		} else {
			var exists bool
			if target, exists = known[item.Target.TrackGUID]; !exists || !slices.Contains(before, target) {
				return tidyArrangement{}, ErrInvalidTidyPlan
			}
		}
		if !ok || len(members) < 1 || isNew && len(members) < 2 {
			return tidyArrangement{}, ErrInvalidTidyPlan
		}
		for index := range members {
			// Only a ticked single track moves: a loose one, or one that is one
			// group deep and joins a group that is there.
			if index >= count || isJoined[index] || !movable[index] || before[index] == target || slices.Contains(before, index) ||
				before[index] != tidyNoGroup && (isNew || before[before[index]] != tidyNoGroup) {
				return tidyArrangement{}, ErrInvalidTidyPlan
			}
			isJoined[index] = true
			after[index] = target
		}
	}

	if _, ok := tidyIndexes(o.Proposed, known); !ok || len(o.Proposed) != total {
		return tidyArrangement{}, ErrInvalidTidyPlan
	}
	order := make([]int, total)
	for place, name := range o.Proposed {
		order[place] = known[name]
	}
	arrangement := tidyArrangement{before: before, after: after, order: order}
	if !arrangement.keepsGroupsWhole() {
		return tidyArrangement{}, ErrInvalidTidyPlan
	}
	return arrangement, nil
}

// tidyIndexes looks up a list of names. ok is false when one is unknown or
// names something twice.
func tidyIndexes(names []string, known map[string]int) (found map[int]bool, ok bool) {
	found = make(map[int]bool, len(names))
	for _, name := range names {
		index, exists := known[name]
		if !exists || found[index] {
			return nil, false
		}
		found[index] = true
	}
	return found, true
}

// keepsGroupsWhole reports whether the order lists every group as one block
// with exactly the tracks that belong in it.
func (a tidyArrangement) keepsGroupsWhole() bool {
	remaining := make(map[int]int)
	for _, index := range a.order {
		remaining[a.after[index]]++
	}
	open := []int{tidyNoGroup}
	for _, index := range a.order {
		for len(open) > 1 && remaining[open[len(open)-1]] == 0 {
			open = open[:len(open)-1]
		}
		group := open[len(open)-1]
		if a.after[index] != group {
			return false
		}
		remaining[group]--
		if remaining[index] > 0 {
			open = append(open, index)
		}
	}
	return true
}

// moved marks what changes group, and what changes slot among the ones that
// stay beside it. A new group counts from the slot of its first track, where it is
// made. A track inside a moved group is not itself moved.
func (a tidyArrangement) moved() []bool {
	moved := make([]bool, len(a.after))
	isNew := func(index int) bool { return index >= len(a.before) }
	stays := func(index int) bool { return !isNew(index) && a.before[index] == a.after[index] }
	slots, next := make(map[int][]int), make(map[int]int)
	for index, group := range a.before {
		if stays(index) {
			slots[group] = append(slots[group], index)
		} else if made := a.after[index]; isNew(made) && !slices.Contains(slots[group], made) {
			slots[group] = append(slots[group], made)
		}
	}
	for _, index := range a.order {
		if !stays(index) && !isNew(index) {
			moved[index] = true
			continue
		}
		group := a.after[index]
		moved[index] = isNew(index) || slots[group][next[group]] != index
		next[group]++
	}
	return moved
}

// movedGUIDs names the tracks that move. It is empty for nil.
func (o *TidyTrackOrder) movedGUIDs(items []TidyPlanItem) map[string]bool {
	moved := make(map[string]bool)
	if o == nil {
		return moved
	}
	arrangement, err := o.arrangement(items)
	if err != nil {
		return moved
	}
	for index, isMoved := range arrangement.moved() {
		if isMoved && index < len(o.Current) {
			moved[o.Current[index].GUID] = true
		}
	}
	return moved
}

// tidyOrderRow is one track as the order sees it. Kind is the place of its kind
// in the standard, from 1; zero means nothing places it. Ticked is false for a
// row the person left out and for a row with nothing to tick. Idle is a placed
// row with nothing to tick: once a group is made it is ordered like a ticked
// one, because its slot was right only without the group. Joins means that the
// group row of its kind takes the track along.
type tidyOrderRow struct {
	Depth  int
	Kind   int
	Ticked bool
	Idle   bool
	Joins  bool
}

// tidyOrderGroup is one ticked group row. At is the index of the group that is
// there already, or tidyNoGroup for a new one.
type tidyOrderGroup struct {
	Kind int
	At   int
}

// tidyOrderMove is one step of the owner's: the track at the index At goes By
// places down among the ones beside it, or up when By is negative.
type tidyOrderMove struct {
	At int
	By int
}

type tidyTrackNode struct {
	index    int
	children []*tidyTrackNode
}

// tidyTrackTree reads REAPER's folder depths: a positive depth opens a group, a
// negative one closes that many after the track. closed is false when the
// project ends inside a group.
func tidyTrackTree(depths []int) (root *tidyTrackNode, closed bool) {
	root = &tidyTrackNode{index: tidyNoGroup}
	stack := []*tidyTrackNode{root}
	for index, depth := range depths {
		node := &tidyTrackNode{index: index}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, node)
		if depth > 0 {
			stack = append(stack, node)
			continue
		}
		for ; depth < 0 && len(stack) > 1; depth++ {
			stack = stack[:len(stack)-1]
		}
	}
	return root, len(stack) == 1
}

// walk visits every track front to back with the group it is in.
func (n *tidyTrackNode) walk(visit func(node, parent *tidyTrackNode)) {
	for _, child := range n.children {
		visit(child, n)
		child.walk(visit)
	}
}

// parents returns the index of each track's group.
func (n *tidyTrackNode) parents(count int) []int {
	parents := make([]int, count)
	n.walk(func(node, parent *tidyTrackNode) { parents[node.index] = parent.index })
	return parents
}

// tidyOrder returns the current index of the track that belongs at each place.
// A new group has the index of its row in groups, counted on after the tracks.
// made says which groups were carried out: a new one needs two tracks, one that
// is there needs one.
//
// A new group takes the slot of its first track, and a track that joins a group
// goes to its end. Then tracks and groups are ordered only among the ones
// beside them, and a group moves as one block. Those that are placed and ticked
// are put in the standard's order of kinds, first come first within a kind, in
// the slots they held between them; every other one keeps its slot. The owner's
// moves come last, in the order they were made, and only those of ticked tracks:
// what a track passes makes room for it. The live
// probes never moved anything in a project that ends inside a group, so such a
// project keeps its order. ui/project-tidy/order.js does the same for the
// panel; both are held to testdata/tidy_order_cases.json.
func tidyOrder(rows []tidyOrderRow, groups []tidyOrderGroup, moves ...tidyOrderMove) (order []int, made []bool) {
	depths := make([]int, len(rows))
	for index, row := range rows {
		depths[index] = row.Depth
	}
	root, closed := tidyTrackTree(depths)
	made = make([]bool, len(groups))
	if closed {
		root.joinGroups(rows, groups, made)
		all := slices.Clone(rows)
		if slices.Contains(made, true) {
			for index, row := range all {
				all[index].Ticked = row.Ticked || row.Idle
			}
		}
		for _, group := range groups {
			all = append(all, tidyOrderRow{Kind: group.Kind, Ticked: true})
		}
		root.sortByKind(all)
		root.shift(rows, moves)
	}
	root.walk(func(node, _ *tidyTrackNode) { order = append(order, node.index) })
	return order, made
}

func (n *tidyTrackNode) joinGroups(rows []tidyOrderRow, groups []tidyOrderGroup, made []bool) {
	nodes, parents := make([]*tidyTrackNode, len(rows)), make([]*tidyTrackNode, len(rows))
	n.walk(func(node, parent *tidyTrackNode) { nodes[node.index], parents[node.index] = node, parent })
	isGroup := make([]bool, len(rows))
	for index, node := range nodes {
		isGroup[index] = len(node.children) > 0
	}
	for position, group := range groups {
		isNew := group.At == tidyNoGroup
		if !isNew && !isGroup[group.At] {
			continue
		}
		var members []*tidyTrackNode
		for index, row := range rows {
			if row.Joins && row.Ticked && row.Kind == group.Kind && !isGroup[index] && (!isNew || parents[index] == n) {
				members = append(members, nodes[index])
			}
		}
		if len(members) == 0 || isNew && len(members) == 1 {
			continue
		}
		target := &tidyTrackNode{index: len(rows) + position}
		if isNew {
			n.children = slices.Insert(n.children, slices.Index(n.children, members[0]), target)
		} else {
			target = nodes[group.At]
		}
		for _, member := range members {
			parent := parents[member.index]
			slot := slices.Index(parent.children, member)
			parent.children = slices.Delete(parent.children, slot, slot+1)
			target.children = append(target.children, member)
		}
		made[position] = true
	}
}

// shift carries out the owner's moves. A move past either end stops there.
func (n *tidyTrackNode) shift(rows []tidyOrderRow, moves []tidyOrderMove) {
	if len(moves) == 0 {
		return
	}
	parents := make(map[int]*tidyTrackNode)
	n.walk(func(node, parent *tidyTrackNode) { parents[node.index] = parent })
	for _, move := range moves {
		if move.At < 0 || move.At >= len(rows) || !rows[move.At].Ticked {
			continue
		}
		parent := parents[move.At]
		slot := slices.IndexFunc(parent.children, func(node *tidyTrackNode) bool { return node.index == move.At })
		node := parent.children[slot]
		rest := slices.Delete(parent.children, slot, slot+1)
		parent.children = slices.Insert(rest, max(0, min(slot+move.By, len(rest))), node)
	}
}

func (n *tidyTrackNode) sortByKind(rows []tidyOrderRow) {
	var slots []int
	var moving []*tidyTrackNode
	for slot, child := range n.children {
		child.sortByKind(rows)
		if row := rows[child.index]; row.Ticked && row.Kind > 0 {
			slots = append(slots, slot)
			moving = append(moving, child)
		}
	}
	sort.SliceStable(moving, func(i, j int) bool { return rows[moving[i].index].Kind < rows[moving[j].index].Kind })
	for position, slot := range slots {
		n.children[slot] = moving[position]
	}
}
