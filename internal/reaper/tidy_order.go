package reaper

import "sort"

// TidyTrackOrder is the whole track list before and after. The applier moves
// nothing unless the live list still equals Current, and refuses a Proposed
// list that would put a track in another group. Movable names the ticked tracks
// the order was worked out from; if one of them changed meanwhile, the order no
// longer holds.
type TidyTrackOrder struct {
	Current  []TidyOrderTrack `json:"current"`
	Proposed []string         `json:"proposed"`
	Movable  []string         `json:"movable"`
}

type TidyOrderTrack struct {
	GUID        string `json:"guid"`
	FolderDepth int    `json:"folder_depth"`
}

func (o TidyTrackOrder) validate() error {
	if len(o.Current) < 1 || len(o.Current) > maxTidyTracks || len(o.Proposed) != len(o.Current) {
		return ErrInvalidTidyPlan
	}
	depths := make([]int, len(o.Current))
	known := make(map[string]int, len(o.Current))
	for index, track := range o.Current {
		if !validTidyTrackGUID(track.GUID) || track.FolderDepth < -maxTidyFolderDepth || track.FolderDepth > maxTidyFolderDepth {
			return ErrInvalidTidyPlan
		}
		if _, duplicate := known[track.GUID]; duplicate {
			return ErrInvalidTidyPlan
		}
		known[track.GUID] = index
		depths[index] = track.FolderDepth
	}
	proposed := make([]int, len(o.Proposed))
	seen := make(map[string]struct{}, len(o.Proposed))
	for index, guid := range o.Proposed {
		position, ok := known[guid]
		if _, duplicate := seen[guid]; duplicate || !ok {
			return ErrInvalidTidyPlan
		}
		seen[guid] = struct{}{}
		proposed[index] = position
	}
	movable := make(map[string]struct{}, len(o.Movable))
	for _, guid := range o.Movable {
		_, ok := known[guid]
		if _, duplicate := movable[guid]; duplicate || !ok {
			return ErrInvalidTidyPlan
		}
		movable[guid] = struct{}{}
	}
	if !tidyOrderKeepsGroups(depths, proposed) {
		return ErrInvalidTidyPlan
	}
	return nil
}

// movedGUIDs names the tracks and groups that change slot. It is empty for nil.
func (o *TidyTrackOrder) movedGUIDs() map[string]bool {
	moved := make(map[string]bool)
	if o == nil {
		return moved
	}
	depths := make([]int, len(o.Current))
	index := make(map[string]int, len(o.Current))
	for position, track := range o.Current {
		depths[position], index[track.GUID] = track.FolderDepth, position
	}
	order := make([]int, len(o.Proposed))
	for place, guid := range o.Proposed {
		order[place] = index[guid]
	}
	for position, isMoved := range tidyMovedTracks(depths, order) {
		if isMoved {
			moved[o.Current[position].GUID] = true
		}
	}
	return moved
}

// tidyOrderRow is one track as the order sees it. Kind is the place of its kind
// in the standard, from 1; zero means nothing places it. Ticked is false for a
// row the person left out and for a row with nothing to tick.
type tidyOrderRow struct {
	Depth  int
	Kind   int
	Ticked bool
}

type tidyTrackNode struct {
	index    int
	children []*tidyTrackNode
}

// tidyTrackTree reads REAPER's folder depths: a positive depth opens a group, a
// negative one closes that many after the track. closed is false when the
// project ends inside a group.
func tidyTrackTree(depths []int) (root *tidyTrackNode, closed bool) {
	root = &tidyTrackNode{index: -1}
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

func (n *tidyTrackNode) appendOrder(order []int) []int {
	if n.index >= 0 {
		order = append(order, n.index)
	}
	for _, child := range n.children {
		order = child.appendOrder(order)
	}
	return order
}

// tidyOrder returns the current index of the track that belongs at each place.
// Tracks and groups are ordered only among the ones beside them, so none
// changes group and a group moves as one block. Those that are placed and
// ticked are put in the standard's order of kinds, first come first within a
// kind, in the slots they held between them; every other one keeps its slot.
// The live probe never moved anything in a project that ends inside a group, so
// such a project keeps its order. ui/project-tidy/order.js does the same for
// the panel; both are held to testdata/tidy_order_cases.json.
func tidyOrder(rows []tidyOrderRow) []int {
	depths := make([]int, len(rows))
	for index, row := range rows {
		depths[index] = row.Depth
	}
	root, closed := tidyTrackTree(depths)
	if closed {
		root.sortByKind(rows)
	}
	return root.appendOrder(make([]int, 0, len(rows)))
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

// tidyOrderKeepsGroups reports whether order lists every group as one block
// with the same tracks in it.
func tidyOrderKeepsGroups(depths, order []int) bool {
	root, _ := tidyTrackTree(depths)
	root.sortByPlace(tidyPlaces(order))
	for place, index := range root.appendOrder(make([]int, 0, len(depths))) {
		if order[place] != index {
			return false
		}
	}
	return true
}

func (n *tidyTrackNode) sortByPlace(places []int) {
	sort.SliceStable(n.children, func(i, j int) bool { return places[n.children[i].index] < places[n.children[j].index] })
	for _, child := range n.children {
		child.sortByPlace(places)
	}
}

// tidyPlaces inverts an order: the new place of each current index.
func tidyPlaces(order []int) []int {
	places := make([]int, len(order))
	for place, index := range order {
		places[index] = place
	}
	return places
}

// tidyMovedTracks marks the tracks and groups that change slot among the ones
// beside them. A track inside a moved group is not itself moved.
func tidyMovedTracks(depths, order []int) []bool {
	moved := make([]bool, len(depths))
	places := tidyPlaces(order)
	root, _ := tidyTrackTree(depths)
	var compare func(node *tidyTrackNode)
	compare = func(node *tidyTrackNode) {
		after := append([]*tidyTrackNode(nil), node.children...)
		sort.SliceStable(after, func(i, j int) bool { return places[after[i].index] < places[after[j].index] })
		for slot, child := range node.children {
			if after[slot] != child {
				moved[after[slot].index] = true
			}
			compare(child)
		}
	}
	compare(root)
	return moved
}
