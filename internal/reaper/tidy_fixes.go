package reaper

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxTidyMoves keeps the owner's moves inside one message to the panel. Moves of
// one track in a row count as one.
const maxTidyMoves = 128

// TidyFixes are what the owner changed on one proposal. They are kept with it and
// nowhere else: the survey's own code makes the proposal again with them in force,
// see GenerateFixedTidySurvey, so a row is never edited by hand.
type TidyFixes struct {
	Tracks []TidyTrackFix `json:"tracks,omitempty"`
	// Colors are the colors of whole kinds.
	Colors []TidyColorFix `json:"colors,omitempty"`
	// Moves are in the order they were made. Each starts from what the ones before
	// it left.
	Moves []TidyMove `json:"moves,omitempty"`
	// Assistant is what the REAPER Assistant was shown and guessed. It is no change
	// of the owner's, and it comes after everything else that places a track. What it
	// points to is never changed in place.
	Assistant *TidyAssistantLook `json:"assistant,omitempty"`
}

// TidyTrackFix is the kind, the name or both that the owner gave a track.
type TidyTrackFix struct {
	TrackGUID string `json:"track_guid"`
	Kind      string `json:"kind,omitempty"`
	Name      string `json:"name,omitempty"`
}

type TidyColorFix struct {
	Kind  string  `json:"kind"`
	Color TidyRGB `json:"color"`
}

// TidyMove takes a track By places down among the ones beside it, up when By is
// negative.
type TidyMove struct {
	TrackGUID string `json:"track_guid"`
	By        int    `json:"by"`
}

func (f TidyFixes) isEmpty() bool {
	return len(f.Tracks)+len(f.Colors)+len(f.Moves) == 0 && f.Assistant == nil
}

func (f TidyFixes) validate() error {
	invalid := errors.New("tidy fixes are invalid")
	if len(f.Tracks) > maxTidyTracks || len(f.Colors) > maxTidyKinds || len(f.Moves) > maxTidyMoves {
		return invalid
	}
	seen := make(map[string]bool)
	for _, fix := range f.Tracks {
		if seen[fix.TrackGUID] || !validTidyTrackGUID(fix.TrackGUID) || fix.Kind == "" && fix.Name == "" ||
			fix.Kind != "" && !validTidyID(fix.Kind) || fix.Name != "" && invalidTidyTrackName(fix.Name) {
			return invalid
		}
		seen[fix.TrackGUID] = true
	}
	for _, fix := range f.Colors {
		if seen[fix.Kind] || !validTidyID(fix.Kind) || !fix.Color.valid() {
			return invalid
		}
		seen[fix.Kind] = true
	}
	for _, move := range f.Moves {
		if !validTidyTrackGUID(move.TrackGUID) || move.By == 0 || move.By < -maxTidyTracks || move.By > maxTidyTracks {
			return invalid
		}
	}
	return f.Assistant.validate()
}

func invalidTidyTrackName(name string) bool {
	return !utf8.ValidString(name) || strings.TrimSpace(name) != name || invalidRequiredText(name, maxTidyNameBytes) ||
		strings.ContainsFunc(name, unicode.IsControl)
}

func (f TidyFixes) clone() TidyFixes {
	return TidyFixes{Tracks: slices.Clone(f.Tracks), Colors: slices.Clone(f.Colors), Moves: slices.Clone(f.Moves), Assistant: f.Assistant}
}

func (f TidyFixes) equal(other TidyFixes) bool {
	return slices.Equal(f.Tracks, other.Tracks) && slices.Equal(f.Colors, other.Colors) && slices.Equal(f.Moves, other.Moves) &&
		f.Assistant == other.Assistant
}

func (f TidyFixes) track(guid string) TidyTrackFix {
	for _, fix := range f.Tracks {
		if fix.TrackGUID == guid {
			return fix
		}
	}
	return TidyTrackFix{TrackGUID: guid}
}

func (f TidyFixes) color(kind string) (TidyRGB, bool) {
	for _, fix := range f.Colors {
		if fix.Kind == kind {
			return fix.Color, true
		}
	}
	return TidyRGB{}, false
}

// kinds and names answer by GUID.
func (f TidyFixes) kinds() map[string]string {
	kinds := make(map[string]string)
	for _, fix := range f.Tracks {
		if fix.Kind != "" {
			kinds[fix.TrackGUID] = fix.Kind
		}
	}
	return kinds
}

func (f TidyFixes) names() map[string]string {
	names := make(map[string]string)
	for _, fix := range f.Tracks {
		if fix.Name != "" {
			names[fix.TrackGUID] = fix.Name
		}
	}
	return names
}

func (f TidyFixes) shifted() map[string]bool {
	shifted := make(map[string]bool)
	for _, move := range f.Moves {
		shifted[move.TrackGUID] = true
	}
	return shifted
}

func (f TidyFixes) steps(tracks []TidyInspectedTrack) []tidyOrderMove {
	at := make(map[string]int, len(tracks))
	for index, track := range tracks {
		at[track.GUID] = index
	}
	return tidySteps(f.Moves, at)
}

func tidySteps(moves []TidyMove, at map[string]int) []tidyOrderMove {
	var steps []tidyOrderMove
	for _, move := range moves {
		if index, exists := at[move.TrackGUID]; exists {
			steps = append(steps, tidyOrderMove{At: index, By: move.By})
		}
	}
	return steps
}

func (f TidyFixes) colored(roles []TidyTrackRoleConvention) []TidyTrackRoleConvention {
	roles = slices.Clone(roles)
	for index := range roles {
		if color, fixed := f.color(roles[index].Name); fixed {
			roles[index].Color = color
		}
	}
	return roles
}

func (f TidyFixes) marks(row TidyProposalRow) []string {
	var marks []string
	if row.Type == TidyRowTrack {
		fix := f.track(row.TrackGUID)
		if fix.Kind != "" && fix.Kind == row.Kind {
			marks = append(marks, TidyFixedKind)
		}
		if fix.Name != "" {
			marks = append(marks, TidyFixedName)
		}
		if slices.ContainsFunc(f.Moves, func(move TidyMove) bool { return move.TrackGUID == row.TrackGUID }) {
			marks = append(marks, TidyFixedPlace)
		}
	}
	if _, fixed := f.color(row.Kind); fixed {
		marks = append(marks, TidyFixedColor)
	}
	return marks
}

func (f TidyFixes) withTrack(fix TidyTrackFix) TidyFixes {
	f = f.clone()
	index := slices.IndexFunc(f.Tracks, func(other TidyTrackFix) bool { return other.TrackGUID == fix.TrackGUID })
	isEmpty := fix.Kind == "" && fix.Name == ""
	switch {
	case index < 0 && !isEmpty:
		f.Tracks = append(f.Tracks, fix)
	case index >= 0 && isEmpty:
		f.Tracks = slices.Delete(f.Tracks, index, index+1)
	case index >= 0:
		f.Tracks[index] = fix
	}
	return f
}

func (f TidyFixes) withColor(kind string, color TidyRGB) TidyFixes {
	f = f.withoutColor(kind)
	f.Colors = append(f.Colors, TidyColorFix{Kind: kind, Color: color})
	return f
}

func (f TidyFixes) withoutColor(kind string) TidyFixes {
	f = f.clone()
	f.Colors = slices.DeleteFunc(f.Colors, func(fix TidyColorFix) bool { return fix.Kind == kind })
	return f
}

// withMove adds one step. Steps of one track in a row become one, and a track that
// comes back in one row of steps leaves nothing.
func (f TidyFixes) withMove(guid string, by int) TidyFixes {
	f = f.clone()
	if last := len(f.Moves) - 1; last >= 0 && f.Moves[last].TrackGUID == guid {
		if f.Moves[last].By += by; f.Moves[last].By == 0 {
			f.Moves = f.Moves[:last]
		}
		return f
	}
	f.Moves = append(f.Moves, TidyMove{TrackGUID: guid, By: by})
	return f
}

func (f TidyFixes) withoutMoves(guid string) TidyFixes {
	f = f.clone()
	f.Moves = slices.DeleteFunc(f.Moves, func(move TidyMove) bool { return move.TrackGUID == guid })
	return f
}

// tidyFixCheck answers what a fix does in one song, so that a fix that puts a row
// back where Tidy had it is not kept as one.
type tidyFixCheck struct {
	state       TidyInspectedState
	conventions TidyConventions
}

func (c tidyFixCheck) index(guid string) int {
	return slices.IndexFunc(c.state.Tracks, func(track TidyInspectedTrack) bool { return track.GUID == guid })
}

func (c tidyFixCheck) rows(fixes TidyFixes) []TidyProposalRow {
	rows, _, _ := tidyTrackRows(c.state, c.conventions, fixes, true)
	return rows
}

func (c tidyFixCheck) kindOf(guid string, fixes TidyFixes) string {
	return c.kindAt(c.index(guid), c.conventions.Roles, fixes.kinds())
}

func (c tidyFixCheck) kindAt(index int, roles []TidyTrackRoleConvention, chosen map[string]string) string {
	if index < 0 {
		return ""
	}
	if order := placeTidyTracks(c.state.Tracks, roles, chosen)[index].kindOrder; order > 0 {
		return roles[order-1].Name
	}
	return ""
}

// ownKind is the kind that a track gets by its own name, files and instrument, as it
// would in another song.
func (c tidyFixCheck) ownKind(index int, roles []TidyTrackRoleConvention) string {
	track := c.state.Tracks[index]
	track.FolderDepth = 0
	if order := placeTidyTracks([]TidyInspectedTrack{track}, roles, nil)[0].kindOrder; order > 0 {
		return roles[order-1].Name
	}
	return ""
}

func nameAfterTidy(row TidyProposalRow) string {
	if row.NewName != "" {
		return row.NewName
	}
	return row.Name
}

// orders are the tracks as they would be with every row ticked, without the groups
// and with them.
func (c tidyFixCheck) orders(fixes TidyFixes) [2][]string {
	rows := c.rows(fixes)
	ticked := make(map[string]bool)
	var orders [2][]string
	for position, isGroup := range []bool{false, true} {
		var current []string
		for _, row := range rows {
			if row.Type == TidyRowTrack {
				current = append(current, row.TrackGUID)
			}
			if row.ItemID != "" && (row.Type == TidyRowGroup) == isGroup {
				ticked[row.ItemID] = true
			}
		}
		orders[position] = current
		if order := tidyOrderForRows(rows, ticked, nil, fixes.Moves...); order != nil {
			orders[position] = order.Proposed
		}
	}
	return orders
}

func (c tidyFixCheck) sameOrder(fixes, other TidyFixes) bool {
	first, second := c.orders(fixes), c.orders(other)
	return slices.Equal(first[0], second[0]) && slices.Equal(first[1], second[1])
}

// settleTrack leaves out what the fixes of one track do not change.
func (c tidyFixCheck) settleTrack(fixes TidyFixes, guid string) TidyFixes {
	fix := fixes.track(guid)
	if fix.Kind != "" {
		without := fixes.withTrack(TidyTrackFix{TrackGUID: guid, Name: fix.Name})
		if c.kindOf(guid, without) == fix.Kind {
			fixes, fix.Kind = without, ""
		}
	}
	if fix.Name != "" {
		without := fixes.withTrack(TidyTrackFix{TrackGUID: guid, Kind: fix.Kind})
		for _, row := range c.rows(without) {
			if row.TrackGUID == guid && row.Type == TidyRowTrack && nameAfterTidy(row) == fix.Name {
				fixes = without
			}
		}
	}
	return fixes
}

// move takes a track one step from where the owner sees it, with the rows that they
// ticked. Fewer ticks or another group can stop an earlier move short, so as many
// steps are added as the one they see needs. It reports false at the end of the
// tracks beside it.
func (c tidyFixCheck) move(fixes TidyFixes, guid string, by int, ticked map[string]bool) (TidyFixes, bool) {
	stepped := fixes.clone()
	stepped.Moves = append(stepped.Moves, TidyMove{TrackGUID: guid, By: by})
	rows := c.rows(stepped)
	ticked = maps.Clone(ticked)
	for _, row := range rows {
		if row.Type == TidyRowTrack && row.TrackGUID == guid {
			ticked[row.ItemID] = true
		}
	}
	shown := func(fixes TidyFixes) []string {
		if order := tidyOrderForRows(rows, ticked, nil, fixes.Moves...); order != nil {
			return order.Proposed
		}
		return nil
	}
	wanted := shown(stepped)
	if slices.Equal(wanted, shown(fixes)) {
		return fixes, false
	}
	steps := 1
	for _, move := range fixes.Moves {
		if move.TrackGUID == guid {
			steps += max(move.By, -move.By)
		}
	}
	moved := fixes
	for range steps {
		if moved = moved.withMove(guid, by); slices.Equal(shown(moved), wanted) {
			stepped = moved
			break
		}
	}
	if without := stepped.withoutMoves(guid); slices.Equal(shown(without), wanted) && c.sameOrder(without, stepped) {
		return without, true
	}
	return stepped, true
}

// settleRules leaves out what new rules do by themselves, and what they no longer
// have. A group keeps a kind of the owner's that only the tracks in it would give it.
func (c tidyFixCheck) settleRules(fixes TidyFixes) TidyFixes {
	settled := fixes.clone()
	for _, fix := range fixes.Colors {
		role := slices.IndexFunc(c.conventions.Roles, func(role TidyTrackRoleConvention) bool { return role.Name == fix.Kind })
		if role < 0 || c.conventions.Roles[role].Color == fix.Color {
			settled = settled.withoutColor(fix.Kind)
		}
	}
	for _, fix := range fixes.Tracks {
		if fix.Kind == "" {
			continue
		}
		index := c.index(fix.TrackGUID)
		isGone := !slices.ContainsFunc(c.conventions.Roles, func(role TidyTrackRoleConvention) bool { return role.Name == fix.Kind })
		without := settled.withTrack(TidyTrackFix{TrackGUID: fix.TrackGUID, Name: fix.Name})
		if isGone || index < 0 || c.ownKind(index, c.conventions.Roles) == fix.Kind && c.kindOf(fix.TrackGUID, without) == fix.Kind {
			settled = without
		}
	}
	return settled
}

// tidyRolesWithWord gives a word to one kind and takes it from the kind that has it.
// from names that kind.
func tidyRolesWithWord(roles []TidyTrackRoleConvention, kind, word string) (with []TidyTrackRoleConvention, from string) {
	with = slices.Clone(roles)
	for index, role := range with {
		switch {
		case role.Name == kind && !containsTidyWord(role.Keywords, word):
			with[index].Keywords = append(slices.Clone(role.Keywords), word)
		case role.Name != kind && containsTidyWord(role.Keywords, word):
			with[index].Keywords, from = tidyWordsWithout(role.Keywords, []string{word}), role.Name
		}
	}
	return with, from
}

// wordPlaces proves a word: with it, the track gets the kind without the owner's fix,
// here among its neighbours and by itself in any other song.
func (c tidyFixCheck) wordPlaces(index int, kind, word string, fixes TidyFixes) bool {
	roles, _ := tidyRolesWithWord(c.conventions.Roles, kind, word)
	if c.ownKind(index, roles) != kind {
		return false
	}
	if c.state.Tracks[index].FolderDepth <= 0 {
		// Only a group depends on the tracks around it.
		return true
	}
	chosen := fixes.kinds()
	delete(chosen, c.state.Tracks[index].GUID)
	return c.kindAt(index, roles, chosen) == kind
}

// wordPlacesNamed is wordPlaces in another song, for a track that has a new name.
func (c tidyFixCheck) wordPlacesNamed(index int, name, kind, word string) bool {
	track := c.state.Tracks[index]
	track.Name = name
	roles, _ := tidyRolesWithWord(c.conventions.Roles, kind, word)
	return tidyFixCheck{state: TidyInspectedState{Tracks: []TidyInspectedTrack{track}}}.ownKind(0, roles) == kind
}

// proposeWord finds a word that would place the track as the owner did: as much as
// fits of its name, its audio file or its instrument, the one that places it now
// first. isTaken names a word that is a rule of the owner's for another kind. A word
// that another kind of the standard would lose comes last.
func (c tidyFixCheck) proposeWord(guid, kind string, fixes TidyFixes, isTaken func(word string) bool) (word, from string) {
	index := c.index(guid)
	if index < 0 {
		return "", ""
	}
	fallback, fallbackFrom := "", ""
	for _, source := range c.wordSources(c.state.Tracks[index]) {
		for _, candidate := range tidyWordCandidates(source) {
			_, loser := tidyRolesWithWord(c.conventions.Roles, kind, candidate)
			if isTaken(candidate) || loser != "" && fallback != "" || !c.wordPlaces(index, kind, candidate, fixes) {
				continue
			}
			if loser == "" {
				return candidate, ""
			}
			fallback, fallbackFrom = candidate, loser
		}
	}
	return fallback, fallbackFrom
}

func (c tidyFixCheck) wordSources(track TidyInspectedTrack) []string {
	name := track.Name
	if isDefaultTidyName(name) {
		name = ""
	}
	var files []string
	for _, file := range track.Files {
		if text := tidyNameFromFile(file); text != "" {
			files = append(files, text)
		}
	}
	instrument := cleanTidyInstrument(track.Instrument)
	roles := c.conventions.Roles
	_, _, byName := matchTidyRole(track.Name, roles)
	_, isLabel := tidyRoleNamed(track.Name, roles)
	_, _, _, byFile := matchTidyFiles(track.Files, roles)
	_, _, byInstrument := matchTidyInstrument(track.Instrument, roles)
	switch {
	case byName || isLabel:
		return append(append([]string{name}, files...), instrument)
	case byFile:
		return append(files, name, instrument)
	case byInstrument:
		return append([]string{instrument, name}, files...)
	default:
		return append(append([]string{name}, files...), instrument)
	}
}

// tidyWordCandidates are the whole text without a take number, the whole text, and
// then ever shorter runs of its words. A name of more than maxTidyCandidateWords words
// is looked at from the front.
func tidyWordCandidates(text string) []string {
	const maxTidyCandidateWords = 12
	words := strings.Fields(text)
	words = words[:min(len(words), maxTidyCandidateWords)]
	var candidates []string
	add := func(words []string) {
		word := strings.Join(words, " ")
		if !invalidTidyRuleText(word) && normalizeTidyWords(word) != "" && !isDefaultTidyName(word) && !slices.Contains(candidates, word) {
			candidates = append(candidates, word)
		}
	}
	if last := len(words) - 1; last > 0 && len(words[last]) <= 2 && strings.Trim(words[last], "0123456789") == "" {
		add(words[:last])
	}
	for count := len(words); count > 0; count-- {
		for first := 0; first+count <= len(words); first++ {
			add(words[first : first+count])
		}
	}
	return candidates
}
