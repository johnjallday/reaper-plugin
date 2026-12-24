package reaper

import (
	"fmt"
	"slices"
	"strings"
)

// tidySoundChanges says in words what each thing the inspector finds on a
// group's own track is. The live renders in scripts/spikes/reaper-track-group
// settled the list: a group with none of them leaves the sound as it is.
var tidySoundChanges = map[string]string{
	"effect":          "has an effect",
	"input_effect":    "has an input effect",
	"fader":           "has its fader away from 0 dB",
	"pan":             "is panned",
	"width":           "has its width away from 100 %",
	"mute":            "is muted",
	"phase":           "has its phase inverted",
	"solo":            "is soloed",
	"solo_defeat":     "has solo defeat on",
	"master_send":     "has its master send off or changed",
	"send":            "sends to another track",
	"hardware_output": "has a hardware output",
	"envelope":        "has an envelope",
	"vca":             "follows a VCA leader",
	"pan_mode":        "has a pan mode that Tidy does not know",
	"pan_law":         "has a pan law that changes the level",
}

const (
	tidySoloedNote     = "A track is soloed, so no group is proposed."
	tidyLeftAloneWords = "Left alone: would change the sound."
	maxTidyQuotedRunes = 60
)

// tidyGroupProposal is what the group rows offer. at is the index of the group
// that is there, or tidyNoGroup for a new one.
type tidyGroupProposal struct {
	kind    int
	at      int
	members []int
}

// tidyGroupReader answers what a move between groups does in one project.
type tidyGroupReader struct {
	state   TidyInspectedState
	parents []int
	isGroup []bool
	closed  bool
}

func newTidyGroupReader(state TidyInspectedState) tidyGroupReader {
	depths := make([]int, len(state.Tracks))
	for index, track := range state.Tracks {
		depths[index] = track.FolderDepth
	}
	root, closed := tidyTrackTree(depths)
	reader := tidyGroupReader{state: state, parents: root.parents(len(depths)), isGroup: make([]bool, len(depths)), closed: closed}
	for _, parent := range reader.parents {
		if parent != tidyNoGroup {
			reader.isGroup[parent] = true
		}
	}
	return reader
}

// groupsAround lists the groups a track is in, the nearest first.
func (r tidyGroupReader) groupsAround(index int) []int {
	var groups []int
	for group := r.parents[index]; group != tidyNoGroup; group = r.parents[group] {
		groups = append(groups, group)
	}
	return groups
}

// soundChange says what moving a track into a group would do to the sound, or
// "" when nothing. It looks at every group that the move adds to the track's
// way to the master or takes from it. at is tidyNoGroup for a new group.
func (r tidyGroupReader) soundChange(index, at int) string {
	track := r.state.Tracks[index]
	if track.SoloDefeat {
		return "Solo defeat is on for this track, and it works differently inside a group."
	}
	left, joined := r.groupsAround(index), []int(nil)
	if at != tidyNoGroup {
		joined = append([]int{at}, r.groupsAround(at)...)
	}
	for _, group := range append(slices.Clone(joined), left...) {
		if slices.Contains(left, group) && slices.Contains(joined, group) {
			continue
		}
		owner := r.state.Tracks[group]
		if len(owner.SoundChanges) > 0 {
			words := make([]string, len(owner.SoundChanges))
			for position, change := range owner.SoundChanges {
				words[position] = tidySoundChanges[change]
				if change == "effect" && owner.Effect != "" {
					words[position] = "has the effect " + quoteTidy(owner.Effect)
				}
			}
			return fmt.Sprintf("The group %s %s.", r.title(group), joinTidyWords(words))
		}
		// What the group feeds: the group around it, or the master.
		fed, name := r.state.Project.MasterChannels, "the master"
		if parent := r.parents[group]; parent != tidyNoGroup {
			fed, name = r.state.Tracks[parent].Channels, "the group around it"
		}
		if track.SendChannels > 2 && owner.Channels != fed {
			return fmt.Sprintf("This track sends more than two channels, and the group %s has not as many as %s.", r.title(group), name)
		}
	}
	return ""
}

func (r tidyGroupReader) title(index int) string {
	if name := r.state.Tracks[index].Name; name != "" {
		return quoteTidy(name)
	}
	return fmt.Sprintf("on track %d", index+1)
}

func quoteTidy(value string) string {
	runes := []rune(value)
	if len(runes) > maxTidyQuotedRunes {
		value = string(runes[:maxTidyQuotedRunes]) + "…"
	}
	return `"` + value + `"`
}

func joinTidyWords(words []string) string {
	if len(words) == 1 {
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// propose works out the group of every kind that has something to do, and what
// to say on the rows of the tracks that a group row takes along or leaves out.
//
// A kind's group is the one that placeTidyTracks places as that kind; one
// inside another of the same kind does not count. Only single tracks move, and
// only a loose one or one that is one group deep.
func (r tidyGroupReader) propose(placements []tidyPlacement, roles []TidyTrackRoleConvention, style string) (proposals []tidyGroupProposal, notes map[int]string, leftAlone int) {
	notes = make(map[int]string)
	if !r.closed || r.state.Project.Soloed {
		return nil, notes, 0
	}
	for position, role := range roles {
		if !tidyKindCanGroup(role.Name) {
			continue
		}
		kind, label := position+1, role.Label
		var groups, away []int
		loose := 0
		for index := range r.state.Tracks {
			around := r.groupsAround(index)
			if placements[index].kindOrder != kind || slices.ContainsFunc(around, func(group int) bool { return placements[group].kindOrder == kind }) {
				continue
			}
			if r.isGroup[index] {
				groups = append(groups, index)
				continue
			}
			away = append(away, index)
			if len(around) == 0 {
				loose++
			}
		}
		if len(groups) == 0 && loose < 2 {
			continue
		}
		if len(groups) > 1 {
			for _, index := range away {
				notes[index] = fmt.Sprintf("Stays: both %s and %s could be the group for %s.", r.title(groups[0]), r.title(groups[1]), label)
			}
			continue
		}
		proposal := tidyGroupProposal{kind: kind, at: tidyNoGroup}
		if len(groups) == 1 {
			proposal.at = groups[0]
		}
		var left []int
		for _, index := range away {
			depth := len(r.groupsAround(index))
			if proposal.at == tidyNoGroup && depth > 0 {
				continue
			}
			if depth > 1 {
				notes[index] = "Stays: it is more than one group deep."
			} else if change := r.soundChange(index, proposal.at); change != "" {
				notes[index] = tidyLeftAloneWords + " " + change
				left = append(left, index)
			} else {
				proposal.members = append(proposal.members, index)
			}
		}
		leftAlone += len(left)
		if len(proposal.members) == 0 || proposal.at == tidyNoGroup && len(proposal.members) < 2 {
			continue
		}
		for _, index := range proposal.members {
			if proposal.at == tidyNoGroup {
				notes[index] = fmt.Sprintf("Joins the new group %q if its row is ticked.", styleTidyName(label, style))
			} else {
				notes[index] = fmt.Sprintf("Joins the group %s if its row is ticked.", r.title(proposal.at))
			}
		}
		proposals = append(proposals, proposal)
	}
	return proposals, notes, leftAlone
}

// guessNote says what the group row of its kind does with a track that the assistant
// placed. Only a group that is offered without the guess takes it along.
func (r tidyGroupReader) guessNote(index, kind int, proposals []tidyGroupProposal, conventions TidyConventions) string {
	position := slices.IndexFunc(proposals, func(proposal tidyGroupProposal) bool { return proposal.kind == kind })
	if position < 0 || r.isGroup[index] {
		return ""
	}
	at, around := proposals[position].at, r.groupsAround(index)
	switch {
	case at != tidyNoGroup && slices.Contains(around, at) || at == tidyNoGroup && len(around) > 0:
		return ""
	case len(around) > 1:
		return "Stays: it is more than one group deep."
	}
	if change := r.soundChange(index, at); change != "" {
		return tidyLeftAloneWords + " " + change
	}
	if at == tidyNoGroup {
		return fmt.Sprintf("Joins the new group %q if both rows are ticked.", styleTidyName(conventions.Roles[kind-1].Label, conventions.NameStyle))
	}
	return fmt.Sprintf("Joins the group %s if both rows are ticked.", r.title(at))
}

// reason names the tracks of a group row, as many as fit.
func (r tidyGroupReader) reason(proposal tidyGroupProposal) string {
	count := len(proposal.members)
	text := fmt.Sprintf("%d loose tracks go into a new, empty group:", count)
	if proposal.at != tidyNoGroup {
		text = fmt.Sprintf("%d tracks join this group:", count)
		if count == 1 {
			text = "1 track joins this group:"
		}
	}
	for position, index := range proposal.members {
		name := " track " + fmt.Sprint(index+1)
		if r.state.Tracks[index].Name != "" {
			name = " " + r.title(index)
		}
		if group := r.parents[index]; group != tidyNoGroup {
			name += " from " + r.title(group)
		}
		if len(text)+len(name) > maxTidyReasonBytes-40 {
			return fmt.Sprintf("%s and %d more.", strings.TrimSuffix(text, ","), count-position)
		}
		text += name + ","
	}
	return strings.TrimSuffix(text, ",") + "."
}

// holds reports whether a ticked group row still does what the person saw. The
// tracks are the ones whose own rows are ticked too.
func (r tidyGroupReader) holds(item TidyPlanItem, isFresh func(guid string) bool) bool {
	index := make(map[string]int, len(r.state.Tracks))
	for position, track := range r.state.Tracks {
		index[track.GUID] = position
	}
	at := tidyNoGroup
	if item.Target.TrackGUID != "" {
		position, exists := index[item.Target.TrackGUID]
		if !exists || r.state.Tracks[position].Name != *item.Target.SnapshotName {
			return false
		}
		at = position
	}
	if r.state.Project.Soloed || len(item.Payload.Tracks) == 0 || at == tidyNoGroup && len(item.Payload.Tracks) < 2 {
		return false
	}
	return !slices.ContainsFunc(item.Payload.Tracks, func(guid string) bool {
		position, exists := index[guid]
		return !exists || !isFresh(guid) || r.soundChange(position, at) != ""
	})
}
