package reaper

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	TidyRowTrack  = "track"
	TidyRowMarker = "marker"
	TidyRowGroup  = "group"
)

// ErrTidyProjectTooLarge means the project has more tracks and marker changes
// than one proposal lists.
var ErrTidyProjectTooLarge = errors.New("REAPER project has too many tracks for one tidy proposal")

// What the owner changed on a row. A color is the kind's, so it is on every row of
// that kind.
const (
	TidyFixedKind  = "kind"
	TidyFixedName  = "name"
	TidyFixedPlace = "place"
	TidyFixedColor = "color"
)

// TidyProposalRow is one line of a proposal: the groups on offer, then every
// track once, then each marker or region that changes. ItemID ties the row to
// its plan item and is empty when there is nothing to tick. Places count from 1,
// as REAPER numbers tracks, and NewPlace is the place with every row ticked but
// the groups. Joins marks a track that the group row of its kind takes along, and
// GroupOnly one that has nothing else to do. A group row has a Place and a
// TrackGUID when the group is there already, and is Ticked when the type of
// project asks for it: every other group row starts unticked. On a guess of the
// REAPER Assistant, NewPlace is the place with that guess ticked as well.
type TidyProposalRow struct {
	ItemID    string   `json:"item_id,omitempty"`
	Type      string   `json:"type"`
	TrackGUID string   `json:"track_guid,omitempty"`
	Label     string   `json:"label,omitempty"`
	Name      string   `json:"name"`
	NewName   string   `json:"new_name,omitempty"`
	Removed   bool     `json:"removed,omitempty"`
	Color     *TidyRGB `json:"color,omitempty"`
	NewColor  *TidyRGB `json:"new_color,omitempty"`
	Depth     int      `json:"depth,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	KindOrder int      `json:"kind_order,omitempty"`
	Place     int      `json:"place,omitempty"`
	NewPlace  int      `json:"new_place,omitempty"`
	Joins     bool     `json:"joins,omitempty"`
	GroupOnly bool     `json:"group_only,omitempty"`
	Ticked    bool     `json:"ticked,omitempty"`
	// Stays marks a track that is left out of its kind's group; Reason says why.
	Stays  bool   `json:"stays,omitempty"`
	Reason string `json:"reason"`
	// Fixed names what the owner changed. On a track with a fixed or a guessed kind, RuleWord is
	// the word that would place it so in every session, if there is one, and
	// RuleFrom the kind that would lose the word.
	Fixed    []string `json:"fixed,omitempty"`
	RuleWord string   `json:"rule_word,omitempty"`
	RuleFrom string   `json:"rule_from,omitempty"`
	// Assistant says that the REAPER Assistant was shown the track, and what came of
	// it. A row that is TidyAssistantGuess has the kind of the guess, starts unticked
	// and changes nothing until it is ticked.
	Assistant string `json:"assistant,omitempty"`
}

func (r TidyProposalRow) isGuess() bool { return r.Assistant == TidyAssistantGuess }

// startsTicked is the tick of a row that nobody has touched. A guess that the owner
// gave a name or a place of their own is one that they work with.
func (r TidyProposalRow) startsTicked() bool {
	return r.ItemID != "" && (!r.isGuess() || slices.Contains(r.Fixed, TidyFixedName) || slices.Contains(r.Fixed, TidyFixedPlace)) && (r.Type != TidyRowGroup || r.Ticked)
}

func (r TidyProposalRow) validFixed() bool {
	seen := make(map[string]bool)
	for _, what := range r.Fixed {
		switch what {
		case TidyFixedColor:
			if r.Kind == "" {
				return false
			}
		case TidyFixedKind, TidyFixedName, TidyFixedPlace:
			if r.Type != TidyRowTrack {
				return false
			}
		default:
			return false
		}
		if seen[what] {
			return false
		}
		seen[what] = true
	}
	return (r.RuleWord == "" || (seen[TidyFixedKind] || r.isGuess()) && !invalidTidyRuleText(r.RuleWord)) &&
		(r.RuleFrom == "" || r.RuleWord != "" && validTidyID(r.RuleFrom))
}

func (r TidyProposalRow) validate() error {
	valid := !invalidOptionalText(r.Name, maxTidyNameBytes) && !invalidOptionalText(r.NewName, maxTidyNameBytes) &&
		!invalidOptionalText(r.Label, maxTidyNameBytes) && !invalidRequiredText(r.Reason, maxTidyReasonBytes) &&
		validOptionalTidyRGB(r.Color) && validOptionalTidyRGB(r.NewColor) && (r.ItemID == "" || validTidyID(r.ItemID)) &&
		(!r.Ticked || r.Type == TidyRowGroup) && r.validFixed() &&
		(r.Assistant == "" || r.Type == TidyRowTrack && tidyAssistantWords[r.Assistant] != "") &&
		(!r.isGuess() || r.KindOrder > 0 && !slices.Contains(r.Fixed, TidyFixedKind))
	switch r.Type {
	case TidyRowTrack:
		valid = valid && validTidyTrackGUID(r.TrackGUID) && !r.Removed && r.Place > 0 && r.NewPlace > 0 &&
			r.KindOrder >= 0 && (r.KindOrder == 0) == (r.Kind == "") &&
			r.Depth >= -maxTidyFolderDepth && r.Depth <= maxTidyFolderDepth &&
			(!r.Joins || tidyKindCanGroup(r.Kind) && r.ItemID != "" && !r.Stays) && (!r.GroupOnly || r.Joins)
	case TidyRowGroup:
		valid = valid && r.ItemID != "" && !r.Removed && tidyKindCanGroup(r.Kind) && r.KindOrder > 0 && r.NewName == "" &&
			!r.Joins && !r.GroupOnly && r.NewPlace == 0 && r.Place >= 0 && r.Place <= maxTidyTracks &&
			(r.Place == 0) == (r.TrackGUID == "") && (r.TrackGUID == "" || validTidyTrackGUID(r.TrackGUID))
	case TidyRowMarker:
		valid = valid && r.ItemID != "" && r.TrackGUID == "" && r.Label != "" && r.Place == 0 && r.NewPlace == 0 && r.Kind == ""
	default:
		valid = false
	}
	if !valid {
		return errors.New("tidy proposal row is invalid")
	}
	return nil
}

// title is what a person calls the row.
func (r TidyProposalRow) title() string {
	switch {
	case r.Type != TidyRowTrack:
		return strings.TrimSpace(r.Label + " " + r.Name)
	case r.Name == "":
		return fmt.Sprintf("Track %d (no name)", r.Place)
	default:
		return r.Name
	}
}

// line is the row in one sentence, for the Markdown files kept beside the song.
// group says what became of the group that the track joins, or is empty.
func (r TidyProposalRow) line(group string) string {
	if r.Type == TidyRowMarker {
		if r.Removed {
			return fmt.Sprintf("%s %q → removed", r.Label, r.Name)
		}
		return fmt.Sprintf("%s %q → %q", r.Label, r.Name, r.NewName)
	}
	if r.Type == TidyRowGroup {
		return fmt.Sprintf("%s %q", r.Label, r.Name)
	}
	name := "(no name)"
	if r.Name != "" {
		name = fmt.Sprintf("%q", r.Name)
	}
	changes := []string{}
	if r.NewName != "" {
		changes = append(changes, fmt.Sprintf("name → %q", r.NewName))
	}
	if r.NewColor != nil {
		changes = append(changes, fmt.Sprintf("color %s → %s", tidyColorText(r.Color), tidyColorText(r.NewColor)))
	}
	if r.Place != r.NewPlace {
		changes = append(changes, fmt.Sprintf("place %d → %d", r.Place, r.NewPlace))
	}
	if group != "" {
		changes = append(changes, group)
	}
	if len(changes) == 0 {
		changes = append(changes, "no change")
	}
	return fmt.Sprintf("Track %d %s: %s", r.Place, name, strings.Join(changes, ", "))
}

// reasons is the reason with what became of the track at the assistant.
func (r TidyProposalRow) reasons() string {
	return strings.TrimSpace(r.Reason + " " + tidyAssistantWords[r.Assistant])
}

func tidyColorText(color *TidyRGB) string {
	if color == nil {
		return "none"
	}
	return fmt.Sprintf("rgb(%d, %d, %d)", color.Red, color.Green, color.Blue)
}

// tidyPlacement is what places one track: the order of its kind in the
// standard, from 1, and the evidence in words. Zero means nothing does.
type tidyPlacement struct {
	kindOrder int
	reason    string
}

const (
	tidyUnplacedReason = "No word places this track, so it is left alone."
	// A track without a kind can still have a name or a place of the owner's.
	tidyKindlessReason = "No word places this track, so it has no kind."
)

// placeTidyTracks places each track by its own name, then its audio files, then
// its instrument. A group is placed by its own name, or else by the kind that
// every track in it shares. The kind that the owner chose for a track, by its GUID,
// comes before all of them.
func placeTidyTracks(tracks []TidyInspectedTrack, roles []TidyTrackRoleConvention, chosen map[string]string) []tidyPlacement {
	placements := make([]tidyPlacement, len(tracks))
	depths := make([]int, len(tracks))
	for index, track := range tracks {
		depths[index] = track.FolderDepth
	}
	root, _ := tidyTrackTree(depths)
	var place func(node *tidyTrackNode)
	place = func(node *tidyTrackNode) {
		for _, child := range node.children {
			place(child)
		}
		if node.index < 0 {
			return
		}
		track := tracks[node.index]
		found := tidyPlacement{reason: tidyUnplacedReason}
		own := slices.IndexFunc(roles, func(role TidyTrackRoleConvention) bool { return role.Name == chosen[track.GUID] })
		if own >= 0 {
			found = tidyPlacement{own + 1, "you chose this kind"}
		} else if role, ok := tidyRoleNamed(track.Name, roles); ok {
			found = tidyPlacement{role + 1, "it has the name of the kind"}
		} else if role, word, ok := matchTidyRole(track.Name, roles); ok {
			found = tidyPlacement{role + 1, fmt.Sprintf("the name says %q", word)}
		} else if len(node.children) > 0 {
			if shared := sharedTidyKind(node, placements); shared > 0 {
				found = tidyPlacement{shared, "every track in the group is this kind"}
			}
		} else if role, file, word, ok := matchTidyFiles(track.Files, roles); ok {
			found = tidyPlacement{role + 1, fmt.Sprintf("the audio file %q says %q", file, word)}
		} else if role, word, ok := matchTidyInstrument(track.Instrument, roles); ok {
			found = tidyPlacement{role + 1, fmt.Sprintf("the instrument %q says %q", cleanTidyInstrument(track.Instrument), word)}
		}
		if found.kindOrder > 0 {
			found.reason = roles[found.kindOrder-1].Label + ": " + found.reason + "."
		}
		placements[node.index] = found
	}
	place(root)
	return placements
}

func sharedTidyKind(node *tidyTrackNode, placements []tidyPlacement) int {
	shared := placements[node.children[0].index].kindOrder
	for _, child := range node.children[1:] {
		if placements[child.index].kindOrder != shared {
			return 0
		}
	}
	return shared
}

// tidyRoleNamed finds the one kind that has exactly this name, such as the kind of
// a group that Tidy made: "Vocal throws" is not Vocals because of "vocal". A kind
// that has the whole name as a word is asked first, in matchTidyRole.
func tidyRoleNamed(name string, roles []TidyTrackRoleConvention) (int, bool) {
	name = normalizeTidyWords(name)
	found := -1
	for index, role := range roles {
		for _, keyword := range role.Keywords {
			if normalizeTidyWords(keyword) == name {
				return 0, false
			}
		}
		if normalizeTidyWords(role.Label) != name {
			continue
		}
		if found >= 0 {
			return 0, false
		}
		found = index
	}
	return found, name != "" && found >= 0
}

// matchTidyRole returns the one role whose words appear in value, and the word.
// A word gives way to a longer one that holds it ("lead vox" beats "vox"). After
// that a bus or effect word gives way to a single other role ("DRUM BUS" is drums),
// so that "snare verb" can still be made a word of the buses. Any other tie is no
// answer.
func matchTidyRole(value string, roles []TidyTrackRoleConvention) (int, string, bool) {
	words := normalizeTidyWords(value)
	text := " " + words + " | " + splitTidyDigits(words) + " "
	return pickTidyRole(roles, func(role TidyTrackRoleConvention) string {
		longest := ""
		for _, keyword := range role.Keywords {
			candidate := normalizeTidyWords(keyword)
			if candidate != "" && len(candidate) > len(normalizeTidyWords(longest)) && strings.Contains(text, " "+candidate+" ") {
				longest = keyword
			}
		}
		return longest
	}, func(word, other string) bool {
		words := normalizeTidyWords(word)
		return strings.Contains(" "+words+" | "+splitTidyDigits(words)+" ", " "+normalizeTidyWords(other)+" ")
	})
}

// pickTidyRole asks find for the word of each role, and holds whether a word has
// another one inside it.
func pickTidyRole(roles []TidyTrackRoleConvention, find func(TidyTrackRoleConvention) string, holds func(word, other string) bool) (int, string, bool) {
	var matches []int
	words := make(map[int]string)
	for index, role := range roles {
		if word := find(role); word != "" {
			matches = append(matches, index)
			words[index] = word
		}
	}
	for _, match := range matches {
		if !slices.ContainsFunc(matches, func(other int) bool { return other != match && !holds(words[match], words[other]) }) {
			return match, words[match], true
		}
	}
	if len(matches) == 2 {
		for position, match := range matches {
			if roles[match].Name == tidyKindBuses {
				other := matches[1-position]
				return other, words[other], true
			}
		}
	}
	return 0, "", false
}

// matchTidyFiles places a track by its audio files when every file that says
// anything says the same kind.
func matchTidyFiles(files []string, roles []TidyTrackRoleConvention) (int, string, string, bool) {
	found, foundFile, foundWord := -1, "", ""
	for _, file := range files {
		role, word, ok := matchTidyRole(strings.TrimSuffix(file, path.Ext(file)), roles)
		if !ok {
			continue
		}
		if found >= 0 && found != role {
			return 0, "", "", false
		}
		if found < 0 {
			found, foundFile, foundWord = role, file, word
		}
	}
	return found, foundFile, foundWord, found >= 0
}

// matchTidyInstrument is looser than a name: product names join words, so
// "ReaSynth" holds "synth". Short words would match by accident and are left
// out, and an instrument is never a bus or a reference.
func matchTidyInstrument(instrument string, roles []TidyTrackRoleConvention) (int, string, bool) {
	text := normalizeTidyWords(cleanTidyInstrument(instrument))
	return pickTidyRole(roles, func(role TidyTrackRoleConvention) string {
		if !tidyKindCanGroup(role.Name) {
			return ""
		}
		longest := ""
		for _, keyword := range role.Keywords {
			candidate := normalizeTidyWords(keyword)
			if len(candidate) >= 4 && len(candidate) > len(normalizeTidyWords(longest)) && strings.Contains(text, candidate) {
				longest = keyword
			}
		}
		return longest
	}, func(word, other string) bool {
		return strings.Contains(normalizeTidyWords(word), normalizeTidyWords(other))
	})
}

// splitTidyDigits separates digits from letters: "kick01" also reads "kick 01".
func splitTidyDigits(value string) string {
	var result strings.Builder
	var previous rune
	for _, r := range value {
		if unicode.IsDigit(r) && unicode.IsLetter(previous) || unicode.IsLetter(r) && unicode.IsDigit(previous) {
			result.WriteRune(' ')
		}
		result.WriteRune(r)
		previous = r
	}
	return result.String()
}

var (
	// A bare number has at most two digits: "07" is a track number, "808" a drum.
	tidyDefaultName = regexp.MustCompile(`(?i)^(?:(?:(?:(?:new|audio|midi|inst|instrument) )?track|audio|midi|inst|instrument|untitled|recording)[ _#-]*\d*|[ _#-]*\d{0,2})$`)
	// "3-Audio", as Live names its tracks.
	tidyNumberedDefaultName = regexp.MustCompile(`(?i)^\d+[ _-]+(?:audio|midi)$`)

	tidyFileNumberPrefix = regexp.MustCompile(`^\d{1,2}[-_. ]+`)
	// "12-string guitar": the number belongs to the name.
	tidyStringCount      = regexp.MustCompile(`(?i)^\d{1,2}[-_ ]string\b`)
	tidyFileStampSuffix  = regexp.MustCompile(`[-_ ]+\d{6}[-_]\d{4,6}(?:[-_ ]\d+)?$`)
	tidyFileRenderSuffix = regexp.MustCompile(`(?i)[-_ ]+(?:glued|render|rendered|consolidated|bounce|bounced)(?:[-_ ]*\d+)?$`)

	tidyInstrumentPrefix = regexp.MustCompile(`^(?:VST3?i?|AUi?|CLAPi?|LV2i?|DXi?|JS): *`)
	tidyInstrumentSuffix = regexp.MustCompile(`(?: *\([^()]*\))+$`)
)

// isDefaultTidyName reports a name that only a program gave: none, "Audio 3",
// "Track 12". The standard renames nothing else.
func isDefaultTidyName(name string) bool {
	trimmed := strings.TrimSpace(name)
	return tidyDefaultName.MatchString(trimmed) || tidyNumberedDefaultName.MatchString(trimmed)
}

func cleanTidyInstrument(instrument string) string {
	name := tidyInstrumentPrefix.ReplaceAllString(strings.TrimSpace(instrument), "")
	if short := tidyInstrumentSuffix.ReplaceAllString(name, ""); strings.TrimSpace(short) != "" {
		name = short
	}
	return strings.TrimSpace(name)
}

// proposeTidyName names a track after its first audio file that has a name of
// its own, or else its instrument. It returns "" when neither does.
func proposeTidyName(track TidyInspectedTrack) string {
	for _, file := range track.Files {
		if name := tidyNameFromFile(file); name != "" {
			return name
		}
	}
	if name := cleanTidyInstrument(track.Instrument); !isDefaultTidyName(name) {
		return name
	}
	return ""
}

func tidyNameFromFile(file string) string {
	name := strings.TrimSuffix(file, path.Ext(file))
	name = tidyFileRenderSuffix.ReplaceAllString(name, "")
	name = tidyFileStampSuffix.ReplaceAllString(name, "")
	if !tidyStringCount.MatchString(name) {
		name = tidyFileNumberPrefix.ReplaceAllString(name, "")
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || unicode.IsSpace(r) })
	name = strings.Join(words, " ")
	if isDefaultTidyName(name) || !strings.ContainsFunc(name, unicode.IsLetter) {
		return ""
	}
	for index, word := range words {
		// Capitals that are already there are the owner's: "DI" stays "DI".
		if word == strings.ToLower(word) {
			runes := []rune(word)
			runes[0] = unicode.ToUpper(runes[0])
			words[index] = string(runes)
		}
	}
	return strings.Join(words, " ")
}

// tidyTrackRows lists the groups on offer and then every track, with what the
// standard changes on it, and the plan items that would carry it out. leftAlone
// counts the tracks that stay out of a group because of the sound.
//
// The assistant's guesses come after all of that and only onto their own rows: every
// other row, and every group, is what it would be without them.
func tidyTrackRows(state TidyInspectedState, conventions TidyConventions, fixes TidyFixes, withGroups bool) (rows []TidyProposalRow, items []TidyPlanItem, leftAlone int) {
	tracks := state.Tracks
	placements := placeTidyTracks(tracks, conventions.Roles, fixes.kinds())
	guesses := fixes.guesses(tracks, placements, conventions.Roles)
	shifted := fixes.shifted()
	orderRows := make([]tidyOrderRow, len(tracks))
	for index, track := range tracks {
		_, isGuess := guesses[index]
		orderRows[index] = tidyOrderRow{Depth: track.FolderDepth, Kind: placements[index].kindOrder, Ticked: !isGuess}
	}
	reader, steps := newTidyGroupReader(state), fixes.steps(tracks)
	arrange := func() (moved []bool, places []int) {
		order, _ := tidyOrder(orderRows, nil)
		moved = tidyArrangement{before: reader.parents, after: reader.parents, order: order}.moved()
		// A track that only makes room for one that the owner moved has nothing to tick.
		order, _ = tidyOrder(orderRows, nil, steps...)
		places = make([]int, len(tracks))
		for place, index := range order {
			places[index] = place
		}
		return moved, places
	}
	moved, places := arrange()
	for index, kind := range guesses {
		// A guess says where its track goes when that guess is ticked as well.
		untouched := orderRows[index]
		orderRows[index].Kind, orderRows[index].Ticked = kind, true
		withGuess, placesWithGuess := arrange()
		moved[index], places[index] = withGuess[index], placesWithGuess[index]
		orderRows[index] = untouched
	}
	newNames := fixes.newNames(tracks, placements, guesses, conventions.NameStyle)

	var proposals []tidyGroupProposal
	var notes map[int]string
	if withGroups {
		proposals, notes, leftAlone = reader.propose(placements, conventions.Roles, conventions.NameStyle)
	}
	joins := make(map[int]bool)
	for _, proposal := range proposals {
		role := conventions.Roles[proposal.kind-1]
		row := TidyProposalRow{
			ItemID: "group-" + role.Name, Type: TidyRowGroup, Label: "Group", Kind: role.Name, KindOrder: proposal.kind,
			Ticked: conventions.TickedGroups[role.Name], Reason: reader.reason(proposal),
		}
		item := TidyPlanItem{ID: row.ItemID, Verb: TidyVerbGroupTracks, Reason: row.Reason}
		if proposal.at == tidyNoGroup {
			color := role.Color
			row.Label, row.Name, row.NewColor = "New group", styleTidyName(role.Label, conventions.NameStyle), &color
			item.Payload.NewName, item.Payload.Color = tidyStringPointer(row.Name), &color
		} else {
			group := tracks[proposal.at]
			row.Name, row.Color, row.TrackGUID, row.Place = group.Name, group.Color, group.GUID, proposal.at+1
			item.Target = TidyPlanTarget{TrackGUID: group.GUID, SnapshotName: tidyStringPointer(group.Name)}
		}
		for _, index := range proposal.members {
			joins[index] = true
			item.Payload.Tracks = append(item.Payload.Tracks, tracks[index].GUID)
		}
		row.Fixed = fixes.marks(row)
		rows, items = append(rows, row), append(items, item)
	}

	for index, kind := range guesses {
		reason := conventions.Roles[kind-1].Label + ": the REAPER Assistant guessed this kind."
		placements[index] = tidyPlacement{kind, reason}
		if withGroups {
			if notes[index] = reader.guessNote(index, kind, proposals, conventions); notes[index] == "" {
				continue
			}
			joins[index] = !strings.HasPrefix(notes[index], "Stays") && !strings.HasPrefix(notes[index], tidyLeftAloneWords)
		}
	}

	for index, track := range tracks {
		_, isGuess := guesses[index]
		row := TidyProposalRow{
			Type: TidyRowTrack, TrackGUID: track.GUID, Name: track.Name, Color: track.Color, Depth: track.FolderDepth,
			Place: index + 1, NewPlace: places[index] + 1, Joins: joins[index], Stays: notes[index] != "" && !joins[index],
			Reason: clipTidyReason(strings.TrimSpace(placements[index].reason + " " + notes[index])),
		}
		payload := TidyPlanPayload{Move: moved[index] || row.Joins || shifted[track.GUID]}
		if name := newNames[index]; name != "" && name != track.Name {
			row.NewName, payload.NewName = name, &name
		}
		if kind := placements[index].kindOrder; kind > 0 {
			role := conventions.Roles[kind-1]
			row.Kind, row.KindOrder = role.Name, kind
			if track.Color == nil || *track.Color != role.Color {
				color := role.Color
				row.NewColor, payload.Color = &color, &color
			}
		}
		row.Assistant = fixes.assistantMark(track.GUID, row.KindOrder > 0, isGuess)
		row.Fixed = fixes.marks(row)
		if row.KindOrder == 0 && len(row.Fixed) > 0 {
			row.Reason = tidyKindlessReason
		}
		row.GroupOnly = row.Joins && !moved[index] && !shifted[track.GUID] && payload.Color == nil && payload.NewName == nil
		if payload.Move || payload.Color != nil || payload.NewName != nil {
			row.ItemID = "track-" + strings.ToLower(strings.ReplaceAll(strings.Trim(track.GUID, "{}"), "-", ""))
			items = append(items, TidyPlanItem{
				ID: row.ItemID, Verb: TidyVerbTidyTrack, Reason: row.Reason, Payload: payload,
				Target: TidyPlanTarget{TrackGUID: track.GUID, SnapshotName: tidyStringPointer(track.Name)},
			})
		}
		rows = append(rows, row)
	}
	return rows, items, leftAlone
}

// newNames are the names that the tracks get, by index: the owner's as typed, and the
// ones that Tidy proposes for tracks that have a kind. A guess names only a track
// without a name of its own. It comes last, so that no other name depends on it.
func (f TidyFixes) newNames(tracks []TidyInspectedTrack, placements []tidyPlacement, guesses map[int]int, style string) []string {
	own := f.names()
	used := make(map[string]bool, len(tracks))
	for _, name := range own {
		used[strings.ToLower(name)] = true
	}
	for _, track := range tracks {
		used[strings.ToLower(track.Name)] = true
	}
	names := make([]string, len(tracks))
	for index, track := range tracks {
		switch {
		case own[track.GUID] != "":
			// It is taken as typed, also when it is the name the track has.
			names[index] = own[track.GUID]
		case placements[index].kindOrder == 0:
		case isDefaultTidyName(track.Name):
			names[index] = uniqueTidyName(styleTidyName(proposeTidyName(track), style), used)
		default:
			names[index] = styleTidyName(track.Name, style)
		}
	}
	for index, track := range tracks {
		if _, isGuess := guesses[index]; !isGuess || own[track.GUID] != "" || !isDefaultTidyName(track.Name) {
			continue
		}
		shown, _ := f.Assistant.track(track.GUID)
		name := shown.Name
		if name == "" {
			name = proposeTidyName(track)
		}
		names[index] = uniqueTidyName(styleTidyName(name, style), used)
	}
	return names
}

// clipTidyReason keeps long names from making a reason too long for the plan.
func clipTidyReason(reason string) string {
	const ending = "…"
	if len(reason) <= maxTidyReasonBytes {
		return reason
	}
	return strings.ToValidUTF8(reason[:maxTidyReasonBytes-len(ending)], "") + ending
}

// uniqueTidyName numbers a proposed name that another track already has. A name at the
// limit of bytes makes room for the number.
func uniqueTidyName(name string, used map[string]bool) string {
	if name == "" {
		return ""
	}
	fit := func(ending string) string {
		if len(name)+len(ending) <= maxTidyNameBytes {
			return name + ending
		}
		return strings.TrimSpace(strings.ToValidUTF8(name[:maxTidyNameBytes-len(ending)], "")) + ending
	}
	candidate := fit("")
	for number := 2; used[strings.ToLower(candidate)]; number++ {
		candidate = fit(fmt.Sprintf(" %d", number))
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// tidyOrderForRows works out the order for the rows that are ticked. It returns
// nil when nothing moves. A renamed track keeps its slot, also when it has nothing
// to tick, because its kind may be another now. The owner's moves count for the
// rows that are ticked.
func tidyOrderForRows(rows []TidyProposalRow, ticked, renamed map[string]bool, moves ...TidyMove) *TidyTrackOrder {
	shifted := TidyFixes{Moves: moves}.shifted()
	at := make(map[string]int, len(rows))
	order := &TidyTrackOrder{Movable: []string{}, Groups: []string{}}
	var groups []tidyOrderGroup
	var names []string
	isTicked := make(map[int]bool)
	for _, row := range rows {
		if row.Type == TidyRowGroup && ticked[row.ItemID] {
			// A group that is there has a place, from 1.
			groups = append(groups, tidyOrderGroup{Kind: row.KindOrder, At: row.Place - 1})
			names = append(names, row.ItemID)
			isTicked[row.KindOrder] = true
		}
	}
	var orderRows []tidyOrderRow
	for _, row := range rows {
		if row.Type != TidyRowTrack {
			continue
		}
		orderRow := tidyOrderRow{Depth: row.Depth, Kind: row.KindOrder, Joins: row.Joins}
		orderRow.Ticked = row.ItemID != "" && ticked[row.ItemID]
		// A guess that is not ticked is like a track that nothing places.
		orderRow.Idle = !renamed[row.TrackGUID] && !row.isGuess() && (row.ItemID == "" || row.GroupOnly && !isTicked[row.KindOrder])
		at[row.TrackGUID] = len(orderRows)
		if orderRow.Ticked && (orderRow.Kind > 0 || shifted[row.TrackGUID]) {
			order.Movable = append(order.Movable, row.TrackGUID)
		}
		orderRows = append(orderRows, orderRow)
		order.Current = append(order.Current, TidyOrderTrack{GUID: row.TrackGUID, FolderDepth: row.Depth})
	}
	for _, group := range groups {
		if group.At >= len(orderRows) {
			return nil
		}
	}
	places, made := tidyOrder(orderRows, groups, tidySteps(moves, at)...)
	for position, isMade := range made {
		if isMade {
			order.Groups = append(order.Groups, names[position])
		}
	}
	changed := len(order.Groups) > 0
	for place, index := range places {
		if index >= len(orderRows) {
			order.Proposed = append(order.Proposed, names[index-len(orderRows)])
			continue
		}
		order.Proposed = append(order.Proposed, order.Current[index].GUID)
		changed = changed || place != index
	}
	if !changed {
		return nil
	}
	return order
}
