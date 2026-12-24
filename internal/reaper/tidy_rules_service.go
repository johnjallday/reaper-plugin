package reaper

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"
)

// The outcomes of the page's operations. A refusal is an outcome with a summary,
// because Ori hides the text of an error.
const (
	TidyRulesSaved            = "saved"
	TidyRulesChangedElsewhere = "changed_elsewhere"
	TidyRulesUnreadable       = "unreadable"
	TidyRulesInvalid          = "invalid"
	TidyRulesNotWritten       = "not_written"
	TidyTypeChosen            = "chosen"
	TidyTypeUnknown           = "unknown_type"

	tidyRulesUnreadableRefusal = "Nothing was saved: the rules file could not be read, and it was left as it is."
	tidyRulesChangedRefusal    = "Nothing was saved: the rules were changed in another window since you opened this page."

	tidyRulesUnreadableNote = "The session rules could not be read, so this follows the standard. The rules file was left as it is."
	tidyTypesUnreadableNote = "The types of your projects could not be read, so this follows the rules for every session, with the standard's order and names."
	tidyNoTypeNote          = "No type of project is chosen, so this follows the rules for every session, with the standard's order and names."

	maxTidyPreviewRows  = 200
	maxTidyPreviewBytes = 36 << 10
)

// tidyRulesInForce is the one answer to which rules a project follows. The
// survey, the apply, the proposal's own state and the page all take it from
// tidyRulesFor.
type tidyRulesInForce struct {
	tidyLoadedRules
	standard TidyRuleSet
	// typeRule is the type chosen for the project file, or nil. needsType means
	// that Tidy should ask.
	typeRule  *TidyTypeRule
	needsType bool
	// note says on the proposal what the rules could not follow.
	note        string
	conventions TidyConventions
	// id changes whenever a proposal made from these rules would no longer be the
	// one that Tidy makes now.
	id string
}

// tidyStudioRules are the rules for every session, on their own: no project file,
// no type of project, and nothing of REAPER.
func tidyStudioRules(host HostContext) (tidyRulesInForce, error) {
	embedded, err := embeddedTidyConventions()
	if err != nil {
		return tidyRulesInForce{}, err
	}
	rules := tidyRulesInForce{standard: standardTidyRules(embedded)}
	rules.tidyLoadedRules = newTidyDataStore(host).loadRules(rules.standard)
	return rules, nil
}

func tidyRulesFor(host HostContext) (tidyRulesInForce, error) {
	rules, err := tidyStudioRules(host)
	if err != nil {
		return tidyRulesInForce{}, err
	}
	return rules.forProject(host)
}

// with answers what would be in force once wanted is saved.
func (r tidyRulesInForce) with(wanted TidyRuleSet, host HostContext) (tidyRulesInForce, error) {
	rules := tidyRulesInForce{standard: r.standard, tidyLoadedRules: r.tidyLoadedRules}
	rules.Rules = tidyRulesFileFrom(wanted.cleaned(), r.standard).resolve(r.standard)
	return rules.forProject(host)
}

func (rules tidyRulesInForce) forProject(host HostContext) (tidyRulesInForce, error) {
	embedded, err := embeddedTidyConventions()
	if err != nil {
		return tidyRulesInForce{}, err
	}
	project, err := tidyProjectKey(host)
	if err != nil {
		return tidyRulesInForce{}, err
	}
	chosen, typesErr := newTidyDataStore(host).projectType(project)
	rules.typeRule = rules.Rules.typeRule(chosen)
	typeID := ""
	switch {
	case rules.typeRule != nil:
		typeID = rules.typeRule.ID
	case typesErr != nil:
		rules.note = tidyTypesUnreadableNote
	case !rules.Unreadable && len(rules.Rules.Types) > 0:
		rules.needsType, rules.note = true, tidyNoTypeNote
	}
	if rules.Unreadable {
		// A type the owner added is only unknown here, so nothing is asked.
		rules.note = tidyRulesUnreadableNote
	}
	rules.conventions = rules.Rules.conventionsFor(typeID, embedded)
	data, err := json.Marshal(struct {
		TypeID      string
		Conventions TidyConventions
	}{typeID, rules.conventions})
	if err != nil {
		return tidyRulesInForce{}, errors.New("tidy session rules are invalid")
	}
	sum := sha256.Sum256(data)
	rules.id = hex.EncodeToString(sum[:16])
	return rules, nil
}

type TidyTypeName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (r tidyRulesInForce) projectType() *TidyTypeName {
	if r.typeRule == nil {
		return nil
	}
	return &TidyTypeName{ID: r.typeRule.ID, Name: r.typeRule.Name}
}

// TidyRulesView is what the page opens with. NoGroup names the kinds that never
// offer a group.
type TidyRulesView struct {
	Unreadable  bool          `json:"unreadable"`
	File        string        `json:"file"`
	Revision    string        `json:"revision"`
	Rules       TidyRuleSet   `json:"rules"`
	Standard    TidyRuleSet   `json:"standard"`
	NoGroup     []string      `json:"no_group"`
	ProjectType *TidyTypeName `json:"project_type,omitempty"`
}

type TidyRulesSaveInput struct {
	Revision string      `json:"revision"`
	Rules    TidyRuleSet `json:"rules"`
}

type TidyRulesSaveResult struct {
	Outcome  string       `json:"outcome"`
	Summary  string       `json:"summary"`
	Revision string       `json:"revision,omitempty"`
	Rules    *TidyRuleSet `json:"rules,omitempty"`
}

type TidyTypeChooseInput struct {
	TypeID string `json:"type_id"`
}

// The page opens from a song and from the REAPER Studio. Both read and save the
// same file through the same code: the Studio's operations only leave out the
// project file, so that a song whose file is gone still refuses as it did.
func (s *Service) ReadTidyRules(host HostContext) (TidyRulesView, error) {
	return s.readRules(host, tidyRulesFor)
}

func (s *Service) ReadStudioRules(host HostContext) (TidyRulesView, error) {
	return s.readRules(host, tidyStudioRules)
}

func (s *Service) readRules(host HostContext, inForce func(HostContext) (tidyRulesInForce, error)) (TidyRulesView, error) {
	rules, err := inForce(host)
	if s == nil || err != nil {
		return TidyRulesView{}, errors.New("tidy session rules are unavailable")
	}
	return TidyRulesView{
		Unreadable: rules.Unreadable, File: filepath.Join(newTidyDataStore(host).root, tidyRulesFileName), Revision: rules.Revision,
		Rules: rules.Rules, Standard: rules.standard, NoGroup: []string{tidyKindBuses, tidyKindReference}, ProjectType: rules.projectType(),
	}, nil
}

// SaveTidyRules writes the rules for the whole studio, if they are still the ones
// that the page opened with. One process serves every pop-up, so the lock closes
// the gap between looking and writing.
func (s *Service) SaveTidyRules(host HostContext, input TidyRulesSaveInput) (TidyRulesSaveResult, error) {
	return s.saveRules(host, input, tidyRulesFor)
}

func (s *Service) SaveStudioRules(host HostContext, input TidyRulesSaveInput) (TidyRulesSaveResult, error) {
	return s.saveRules(host, input, tidyStudioRules)
}

func (s *Service) saveRules(host HostContext, input TidyRulesSaveInput, inForce func(HostContext) (tidyRulesInForce, error)) (TidyRulesSaveResult, error) {
	if s == nil {
		return TidyRulesSaveResult{}, errors.New("tidy session rules are unavailable")
	}
	s.tidyDataMu.Lock()
	defer s.tidyDataMu.Unlock()
	rules, err := inForce(host)
	if err != nil {
		return TidyRulesSaveResult{}, errors.New("tidy session rules are unavailable")
	}
	return newTidyDataStore(host).saveChecked(rules, input.Revision, input.Rules), nil
}

// saveChecked is the one check that every save goes through, from the page and from
// a proposal. The caller holds tidyDataMu since it read rules.
func (s tidyDataStore) saveChecked(rules tidyRulesInForce, revision string, wanted TidyRuleSet) TidyRulesSaveResult {
	wanted = wanted.cleaned()
	if err := wanted.checkShape(rules.standard); err != nil {
		return TidyRulesSaveResult{Outcome: TidyRulesInvalid, Summary: "Nothing was saved: these are more rules than Tidy keeps, or they are not rules."}
	}
	switch problem := wanted.problem(); {
	case rules.Unreadable:
		return TidyRulesSaveResult{Outcome: TidyRulesUnreadable, Summary: tidyRulesUnreadableRefusal}
	case revision != rules.Revision:
		return TidyRulesSaveResult{Outcome: TidyRulesChangedElsewhere, Summary: tidyRulesChangedRefusal}
	case problem != "":
		return TidyRulesSaveResult{Outcome: TidyRulesInvalid, Summary: "Nothing was saved. " + problem}
	}
	saved, err := s.saveRules(wanted, rules.standard)
	if err != nil {
		return TidyRulesSaveResult{Outcome: TidyRulesNotWritten, Summary: "Nothing was saved: the rules file could not be written."}
	}
	return TidyRulesSaveResult{
		Outcome: TidyRulesSaved, Summary: "Rules saved. Tidy follows them in every session from its next survey on.",
		Revision: saved.Revision, Rules: &saved.Rules,
	}
}

// ChooseTidyType keeps the type of the project file. It needs one of the types
// that are there now.
func (s *Service) ChooseTidyType(host HostContext, input TidyTypeChooseInput) (OperationResult, error) {
	if s == nil {
		return OperationResult{}, errors.New("tidy project type is unavailable")
	}
	s.tidyDataMu.Lock()
	defer s.tidyDataMu.Unlock()
	rules, err := tidyRulesFor(host)
	if err != nil {
		return OperationResult{}, errors.New("tidy project type is unavailable")
	}
	chosen := rules.Rules.typeRule(input.TypeID)
	if rules.Unreadable || chosen == nil {
		return OperationResult{Outcome: TidyTypeUnknown, Summary: "Nothing was changed: that type of project is no longer there."}, nil
	}
	project, err := tidyProjectKey(host)
	if err != nil {
		return OperationResult{}, errors.New("tidy project type is unavailable")
	}
	if err := newTidyDataStore(host).chooseProjectType(project, chosen.ID, time.Now()); err != nil {
		return OperationResult{Outcome: TidyRulesNotWritten, Summary: "Nothing was changed: the type of this project could not be kept."}, nil
	}
	return OperationResult{Outcome: TidyTypeChosen, Summary: "This project is of the type " + chosen.Name + "."}, nil
}

type TidyRulesPreviewInput struct {
	Rules  TidyRuleSet `json:"rules"`
	TypeID string      `json:"type_id,omitempty"`
}

// TidyRulesPreview is how a session would look under rules that are not saved.
type TidyRulesPreview struct {
	// Sample means that these are not a song's own tracks: no survey has read the
	// song yet, or the page is the Studio's.
	Sample    bool               `json:"sample"`
	TooLarge  bool               `json:"too_large"`
	Total     int                `json:"total"`
	NotListed int                `json:"not_listed"`
	Tracks    []TidyPreviewTrack `json:"tracks"`
}

type TidyPreviewTrack struct {
	Name  string   `json:"name"`
	Was   string   `json:"was,omitempty"`
	Color *TidyRGB `json:"color,omitempty"`
	Kind  string   `json:"kind,omitempty"`
	Level int      `json:"level"`
	// New is a group that a ticked group row would make.
	New bool `json:"new,omitempty"`
}

// PreviewTidyRules runs the survey's own code over the tracks that the last
// survey read, so that the page cannot promise what a proposal would not do.
func (s *Service) PreviewTidyRules(host HostContext, input TidyRulesPreviewInput) (TidyRulesPreview, error) {
	store, err := tidyStoreForHost(host)
	if s == nil || err != nil {
		return TidyRulesPreview{}, errors.New("tidy preview is unavailable")
	}
	if state, found := store.ReadTracks(); found {
		return previewTidyState(state, false, input)
	}
	return previewTidyState(sampleTidyState(), true, input)
}

// PreviewStudioRules shows the sample session: a Studio has no song of its own.
func (s *Service) PreviewStudioRules(input TidyRulesPreviewInput) (TidyRulesPreview, error) {
	if s == nil {
		return TidyRulesPreview{}, errors.New("tidy preview is unavailable")
	}
	return previewTidyState(sampleTidyState(), true, input)
}

func previewTidyState(state TidyInspectedState, sample bool, input TidyRulesPreviewInput) (TidyRulesPreview, error) {
	embedded, err := embeddedTidyConventions()
	if err != nil {
		return TidyRulesPreview{}, errors.New("tidy preview is unavailable")
	}
	rules := input.Rules.cleaned()
	if rules.checkShape(standardTidyRules(embedded)) != nil {
		return TidyRulesPreview{}, errors.New("tidy session rules are invalid")
	}
	preview := TidyRulesPreview{Sample: sample, Tracks: []TidyPreviewTrack{}}
	state.Markers = nil
	conventions := rules.conventionsFor(input.TypeID, embedded)
	proposal, err := GenerateTidySurvey(state, conventions, "preview", "")
	if errors.Is(err, ErrTidyProjectTooLarge) {
		preview.TooLarge = true
		return preview, nil
	}
	if err != nil {
		return TidyRulesPreview{}, errors.New("tidy preview is unavailable")
	}
	tracks := proposal.tracksAfter(state, conventions.Roles)
	preview.Total = len(tracks)
	size := 0
	for _, track := range tracks {
		size += tidyEncodedSize(track)
		if len(preview.Tracks) == maxTidyPreviewRows || size > maxTidyPreviewBytes {
			break
		}
		preview.Tracks = append(preview.Tracks, track)
	}
	preview.NotListed = preview.Total - len(preview.Tracks)
	return preview, nil
}

// tracksAfter lists the tracks as they are once every row that arrives ticked is
// applied. It places them itself, because a project that is already tidy has no
// rows.
func (p TidySurveyProposal) tracksAfter(state TidyInspectedState, roles []TidyTrackRoleConvention) []TidyPreviewTrack {
	placements := placeTidyTracks(state.Tracks, roles, nil)
	rows, groups := make(map[string]TidyProposalRow), make(map[string]TidyProposalRow)
	for _, row := range p.Rows {
		if row.Type == TidyRowTrack {
			rows[row.TrackGUID] = row
		} else if row.Type == TidyRowGroup {
			groups[row.ItemID] = row
		}
	}
	arrangement := tidyArrangement{after: newTidyGroupReader(state).parents}
	names := make([]string, len(state.Tracks))
	for index, track := range state.Tracks {
		names[index] = track.GUID
		arrangement.order = append(arrangement.order, index)
	}
	if p.Plan != nil && p.Plan.TrackOrder != nil {
		if arranged, err := p.Plan.TrackOrder.arrangement(p.Plan.Items); err == nil {
			arrangement, names = arranged, p.Plan.TrackOrder.Proposed
		}
	}
	tracks := make([]TidyPreviewTrack, 0, len(names))
	for place, index := range arrangement.order {
		track := TidyPreviewTrack{}
		if group, isNew := groups[names[place]]; isNew {
			track = TidyPreviewTrack{Name: group.Name, Color: group.NewColor, Kind: p.KindNames[group.Kind], New: true}
		} else {
			live := state.Tracks[index]
			row := rows[live.GUID]
			track = TidyPreviewTrack{Name: live.Name, Color: live.Color}
			if placed := placements[index].kindOrder; placed > 0 {
				track.Kind = roles[placed-1].Label
			}
			if row.NewColor != nil {
				track.Color = row.NewColor
			}
			if row.NewName != "" {
				track.Name, track.Was = row.NewName, live.Name
				if live.Name == "" {
					track.Was = "(no name)"
				}
			}
		}
		for group := arrangement.after[index]; group != tidyNoGroup; group = arrangement.after[group] {
			track.Level++
		}
		tracks = append(tracks, track)
	}
	return tracks
}

// sampleTidyState is the session that the page shows before a survey has read the
// song: names as they pile up while recording.
func sampleTidyState() TidyInspectedState {
	state := TidyInspectedState{
		SchemaVersion: TidySchemaVersion, Project: TidyInspectedProject{Name: "Sample session", MasterChannels: 2},
		Tracks: []TidyInspectedTrack{
			{Name: "Audio 3", Files: []string{"kick_in.wav"}}, {Name: "lead vox comp"}, {Name: "sub long"}, {Instrument: "VSTi: ReaSynth (Cockos)"},
			{Name: "snare top"}, {Name: "piano take"}, {Name: "bgv stack"}, {Name: "Audio 14"}, {Name: "clap 2"}, {Name: "bass DI"},
			{Name: "gtr L"}, {Name: "gtr R"}, {Name: "reverb plate"}, {Name: "rough mix"},
		},
	}
	for index := range state.Tracks {
		track := &state.Tracks[index]
		track.Index, track.GUID = index, "{"+hex.EncodeToString([]byte{0, 0, 0, byte(index + 1)})+"-0000-4000-8000-000000000000}"
		track.Channels, track.SendChannels = 2, 2
	}
	return state
}
