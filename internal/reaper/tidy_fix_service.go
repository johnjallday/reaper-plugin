package reaper

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// What a fix can change.
const (
	TidyFixKind         = "kind"
	TidyFixName         = "name"
	TidyFixMove         = "move"
	TidyFixColor        = "color"
	TidyFixPutBack      = "put_back"
	TidyFixPutBackColor = "put_back_color"
)

// The outcomes of a fix. A refusal is an outcome with a summary, because Ori hides
// the text of an error. A save of a rule has those of the rules page as well.
const (
	TidyFixed          = "fixed"
	TidyFixUnchanged   = "unchanged"
	TidyFixInvalid     = "invalid"
	TidyFixChanged     = "changed"
	TidyFixClosed      = "closed"
	TidyFixOutdated    = "outdated"
	TidyFixNeedsSurvey = "needs_survey"
	TidyFixBusy        = "busy"
	TidyFixNotWritten  = "not_written"
)

// anyTidyRevision opens the proposal as it is now.
const anyTidyRevision = -1

const tidyTooManyToFix = "this project has more tracks than one proposal can hold."

// TidyFixInput is one change of the owner's. Place names the track as the survey read
// it, from 1. Kind is the kind to give the track, or the one whose color changes.
type TidyFixInput struct {
	ProposalID string `json:"proposal_id"`
	Revision   int    `json:"revision"`
	Fix        string `json:"fix"`
	Place      int    `json:"place,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Name       string `json:"name,omitempty"`
	By         int    `json:"by,omitempty"`
	// SelectedRows and SelectedCount name the ticked rows, as for an apply. A move is
	// a step from what they show.
	SelectedRows  string   `json:"selected_rows,omitempty"`
	SelectedCount int      `json:"selected_count,omitempty"`
	Color         *TidyRGB `json:"color,omitempty"`
}

// TidyRuleFromFixInput saves the kind of the track at Place as a rule for Word, or
// without a Place the color of Kind.
type TidyRuleFromFixInput struct {
	ProposalID string `json:"proposal_id"`
	Revision   int    `json:"revision"`
	Place      int    `json:"place,omitempty"`
	Word       string `json:"word,omitempty"`
	Kind       string `json:"kind,omitempty"`
}

// tidyFixable is a proposal that can be made again, and what it is made from.
type tidyFixable struct {
	tidyFixCheck
	store  *TidyArtifactStore
	record TidyProposalRecord
	rules  tidyRulesInForce
}

func (p tidyFixable) track(place int) (TidyInspectedTrack, bool) {
	if place < 1 || place > len(p.state.Tracks) {
		return TidyInspectedTrack{}, false
	}
	return p.state.Tracks[place-1], true
}

func (p tidyFixable) kind(id string) *TidyKindRule { return p.rules.Rules.kind(id) }

// openForFix returns the proposal, or the outcome that says why it cannot be fixed.
// The caller holds tidyProposalMu.
func openForFix(host HostContext, proposalID string, revision int) (tidyFixable, *OperationResult, error) {
	refuse := func(outcome, summary string) (tidyFixable, *OperationResult, error) {
		return tidyFixable{}, &OperationResult{Outcome: outcome, Summary: summary}, nil
	}
	store, err := tidyStoreForHost(host)
	if err != nil {
		return tidyFixable{}, nil, err
	}
	latest, found, err := store.LatestProposal()
	if err != nil {
		return tidyFixable{}, nil, err
	}
	rules, err := tidyRulesFor(host)
	if err != nil {
		return tidyFixable{}, nil, err
	}
	record := latest.Record
	isOpen := record.Status == TidyProposalStatusOpen || record.Status == TidyProposalStatusAlreadyTidy
	switch state, _ := tidySurfaceState(record, rules.id); {
	case !found || record.ProposalID != proposalID || !isOpen:
		return refuse(TidyFixClosed, "Nothing was changed: this proposal is no longer open.")
	case state == TidyStateOutdated:
		return refuse(TidyFixOutdated, "Nothing was changed: this proposal is out of date. Run a fresh survey.")
	case record.Revision != revision && revision != anyTidyRevision:
		return refuse(TidyFixChanged, "Nothing was changed: the proposal was changed in another window, or the assistant's guesses arrived. It is shown here as it is now.")
	}
	tracks, found := store.TracksOf(record)
	if !found {
		return refuse(TidyFixNeedsSurvey, "Nothing was changed: the tracks of this proposal are not kept any more. Run a fresh survey to fix a row.")
	}
	return tidyFixable{tidyFixCheck: tidyFixCheck{state: tracks, conventions: rules.conventions}, store: store, record: record, rules: rules}, nil, nil
}

// remake makes the proposal again with these fixes and under these rules. Nothing is
// written yet.
func (p tidyFixable) remake(fixes TidyFixes, rules tidyRulesInForce) (TidySurveyProposal, error) {
	proposal, err := GenerateFixedTidySurvey(p.state, rules.conventions, p.record.ProposalID, rules.note, fixes)
	if err != nil {
		return TidySurveyProposal{}, err
	}
	proposal.RulesID, proposal.TracksID = rules.id, p.record.TracksID
	if rules.typeRule != nil {
		proposal.TypeName = rules.typeRule.Name
	}
	check := tidyFixCheck{state: p.state, conventions: rules.conventions}
	for index, row := range proposal.Rows {
		if slices.Contains(row.Fixed, TidyFixedKind) || row.isGuess() {
			proposal.Rows[index].RuleWord, proposal.Rows[index].RuleFrom = check.proposeWord(row.TrackGUID, row.Kind, fixes, func(word string) bool {
				return rules.ownWord(word, row.Kind) != nil
			})
		}
	}
	return proposal, nil
}

// ownWord returns the other kind that the owner gave this word, or nil.
func (r tidyRulesInForce) ownWord(word, except string) *TidyKindRule {
	for index, kind := range r.Rules.Kinds {
		if kind.ID == except || !containsTidyWord(kind.Words, word) {
			continue
		}
		if standard := r.standard.kind(kind.ID); standard == nil || !containsTidyWord(standard.Words, word) {
			return &r.Rules.Kinds[index]
		}
	}
	return nil
}

// FixTidyProposal changes one thing on the open proposal and makes it again from what
// the survey read. REAPER is not asked and nothing in it changes.
func (s *Service) FixTidyProposal(host HostContext, input TidyFixInput) (OperationResult, error) {
	unavailable := errors.New("tidy proposal is unavailable")
	if s == nil || !validTidyID(input.ProposalID) {
		return OperationResult{}, unavailable
	}
	if !s.tidyApplyMu.TryLock() {
		return OperationResult{Outcome: TidyFixBusy, Summary: "Nothing was changed: Tidy is applying a proposal right now."}, nil
	}
	defer s.tidyApplyMu.Unlock()
	s.tidyProposalMu.Lock()
	defer s.tidyProposalMu.Unlock()
	open, refusal, err := openForFix(host, input.ProposalID, input.Revision)
	if err != nil {
		return OperationResult{}, unavailable
	}
	if refusal != nil {
		return *refusal, nil
	}
	fixes, summary, problem := open.change(input)
	if problem != "" {
		return OperationResult{Outcome: TidyFixInvalid, Summary: "Nothing was changed. " + problem}, nil
	}
	if fixes.equal(open.record.fixes()) {
		return OperationResult{Outcome: TidyFixUnchanged, Summary: "The proposal has it like that already."}, nil
	}
	proposal, err := open.remake(fixes, open.rules)
	if errors.Is(err, ErrTidyProjectTooLarge) {
		return OperationResult{Outcome: TidyFixInvalid, Summary: "Nothing was changed: " + tidyTooManyToFix}, nil
	}
	if err != nil {
		return OperationResult{}, errors.New("tidy proposal could not be made again")
	}
	if _, err := open.store.RemakeProposal(open.record, proposal); err != nil {
		return OperationResult{Outcome: TidyFixNotWritten, Summary: "Nothing was changed: the proposal could not be written."}, nil
	}
	return OperationResult{Outcome: TidyFixed, Summary: summary}, nil
}

// change works out the fixes with the input in force, what to say about it, and what
// is wrong with it.
func (p tidyFixable) change(input TidyFixInput) (fixes TidyFixes, summary, problem string) {
	fixes = p.record.fixes()
	if input.Fix == TidyFixColor || input.Fix == TidyFixPutBackColor {
		kind := p.kind(input.Kind)
		if kind == nil {
			return fixes, "", "That kind is no longer among the session rules."
		}
		if input.Fix == TidyFixPutBackColor || input.Color != nil && *input.Color == kind.Color {
			return fixes.withoutColor(kind.ID), kind.Name + " has the color of your rules again.", ""
		}
		if input.Color == nil || !input.Color.valid() {
			return fixes, "", "That is not a color."
		}
		return fixes.withColor(kind.ID, *input.Color), "Every row of " + kind.Name + " has the new color.", ""
	}

	track, found := p.track(input.Place)
	if !found {
		return fixes, "", "That track is not in this proposal."
	}
	title := tidyTrackTitle(track)
	fix := fixes.track(track.GUID)
	switch input.Fix {
	case TidyFixPutBack:
		return fixes.withTrack(TidyTrackFix{TrackGUID: track.GUID}).withoutMoves(track.GUID), title + " is as Tidy proposed it.", ""
	case TidyFixKind:
		kind := p.kind(input.Kind)
		if kind == nil {
			return fixes, "", "That kind is no longer among the session rules."
		}
		fix.Kind = kind.ID
		return p.settleTrack(fixes.withTrack(fix), track.GUID), title + " is " + kind.Name + "." + p.droppedName(track.GUID), ""
	case TidyFixName:
		fix.Name = strings.TrimSpace(input.Name)
		if problem := p.nameProblem(fix, fixes); problem != "" {
			return fixes, "", problem
		}
		return p.settleTrack(fixes.withTrack(fix), track.GUID), fmt.Sprintf("%s gets the name %s.", title, quoteTidy(fix.Name)), ""
	case TidyFixMove:
		if input.By != -1 && input.By != 1 {
			return fixes, "", "A track moves one place at a time."
		}
		if !newTidyGroupReader(p.state).closed {
			return fixes, "", tidyOrderKeptNote
		}
		ticked, err := p.record.ticked(input.SelectedRows, input.SelectedCount)
		if err != nil {
			return fixes, "", "The ticked rows are not those of this proposal."
		}
		moved, isMoved := p.move(fixes, track.GUID, input.By, ticked)
		if !isMoved {
			return fixes, "", title + " is at the end of the tracks beside it."
		}
		if len(moved.Moves) > maxTidyMoves {
			return fixes, "", "These are more moves than one proposal keeps. Put a track back first."
		}
		way := "down"
		if input.By < 0 {
			way = "up"
		}
		return moved, title + " moved " + way + ".", ""
	default:
		return fixes, "", "That is not something Tidy can change."
	}
}

func tidyTrackTitle(track TidyInspectedTrack) string {
	if track.Name == "" {
		return fmt.Sprintf("Track %d", track.Index+1)
	}
	return quoteTidy(track.Name)
}

func (p tidyFixable) nameProblem(fix TidyTrackFix, fixes TidyFixes) string {
	switch {
	case fix.Name == "":
		return "The name is empty. Type one, or put the row back."
	case len(fix.Name) > maxTidyNameBytes:
		return "The name is too long."
	case invalidTidyTrackName(fix.Name):
		return "The name has a character that a track name cannot have."
	}
	for _, row := range p.rows(fixes.withTrack(fix)) {
		if row.Type == TidyRowTrack && row.TrackGUID != fix.TrackGUID &&
			(strings.EqualFold(row.Name, fix.Name) || strings.EqualFold(row.NewName, fix.Name)) {
			return fmt.Sprintf("Another track has the name %s. Choose a different one.", quoteTidy(fix.Name))
		}
	}
	return ""
}

// SaveTidyFixAsRule makes a fix a rule for the whole studio, and the open proposal
// again under the new rules. It proves the rule on the track before it saves anything,
// and saves through the same check as the page of session rules.
func (s *Service) SaveTidyFixAsRule(host HostContext, input TidyRuleFromFixInput) (OperationResult, error) {
	unavailable := errors.New("tidy proposal is unavailable")
	if s == nil || !validTidyID(input.ProposalID) {
		return OperationResult{}, unavailable
	}
	if !s.tidyApplyMu.TryLock() {
		return OperationResult{Outcome: TidyFixBusy, Summary: "Nothing was saved: Tidy is applying a proposal right now."}, nil
	}
	defer s.tidyApplyMu.Unlock()
	s.tidyProposalMu.Lock()
	defer s.tidyProposalMu.Unlock()
	s.tidyDataMu.Lock()
	defer s.tidyDataMu.Unlock()
	if rules, err := tidyStudioRules(host); err != nil {
		return OperationResult{}, unavailable
	} else if rules.Unreadable {
		return OperationResult{Outcome: TidyRulesUnreadable, Summary: tidyRulesUnreadableRefusal}, nil
	}
	open, refusal, err := openForFix(host, input.ProposalID, input.Revision)
	if err != nil {
		return OperationResult{}, unavailable
	}
	if refusal != nil {
		if refusal.Outcome == TidyFixOutdated {
			return OperationResult{Outcome: TidyRulesChangedElsewhere, Summary: tidyRulesChangedRefusal}, nil
		}
		refusal.Summary = strings.Replace(refusal.Summary, "Nothing was changed", "Nothing was saved", 1)
		return *refusal, nil
	}

	wanted, summary, problem := open.rule(input)
	if problem != "" {
		return OperationResult{Outcome: TidyFixInvalid, Summary: "Nothing was saved. " + problem}, nil
	}
	next, err := open.rules.with(wanted, host)
	if err != nil {
		return OperationResult{}, unavailable
	}
	check := tidyFixCheck{state: open.state, conventions: next.conventions}
	proposal, err := open.remake(check.settleRules(open.record.fixes()), next)
	if errors.Is(err, ErrTidyProjectTooLarge) {
		return OperationResult{Outcome: TidyFixInvalid, Summary: "Nothing was saved: " + tidyTooManyToFix}, nil
	}
	if err != nil {
		return OperationResult{}, errors.New("tidy proposal could not be made again")
	}
	if track, found := open.track(input.Place); found {
		for _, row := range proposal.Rows {
			if row.TrackGUID == track.GUID && row.Type == TidyRowTrack && row.NewName != "" && !check.wordPlacesNamed(track.Index, row.NewName, row.Kind, strings.TrimSpace(input.Word)) {
				summary += fmt.Sprintf(" The new name “%s” does not have the word, so once it is applied a survey no longer finds this track by it.", row.NewName)
			}
		}
	}
	if saved := newTidyDataStore(host).saveChecked(open.rules, open.rules.Revision, wanted); saved.Outcome != TidyRulesSaved {
		return OperationResult{Outcome: saved.Outcome, Summary: saved.Summary}, nil
	}
	if _, err := open.store.RemakeProposal(open.record, proposal); err != nil {
		summary += " This proposal could not be made again, so it is out of date now. Run a fresh survey."
	}
	return OperationResult{Outcome: TidyRulesSaved, Summary: summary}, nil
}

// rule returns the session rules with the fix as one of them.
func (p tidyFixable) rule(input TidyRuleFromFixInput) (wanted TidyRuleSet, summary, problem string) {
	wanted = TidyRuleSet{Kinds: slices.Clone(p.rules.Rules.Kinds), Types: p.rules.Rules.Types}
	fixes := p.record.fixes()
	if input.Place == 0 {
		color, fixed := fixes.color(input.Kind)
		kind := wanted.kind(input.Kind)
		if !fixed || kind == nil {
			return wanted, "", "The color of that kind is not changed on this proposal."
		}
		kind.Color = color
		if standard := p.rules.standard.kind(kind.ID); standard != nil && standard.Color == color {
			return wanted, "Rule saved: " + kind.Name + " has the standard's color again, in every session.", ""
		}
		return wanted, "Rule saved: " + kind.Name + " has this color in every session.", ""
	}

	track, found := p.track(input.Place)
	kindID := fixes.track(track.GUID).Kind
	for _, row := range p.record.Rows {
		if kindID == "" && row.TrackGUID == track.GUID && row.isGuess() {
			// The owner takes the assistant's kind, for a word that they choose.
			kindID = row.Kind
		}
	}
	kind := wanted.kind(kindID)
	if !found || kind == nil {
		return wanted, "", "The kind of that track is not changed on this proposal, and it is no guess of the assistant's."
	}
	word := strings.TrimSpace(input.Word)
	switch {
	case word == "":
		return wanted, "", "Type the word that should place the track."
	case invalidTidyRuleText(word) || normalizeTidyWords(word) == "":
		return wanted, "", fmt.Sprintf("“%s” is not a word that Tidy can look for. It has letters or digits, and at most %d characters.", clipTidyRuleText(word), maxTidyRuleNameRunes)
	}
	if other := p.rules.ownWord(word, kind.ID); other != nil {
		return wanted, "", fmt.Sprintf("“%s” is already your rule for %s. Take it out there first, under Edit rules.", word, other.Name)
	}
	if !p.wordPlaces(track.Index, kind.ID, word, fixes) {
		return wanted, "", fmt.Sprintf("With “%s” Tidy would still not put %s under %s.%s", word, tidyTrackTitle(track), kind.Name, p.betterWord(track, kind.ID, fixes))
	}
	summary = fmt.Sprintf("Rule saved: “%s” is %s in every session.", word, kind.Name)
	if !containsTidyWord(kind.Words, word) {
		if len(kind.Words) >= maxTidyKindWords {
			return wanted, "", fmt.Sprintf("%s has %d words, and that is as many as a kind can have. Take one out first, under Edit rules.", kind.Name, len(kind.Words))
		}
		for index := range wanted.Kinds {
			if other := &wanted.Kinds[index]; other.ID != kind.ID && containsTidyWord(other.Words, word) {
				other.Words = tidyWordsWithout(other.Words, []string{word})
				summary += fmt.Sprintf(" It is no longer a word of %s.", other.Name)
			}
		}
		kind.Words = append(slices.Clone(kind.Words), word)
	}
	return wanted, summary + p.droppedName(track.GUID), ""
}

// ticked are the IDs of the rows that a selection names. None is a selection too.
func (r TidyProposalRecord) ticked(ranges string, count int) (map[string]bool, error) {
	ticked := make(map[string]bool)
	if ranges == "" && count == 0 {
		return ticked, nil
	}
	var ids []string
	for _, row := range r.Rows {
		if row.ItemID != "" {
			ids = append(ids, row.ItemID)
		}
	}
	selected, err := parseTidySelection(ranges, count, len(ids))
	for index, isTicked := range selected {
		if isTicked {
			ticked[ids[index]] = true
		}
	}
	return ticked, err
}

func (p tidyFixable) betterWord(track TidyInspectedTrack, kind string, fixes TidyFixes) string {
	word, _ := p.proposeWord(track.GUID, kind, fixes, func(word string) bool { return p.rules.ownWord(word, kind) != nil })
	if word == "" {
		return ""
	}
	return fmt.Sprintf(" “%s” would.", word)
}
