package reaper

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// TidyProposalSchemaVersion is the version of a proposal's own record. Version 5
// (0.21.0) keeps what the assistant was shown and guessed, and version 4 (0.20.0) the
// owner's fixes. The plan beside it, and what REAPER reads and writes, stay at
// TidySchemaVersion. An open record of any of the three is still reviewed and applied.
const TidyProposalSchemaVersion = 5

const (
	tidyFixesSchemaVersion = 4

	tidyArtifactDirectory       = "tidy"
	tidyTracksFileName          = "last-tracks.json"
	maxTidyArtifactStateBytes   = 2 << 20
	maxTidyArtifactSummaryBytes = 2 << 20

	TidyProposalStatusOpen         = "open"
	TidyProposalStatusDismissed    = "dismissed"
	TidyProposalStatusSuperseded   = "superseded"
	TidyProposalStatusAlreadyTidy  = "already_tidy"
	TidyProposalStatusApplied      = "applied"
	TidyProposalStatusApplySkipped = "apply_skipped"
	TidyProposalStatusApplyFailed  = "apply_failed"
)

type TidyProposalRecord struct {
	SchemaVersion   int               `json:"schema_version"`
	ProposalID      string            `json:"proposal_id"`
	CreatedAt       time.Time         `json:"created_at"`
	Status          string            `json:"status"`
	AlreadyTidy     bool              `json:"already_tidy"`
	PlanFile        string            `json:"plan_file,omitempty"`
	SummaryFile     string            `json:"summary_file"`
	Rows            []TidyProposalRow `json:"rows,omitempty"`
	UnplacedCount   int               `json:"unplaced_count,omitempty"`
	ConventionsNote string            `json:"conventions_note,omitempty"`
	SupersededBy    string            `json:"superseded_by,omitempty"`
	// RulesID says which session rules the proposal follows, and KindNames what
	// they called their kinds. A proposal that 0.17.0 saved has neither.
	RulesID   string            `json:"rules_id,omitempty"`
	KindNames map[string]string `json:"kind_names,omitempty"`
	// Revision counts how often the proposal was made again with other fixes. An
	// apply names the one it was pressed on. TracksID names the kept tracks that it
	// can be made again from; without them a fix needs a fresh survey.
	Revision int        `json:"revision,omitempty"`
	TracksID string     `json:"tracks_id,omitempty"`
	Fixes    *TidyFixes `json:"fixes,omitempty"`
	// LegacyItems are the lines of a proposal that 0.15.0 saved. They are kept
	// when its status changes and never shown or applied.
	LegacyItems []tidyLegacyLine `json:"items,omitempty"`
}

type tidyLegacyLine struct {
	ItemID string `json:"item_id"`
	Line   string `json:"line"`
	Reason string `json:"reason"`
}

// Outdated reports an open proposal that an earlier version saved: before 0.17.0
// it did not look at the sound, and before 0.18.0 it followed the song's own
// conventions.md. The person is asked for a fresh survey instead.
func (r TidyProposalRecord) Outdated() bool {
	return (!r.hasPlan() || r.RulesID == "") && r.Status == TidyProposalStatusOpen
}

// hasPlan reports a record whose plan this version can still carry out.
func (r TidyProposalRecord) hasPlan() bool {
	return r.SchemaVersion == TidyProposalSchemaVersion || r.SchemaVersion == tidyFixesSchemaVersion || r.SchemaVersion == TidySchemaVersion
}

func (r TidyProposalRecord) fixes() TidyFixes {
	if r.Fixes == nil {
		return TidyFixes{}
	}
	return *r.Fixes
}

// followsOtherRules reports a proposal, or a survey with nothing to change, from
// before the session rules or the type of the project changed.
func (r TidyProposalRecord) followsOtherRules(rulesID string) bool {
	return (r.Status == TidyProposalStatusOpen || r.Status == TidyProposalStatusAlreadyTidy) && r.RulesID != "" && r.RulesID != rulesID
}

// itemCount is how many rows have something to tick.
func (r TidyProposalRecord) itemCount() int {
	count := 0
	for _, row := range r.Rows {
		if row.ItemID != "" {
			count++
		}
	}
	return count
}

type TidyStoredProposal struct {
	Record  TidyProposalRecord
	Plan    *TidyEditPlan
	Summary string
}

type TidyArtifactStore struct {
	projectRoot string
	tidyRoot    string
}

func NewTidyArtifactStore(projectRoot string) (*TidyArtifactStore, error) {
	root, err := secureTidyProjectRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	return &TidyArtifactStore{projectRoot: root, tidyRoot: filepath.Join(root, tidyArtifactDirectory)}, nil
}

// WriteProposal writes plan and Markdown first, then commits the state record
// last. Readers ignore orphaned payload files without a state record. A newer
// survey supersedes every older open record; latest selection remains
// deterministic by timestamp then immutable proposal ID even after a crash.
func (s *TidyArtifactStore) WriteProposal(proposal TidySurveyProposal, createdAt time.Time) (TidyStoredProposal, error) {
	if s == nil || !validTidyID(proposal.ProposalID) || createdAt.IsZero() || validateTidySurveyProposal(proposal) != nil {
		return TidyStoredProposal{}, errors.New("tidy proposal is invalid")
	}
	if err := s.ensureDirectory(); err != nil {
		return TidyStoredProposal{}, err
	}
	records, err := s.listRecords()
	if err != nil {
		return TidyStoredProposal{}, err
	}
	for _, existing := range records {
		if existing.ProposalID == proposal.ProposalID || !tidyProposalOrderBefore(existing.CreatedAt, existing.ProposalID, createdAt.UTC(), proposal.ProposalID) {
			return TidyStoredProposal{}, errors.New("tidy proposal is not newer than existing artifacts")
		}
	}
	for _, path := range []string{
		s.statePath(proposal.ProposalID),
		filepath.Join(s.tidyRoot, tidySummaryFileName(proposal.ProposalID)),
		filepath.Join(s.tidyRoot, tidyPlanFileName(proposal.ProposalID, 0)),
	} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) { // #nosec G304 -- fixed proposal artifact path
			return TidyStoredProposal{}, errors.New("tidy proposal already exists")
		}
	}

	stored, err := s.commit(proposal, createdAt.UTC(), 0)
	if err != nil {
		return TidyStoredProposal{}, err
	}

	for _, previous := range records {
		if previous.ProposalID == proposal.ProposalID || previous.Status != TidyProposalStatusOpen {
			continue
		}
		previous.Status = TidyProposalStatusSuperseded
		previous.SupersededBy = proposal.ProposalID
		if err := s.writeRecord(previous); err != nil {
			return TidyStoredProposal{}, err
		}
	}
	return stored, nil
}

// RemakeProposal puts a proposal that was made again in the place of the one it was
// made from. Each revision has a plan file of its own, so the record names a whole
// plan at every moment, also after a crash.
func (s *TidyArtifactStore) RemakeProposal(previous TidyProposalRecord, proposal TidySurveyProposal) (TidyStoredProposal, error) {
	if s == nil || proposal.ProposalID != previous.ProposalID || !previous.hasPlan() || validateTidySurveyProposal(proposal) != nil ||
		previous.Status != TidyProposalStatusOpen && previous.Status != TidyProposalStatusAlreadyTidy {
		return TidyStoredProposal{}, errors.New("tidy proposal cannot be made again")
	}
	stored, err := s.commit(proposal, previous.CreatedAt, previous.Revision+1)
	if err != nil {
		return TidyStoredProposal{}, err
	}
	if previous.PlanFile != "" {
		// A plan file that no record names is never read.
		_ = os.Remove(filepath.Join(s.tidyRoot, tidyPlanFileName(previous.ProposalID, previous.Revision))) // #nosec G304 -- fixed proposal artifact path
	}
	return stored, nil
}

func (s *TidyArtifactStore) commit(proposal TidySurveyProposal, createdAt time.Time, revision int) (TidyStoredProposal, error) {
	record := TidyProposalRecord{
		SchemaVersion: TidyProposalSchemaVersion,
		ProposalID:    proposal.ProposalID, CreatedAt: createdAt,
		Status: TidyProposalStatusOpen, SummaryFile: tidySummaryFileName(proposal.ProposalID),
		Rows:          append([]TidyProposalRow(nil), proposal.Rows...),
		UnplacedCount: proposal.UnplacedCount, ConventionsNote: proposal.ConventionsNote,
		RulesID: proposal.RulesID, KindNames: proposal.KindNames, Revision: revision, TracksID: proposal.TracksID,
	}
	if !proposal.Fixes.isEmpty() {
		fixes := proposal.Fixes.clone()
		record.Fixes = &fixes
	}
	if proposal.AlreadyTidy {
		record.Status = TidyProposalStatusAlreadyTidy
		record.AlreadyTidy = true
	} else {
		record.PlanFile = tidyPlanFileName(proposal.ProposalID, revision)
		planData, err := json.MarshalIndent(proposal.Plan, "", "  ")
		if err != nil || len(planData)+1 > maxTidyPlanBytes {
			return TidyStoredProposal{}, errors.New("tidy plan artifact is invalid")
		}
		if err := atomicWriteTidyFile(s.tidyRoot, filepath.Join(s.tidyRoot, record.PlanFile), append(planData, '\n')); err != nil {
			return TidyStoredProposal{}, err
		}
	}

	summary := renderTidyProposalSummary(proposal, createdAt)
	if len(summary) > maxTidyArtifactSummaryBytes {
		return TidyStoredProposal{}, errors.New("tidy summary artifact is too large")
	}
	if err := atomicWriteTidyFile(s.tidyRoot, filepath.Join(s.tidyRoot, record.SummaryFile), []byte(summary)); err != nil {
		return TidyStoredProposal{}, err
	}
	if err := s.writeRecord(record); err != nil {
		return TidyStoredProposal{}, err
	}
	return TidyStoredProposal{Record: record, Plan: proposal.Plan, Summary: summary}, nil
}

// WriteTracks keeps what the last survey read, for the preview on the page of
// session rules and for the owner's fixes. The next survey writes over it. The ID
// ties a proposal to the tracks it was made from.
func (s *TidyArtifactStore) WriteTracks(state TidyInspectedState) (id string, err error) {
	if err := s.ensureDirectory(); err != nil {
		return "", err
	}
	data, err := json.Marshal(state)
	if err != nil || len(data) > maxTidyStateBytes {
		return "", errors.New("tidy track list is too large")
	}
	return tidyRulesRevision(data), atomicWriteTidyFile(s.tidyRoot, filepath.Join(s.tidyRoot, tidyTracksFileName), data)
}

// ReadTracks finds nothing in a song that no survey has read since 0.18.0.
func (s *TidyArtifactStore) ReadTracks() (TidyInspectedState, bool) {
	state, _, found := s.readTracks()
	return state, found
}

func (s *TidyArtifactStore) readTracks() (state TidyInspectedState, id string, found bool) {
	data, err := readBoundedRegularTidyFile(filepath.Join(s.tidyRoot, tidyTracksFileName), s.tidyRoot, maxTidyStateBytes)
	if err != nil {
		return TidyInspectedState{}, "", false
	}
	state, err = DecodeTidyInspectedState(data)
	return state, tidyRulesRevision(data), err == nil && len(state.Tracks) > 0
}

// TracksOf returns the tracks that a proposal was made from, if they are still kept.
func (s *TidyArtifactStore) TracksOf(record TidyProposalRecord) (TidyInspectedState, bool) {
	if record.TracksID == "" {
		return TidyInspectedState{}, false
	}
	state, id, found := s.readTracks()
	return state, found && id == record.TracksID
}

func validateTidySurveyProposal(proposal TidySurveyProposal) error {
	if proposal.AlreadyTidy {
		if proposal.Plan != nil {
			return errors.New("already-tidy proposal has changes")
		}
		return validateTidyRows(proposal.Rows, TidyEditPlan{})
	}
	if proposal.Plan == nil || proposal.Plan.PlanID != proposal.ProposalID || proposal.Plan.Validate() != nil {
		return errors.New("tidy proposal plan is invalid")
	}
	return validateTidyRows(proposal.Rows, *proposal.Plan)
}

// validateTidyRows holds the rows a person reviews to the plan that would be
// applied: the rows with something to tick are the plan's items, in order.
func validateTidyRows(rows []TidyProposalRow, plan TidyEditPlan) error {
	next := 0
	for _, row := range rows {
		if row.validate() != nil {
			return errors.New("tidy proposal row is invalid")
		}
		if row.ItemID == "" {
			continue
		}
		if next >= len(plan.Items) || plan.Items[next].ID != row.ItemID || plan.Items[next].Reason != row.Reason {
			return errors.New("tidy proposal rows and plan disagree")
		}
		next++
	}
	if next != len(plan.Items) {
		return errors.New("tidy proposal rows and plan disagree")
	}
	return nil
}

func (s *TidyArtifactStore) LatestProposal() (TidyStoredProposal, bool, error) {
	records, err := s.listRecords()
	if err != nil || len(records) == 0 {
		return TidyStoredProposal{}, false, err
	}
	sort.Slice(records, func(i, j int) bool {
		return tidyProposalOrderBefore(records[i].CreatedAt, records[i].ProposalID, records[j].CreatedAt, records[j].ProposalID)
	})
	stored, err := s.loadRecordArtifacts(records[len(records)-1])
	return stored, err == nil, err
}

func (s *TidyArtifactStore) OpenProposal() (TidyStoredProposal, bool, error) {
	latest, found, err := s.LatestProposal()
	if err != nil || !found || latest.Record.Status != TidyProposalStatusOpen || latest.Record.Outdated() {
		return TidyStoredProposal{}, false, err
	}
	return latest, true, nil
}

func (s *TidyArtifactStore) ReadProposal(proposalID string) (TidyStoredProposal, error) {
	if s == nil || !validTidyID(proposalID) {
		return TidyStoredProposal{}, errors.New("tidy proposal ID is invalid")
	}
	record, err := s.readRecord(s.statePath(proposalID))
	if err != nil || record.ProposalID != proposalID {
		return TidyStoredProposal{}, errors.New("tidy proposal is unavailable")
	}
	return s.loadRecordArtifacts(record)
}

func (s *TidyArtifactStore) DismissProposal(proposalID string) error {
	stored, err := s.ReadProposal(proposalID)
	if err != nil || stored.Record.Status != TidyProposalStatusOpen {
		return errors.New("tidy proposal is not open")
	}
	stored.Record.Status = TidyProposalStatusDismissed
	return s.writeRecord(stored.Record)
}

func (s *TidyArtifactStore) ensureDirectory() error {
	info, err := os.Lstat(s.tidyRoot) // #nosec G304 -- fixed directory beneath host-resolved project root
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(s.tidyRoot, 0o750); err != nil {
			return errors.New("tidy artifact directory could not be created")
		}
		return nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("tidy artifact directory is unsafe")
	}
	return nil
}

func (s *TidyArtifactStore) listRecords() ([]TidyProposalRecord, error) {
	if s == nil {
		return nil, errors.New("tidy artifact store is unavailable")
	}
	info, err := os.Lstat(s.tidyRoot) // #nosec G304 -- fixed directory beneath host-resolved project root
	if errors.Is(err, os.ErrNotExist) {
		return []TidyProposalRecord{}, nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("tidy artifact directory is unsafe")
	}
	entries, err := os.ReadDir(s.tidyRoot) // #nosec G304 -- validated fixed artifact directory
	if err != nil {
		return nil, errors.New("tidy artifact directory is unreadable")
	}
	var records []TidyProposalRecord
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "proposal-") || !strings.HasSuffix(entry.Name(), ".state.json") {
			continue
		}
		record, err := s.readRecord(filepath.Join(s.tidyRoot, entry.Name()))
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

func (s *TidyArtifactStore) readRecord(path string) (TidyProposalRecord, error) {
	data, err := readBoundedRegularTidyFile(path, s.tidyRoot, maxTidyArtifactStateBytes)
	if err != nil {
		return TidyProposalRecord{}, err
	}
	var record TidyProposalRecord
	if err := decodeStrictTidyJSON(data, maxTidyArtifactStateBytes, &record); err != nil || record.Validate() != nil {
		return TidyProposalRecord{}, errors.New("tidy proposal record is invalid")
	}
	return record, nil
}

func (r TidyProposalRecord) Validate() error {
	if !validTidyID(r.ProposalID) || r.CreatedAt.IsZero() ||
		!validTidyArtifactName(r.SummaryFile, "proposal-"+r.ProposalID+".md") || len(r.Rows) > maxTidyPlanItems ||
		r.UnplacedCount < 0 || r.UnplacedCount > maxTidyTracks ||
		invalidOptionalText(r.ConventionsNote, maxTidyResultTextBytes) ||
		r.RulesID != "" && !validTidyID(r.RulesID) || len(r.KindNames) > maxTidyKinds {
		return errors.New("tidy proposal record is invalid")
	}
	if r.SchemaVersion != TidyProposalSchemaVersion && (r.fixes().Assistant != nil ||
		slices.ContainsFunc(r.Rows, func(row TidyProposalRow) bool { return row.Assistant != "" })) {
		return errors.New("tidy proposal record is invalid")
	}
	if r.SchemaVersion == TidyProposalSchemaVersion || r.SchemaVersion == tidyFixesSchemaVersion {
		if r.Revision < 0 || r.TracksID != "" && !validTidyID(r.TracksID) || r.fixes().validate() != nil {
			return errors.New("tidy proposal record is invalid")
		}
	} else if r.Revision != 0 || r.TracksID != "" || r.Fixes != nil {
		return errors.New("tidy proposal record is invalid")
	}
	switch r.SchemaVersion {
	case TidyProposalSchemaVersion, tidyFixesSchemaVersion, TidySchemaVersion, tidyRowsSchemaVersion:
		if len(r.LegacyItems) != 0 {
			return errors.New("tidy proposal record is invalid")
		}
	case tidyLegacySchemaVersion:
		if len(r.Rows) != 0 || r.UnplacedCount != 0 {
			return errors.New("tidy proposal record is invalid")
		}
	default:
		return errors.New("tidy proposal record is invalid")
	}
	switch r.Status {
	case TidyProposalStatusOpen, TidyProposalStatusDismissed, TidyProposalStatusApplied,
		TidyProposalStatusApplySkipped, TidyProposalStatusApplyFailed:
		if r.AlreadyTidy || !validTidyArtifactName(r.PlanFile, tidyPlanFileName(r.ProposalID, r.Revision)) || r.SupersededBy != "" {
			return errors.New("tidy proposal record status is invalid")
		}
	case TidyProposalStatusSuperseded:
		if r.AlreadyTidy || !validTidyArtifactName(r.PlanFile, tidyPlanFileName(r.ProposalID, r.Revision)) || !validTidyID(r.SupersededBy) || r.SupersededBy == r.ProposalID {
			return errors.New("tidy supersession is invalid")
		}
	case TidyProposalStatusAlreadyTidy:
		if !r.AlreadyTidy || r.PlanFile != "" || r.itemCount() != 0 || len(r.LegacyItems) != 0 || r.SupersededBy != "" {
			return errors.New("already-tidy record is invalid")
		}
	default:
		return errors.New("tidy proposal status is invalid")
	}
	for _, row := range r.Rows {
		if row.validate() != nil {
			return errors.New("tidy proposal row is invalid")
		}
	}
	return nil
}

func validTidyArtifactName(value, expected string) bool {
	return value == expected && filepath.Base(value) == value
}

func (s *TidyArtifactStore) loadRecordArtifacts(record TidyProposalRecord) (TidyStoredProposal, error) {
	summaryData, err := readBoundedRegularTidyFile(filepath.Join(s.tidyRoot, record.SummaryFile), s.tidyRoot, maxTidyArtifactSummaryBytes)
	if err != nil {
		return TidyStoredProposal{}, err
	}
	stored := TidyStoredProposal{Record: record, Summary: string(summaryData)}
	if record.PlanFile == "" || !record.hasPlan() {
		return stored, nil
	}
	planData, err := readBoundedRegularTidyFile(filepath.Join(s.tidyRoot, record.PlanFile), s.tidyRoot, maxTidyPlanBytes)
	if err != nil {
		return TidyStoredProposal{}, err
	}
	plan, err := DecodeTidyEditPlan(planData)
	if err != nil || plan.PlanID != record.ProposalID || validateTidyRows(record.Rows, plan) != nil {
		return TidyStoredProposal{}, errors.New("tidy proposal plan is invalid")
	}
	stored.Plan = &plan
	return stored, nil
}

func readBoundedRegularTidyFile(path, root string, maximum int) ([]byte, error) {
	if filepath.Dir(path) != root {
		return nil, errors.New("tidy artifact path is invalid")
	}
	info, err := os.Lstat(path) // #nosec G304 -- exact artifact beneath validated root
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > int64(maximum) {
		return nil, errors.New("tidy artifact is invalid")
	}
	data, err := os.ReadFile(path) // #nosec G304 -- bounded regular artifact beneath validated root
	if err != nil {
		return nil, errors.New("tidy artifact is unreadable")
	}
	return data, nil
}

func (s *TidyArtifactStore) writeRecord(record TidyProposalRecord) error {
	if record.Validate() != nil {
		return errors.New("tidy proposal record is invalid")
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil || len(data)+1 > maxTidyArtifactStateBytes {
		return errors.New("tidy proposal record is too large")
	}
	return atomicWriteTidyFile(s.tidyRoot, s.statePath(record.ProposalID), append(data, '\n'))
}

func (s *TidyArtifactStore) statePath(proposalID string) string {
	return filepath.Join(s.tidyRoot, "proposal-"+proposalID+".state.json")
}

func tidyPlanFileName(proposalID string, revision int) string {
	if revision == 0 {
		return "plan-" + proposalID + ".json"
	}
	return fmt.Sprintf("plan-%s.r%d.json", proposalID, revision)
}

func tidySummaryFileName(proposalID string) string {
	return "proposal-" + proposalID + ".md"
}

func tidyProposalOrderBefore(leftTime time.Time, leftID string, rightTime time.Time, rightID string) bool {
	if leftTime.Equal(rightTime) {
		return leftID < rightID
	}
	return leftTime.Before(rightTime)
}

func renderTidyProposalSummary(proposal TidySurveyProposal, createdAt time.Time) string {
	var summary strings.Builder
	summary.WriteString("# REAPER tidy-up proposal\n\n")
	summary.WriteString("Proposal: `" + proposal.ProposalID + "`  \n")
	summary.WriteString("Created: " + createdAt.Format(time.RFC3339Nano) + "\n\n")
	if proposal.TypeName != "" {
		summary.WriteString("Type of project: " + proposal.TypeName + "\n\n")
	}
	if proposal.ConventionsNote != "" {
		summary.WriteString("> " + strings.ReplaceAll(proposal.ConventionsNote, "\n", " ") + "\n\n")
	}
	if note := proposal.Fixes.Assistant.note(""); note != "" {
		summary.WriteString("> " + note + "\n\n")
	}
	if proposal.AlreadyTidy {
		summary.WriteString("## Project already tidy\n\nNothing to change was found.\n")
		if proposal.UnplacedCount > 0 {
			summary.WriteString(fmt.Sprintf("\nTracks that no word places, left alone: %d.\n", proposal.UnplacedCount))
		}
		for index, row := range proposal.Rows {
			if index == 0 {
				summary.WriteString("\nTracks left alone or changed by you:\n\n")
			}
			summary.WriteString("- " + row.line("") + ". " + row.reasons() + "\n")
		}
		return summary.String()
	}
	summary.WriteString("## Groups, then every track, then markers\n\n")
	if slices.ContainsFunc(proposal.Rows, TidyProposalRow.isGuess) {
		summary.WriteString("The place of a guess is the one it gets when that guess is ticked. The other places are those without any guess.\n\n")
	}
	for _, row := range proposal.Rows {
		box := "- [ ] "
		if row.ItemID == "" {
			box = "- "
		}
		group := ""
		if row.Joins {
			group = "joins a group when that is ticked"
		}
		summary.WriteString(box + row.line(group) + ". " + row.reasons() + "\n")
	}
	summary.WriteString("\nNothing in REAPER has been changed. Review the proposal before applying selected items.\n")
	return summary.String()
}
