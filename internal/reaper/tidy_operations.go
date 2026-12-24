package reaper

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed tidy_inspector.lua
var canonicalTidyInspectorLua string

//go:embed tidy_applier.lua
var canonicalTidyApplierLua string

// errTidyRunnerOutdated is worded for the person. RunTidySurvey turns it into an
// outcome, because Ori hides the text of an error. A runner older than
// tidyRunnerVersion refuses Tidy's scripts.
var errTidyRunnerOutdated = errors.New("the Ori runner registered in REAPER is older than this plugin; update it from live-control setup, then survey again")

// TidySurveyResult answers the assistant with counts, and with the tracks that no
// word places, for one answer through tidy.guess. No other track, and nothing else
// about these, reaches a model through it.
type TidySurveyResult struct {
	Outcome            string `json:"outcome"`
	Summary            string `json:"summary"`
	ProposalID         string `json:"proposal_id,omitempty"`
	ItemCount          int    `json:"item_count"`
	TrackCount         int    `json:"track_count"`
	UnplacedCount      int    `json:"unplaced_count"`
	AlreadyTidy        bool   `json:"already_tidy"`
	ProjectChangeCount int64  `json:"project_change_count"`
	// GuessRequest, UnplacedTracks and Kinds are absent when there is nothing to
	// guess. Kinds are the names of the owner's kinds.
	GuessRequest   string              `json:"guess_request,omitempty"`
	UnplacedTracks []TidyUnplacedTrack `json:"unplaced_tracks,omitempty"`
	Kinds          []string            `json:"kinds,omitempty"`
	NotShownCount  int                 `json:"not_shown_count,omitempty"`
}

// TidyApplySelectionInput names the ticked rows by position among the rows that
// can be ticked, from 1, as ranges: "1-40,42". An assistant copies it from the
// panel's task, so SelectedCount catches a slip that would change the choice.
// ProposalRevision says which rows the numbers count: a fix makes them again. A task
// from before 0.20.0 has none, which is right for a proposal without a fix.
type TidyApplySelectionInput struct {
	ProposalID       string `json:"proposal_id"`
	ProposalRevision int    `json:"proposal_revision,omitempty"`
	SelectedRows     string `json:"selected_rows"`
	SelectedCount    int    `json:"selected_count"`
}

// TidyApplyOperationResult answers the assistant with counts and the applier's
// own fixed reasons. The panel and the report file name the rows.
type TidyApplyOperationResult struct {
	ProposalID               string            `json:"proposal_id"`
	Outcome                  string            `json:"outcome"`
	Summary                  string            `json:"summary"`
	ProjectChangeCountBefore int64             `json:"project_change_count_before"`
	ProjectChangeCountAfter  int64             `json:"project_change_count_after"`
	AppliedCount             int               `json:"applied_count"`
	SkippedCount             int               `json:"skipped_count"`
	FailedCount              int               `json:"failed_count"`
	SkippedReasons           []TidyReasonCount `json:"skipped_reasons"`
	OrderStatus              string            `json:"order_status"`
	OrderReason              string            `json:"order_reason,omitempty"`
	UndoSummary              string            `json:"undo_summary"`
}

type TidyReasonCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// The outcomes of a survey that made no proposal.
const (
	TidySurveyRunnerOutdated = "runner_outdated"
	TidySurveyTooLarge       = "too_large"
)

// TidyApplyOutdated is the outcome of an apply that changed nothing, because the
// proposal follows rules that are no longer in force.
const TidyApplyOutdated = "outdated"

// TidyApplyChanged is the outcome of an apply that changed nothing, because the
// owner changed the proposal after they pressed Apply.
const TidyApplyChanged = "changed"

const (
	maxTidySelectionBytes = 8 << 10
	maxTidyReasonCounts   = 16
)

// RunTidySurvey is the capability-scoped survey entry point for native CLI
// agents. It keeps arbitrary localhost access disabled: the trusted plugin
// service owns the exact canonical inspector, validates its output, confirms
// the open project, and persists the deterministic proposal artifacts.
func (s *Service) RunTidySurvey(ctx context.Context, host HostContext) (TidySurveyResult, error) {
	if s == nil || s.runner == nil || s.manager == nil {
		return TidySurveyResult{}, errors.New("tidy survey is unavailable")
	}
	projectRoot, err := resolveTidyProjectRoot(host)
	if err != nil {
		return TidySurveyResult{}, errors.New("tidy survey is unavailable")
	}

	state, err := s.runTidyInspection(ctx, host)
	if errors.Is(err, errTidyRunnerOutdated) {
		return TidySurveyResult{Outcome: TidySurveyRunnerOutdated, Summary: "No survey was made: " + err.Error() + "."}, nil
	}
	if err != nil {
		return TidySurveyResult{}, err
	}

	rules, err := tidyRulesFor(host)
	if err != nil {
		return TidySurveyResult{}, errors.New("tidy survey rules are unavailable")
	}
	proposalID, err := opaquePlanID()
	if err != nil {
		return TidySurveyResult{}, errors.New("tidy survey could not create a proposal")
	}
	proposal, err := GenerateTidySurvey(state, rules.conventions, proposalID, rules.note)
	if errors.Is(err, ErrTidyProjectTooLarge) {
		return TidySurveyResult{
			Outcome: TidySurveyTooLarge, Summary: "No proposal was made: " + err.Error() + ".",
			TrackCount: len(state.Tracks), ProjectChangeCount: state.Project.ProjectChangeCount,
		}, nil
	}
	if err != nil {
		return TidySurveyResult{}, errors.New("tidy survey proposal is invalid")
	}
	store, err := NewTidyArtifactStore(projectRoot)
	if err != nil {
		return TidySurveyResult{}, errors.New("tidy survey artifacts are unavailable")
	}
	s.tidyProposalMu.Lock()
	defer s.tidyProposalMu.Unlock()
	// Without the kept tracks the proposal can still be ticked and applied, so the
	// survey goes on. The panel then says that a fix needs a fresh survey.
	tracksID, err := store.WriteTracks(state)
	if err != nil {
		tracksID = ""
	}
	// A guess is put into the proposal by making it again, so nothing is shown when
	// that could not be done.
	canKeep := tracksID != "" && len(state.Tracks) <= maxTidyPlanItems
	look, shown := newTidyAssistantLook(state, rules.conventions.Roles, canKeep, time.Now().UTC())
	if look != nil {
		proposal, err = GenerateFixedTidySurvey(state, rules.conventions, proposalID, rules.note, TidyFixes{Assistant: look})
		if err != nil {
			return TidySurveyResult{}, errors.New("tidy survey proposal is invalid")
		}
	}
	proposal.RulesID, proposal.TracksID = rules.id, tracksID
	if rules.typeRule != nil {
		proposal.TypeName = rules.typeRule.Name
	}
	stored, err := store.WriteProposal(proposal, time.Now().UTC())
	if err != nil {
		return TidySurveyResult{}, errors.New("tidy survey artifacts could not be written")
	}

	itemCount := stored.Record.itemCount()
	outcome := "proposal"
	summary := fmt.Sprintf("Created a tidy proposal: %d change(s) to review across %d track(s) and the markers.", itemCount, len(state.Tracks))
	if proposal.AlreadyTidy {
		outcome = "already_tidy"
		summary = "Project already tidy. Nothing to change."
	}
	if proposal.UnplacedCount > 0 {
		summary += fmt.Sprintf(" %d track(s) that no word places are left alone.", proposal.UnplacedCount)
	}
	if proposal.GroupCount > 0 {
		summary += fmt.Sprintf(" Group rows among them: %d, of which %d arrive ticked.", proposal.GroupCount, proposal.TickedGroupCount)
	}
	summary += proposal.groupNotes()
	if rules.note != "" {
		summary += " " + rules.note
	}
	result := TidySurveyResult{
		Outcome: outcome, Summary: summary, ProposalID: proposalID,
		ItemCount: itemCount, TrackCount: len(state.Tracks), UnplacedCount: proposal.UnplacedCount, AlreadyTidy: proposal.AlreadyTidy,
		ProjectChangeCount: state.Project.ProjectChangeCount,
	}
	if look != nil {
		result.NotShownCount = look.NotShown
	}
	if len(shown) > 0 {
		result.GuessRequest, result.UnplacedTracks = tidyGuessRequest, shown
		for _, role := range rules.conventions.Roles {
			result.Kinds = append(result.Kinds, role.Label)
		}
	}
	return result, nil
}

// RunTidyApplySelection applies only the checked rows from one open proposal.
// The plugin service owns the runner files and canonical applier so a scoped CLI
// agent never receives arbitrary localhost or home-directory authority.
func (s *Service) RunTidyApplySelection(ctx context.Context, host HostContext, input TidyApplySelectionInput) (TidyApplyOperationResult, error) {
	if s == nil || s.runner == nil || s.manager == nil || !validTidyID(input.ProposalID) {
		return TidyApplyOperationResult{}, errors.New("tidy apply selection is invalid")
	}
	projectRoot, err := resolveTidyProjectRoot(host)
	if err != nil {
		return TidyApplyOperationResult{}, errors.New("tidy apply is unavailable")
	}
	store, err := NewTidyArtifactStore(projectRoot)
	if err != nil {
		return TidyApplyOperationResult{}, errors.New("tidy apply artifacts are unavailable")
	}
	// No fix changes the proposal between here and the report.
	s.tidyApplyMu.Lock()
	defer s.tidyApplyMu.Unlock()
	proposal, err := store.ReadProposal(input.ProposalID)
	if err != nil || proposal.Record.Status != TidyProposalStatusOpen || proposal.Plan == nil {
		return TidyApplyOperationResult{}, errors.New("tidy apply proposal is unavailable")
	}
	// The task may start long after the press, so the rules are looked at again.
	rules, err := tidyRulesFor(host)
	if err != nil {
		return TidyApplyOperationResult{}, errors.New("tidy apply is unavailable")
	}
	if proposal.Record.Outdated() || proposal.Record.followsOtherRules(rules.id) {
		return TidyApplyOperationResult{
			ProposalID: input.ProposalID, Outcome: TidyApplyOutdated, SkippedReasons: []TidyReasonCount{}, OrderStatus: TidyOrderStatusNone,
			Summary: "Nothing was applied: the session rules or the type of this project changed since the proposal was made. Run a fresh survey.",
		}, nil
	}
	if input.ProposalRevision != proposal.Record.Revision {
		s.tidyProposalMu.Lock()
		before, isBefore := beforeGuesses(host, proposal, input.ProposalRevision)
		s.tidyProposalMu.Unlock()
		if isBefore {
			proposal = before
		}
	}
	if input.ProposalRevision != proposal.Record.Revision {
		return TidyApplyOperationResult{
			ProposalID: input.ProposalID, Outcome: TidyApplyChanged, SkippedReasons: []TidyReasonCount{}, OrderStatus: TidyOrderStatusNone,
			Summary: "Nothing was applied: the proposal was changed after Apply was pressed. Review it in the panel and press Apply again.",
		}, nil
	}
	selected, err := parseTidySelection(input.SelectedRows, input.SelectedCount, len(proposal.Plan.Items))
	if err != nil {
		return TidyApplyOperationResult{}, err
	}
	state, err := s.runTidyInspection(ctx, host)
	if err != nil {
		return TidyApplyOperationResult{}, err
	}
	selectedPlan, err := selectedTidyPlan(*proposal.Plan, proposal.Record.Rows, proposal.Record.fixes().Moves, selected, state)
	if err != nil {
		return TidyApplyOperationResult{}, err
	}

	planData, err := json.MarshalIndent(selectedPlan, "", "  ")
	if err != nil || len(planData)+1 > maxTidyPlanBytes {
		return TidyApplyOperationResult{}, errors.New("tidy apply plan is invalid")
	}
	runnerRoot := s.manager.OriDir()
	if err := writeTidyRunnerPlan(runnerRoot, append(planData, '\n')); err != nil {
		return TidyApplyOperationResult{}, err
	}
	resultPath := filepath.Join(runnerRoot, "apply_result.json")
	if err := removeStaleTidyRunnerFile(resultPath); err != nil {
		return TidyApplyOperationResult{}, err
	}
	if result, runErr := s.runner.RunTidyApplier(ctx, canonicalTidyApplierLua); runErr != nil || result.Outcome != "ok" {
		return TidyApplyOperationResult{}, errors.New("tidy apply runner failed")
	}
	applyResult, err := readTidyApplyResult(resultPath)
	if err != nil || applyResult.ValidateAgainstPlan(selectedPlan) != nil {
		return TidyApplyOperationResult{}, errors.New("tidy apply result is invalid")
	}
	s.tidyProposalMu.Lock()
	report, err := store.WriteApplyReport(input.ProposalID, applyResult, time.Now().UTC())
	s.tidyProposalMu.Unlock()
	if err != nil {
		return TidyApplyOperationResult{}, errors.New("tidy apply report could not be written")
	}
	applied, skipped, failed := tidyResultCounts(applyResult.Items)
	return TidyApplyOperationResult{
		ProposalID: input.ProposalID, Outcome: report.Record.Outcome,
		Summary: fmt.Sprintf("Tidy finished: %d row(s) applied, %d skipped, %d failed. Track order: %s",
			applied, skipped, failed, tidyOrderSentence(TidyApplyOrder{Status: applyResult.Order.Status, Reason: applyResult.Order.Reason, Error: "REAPER did not finish the move"})),
		ProjectChangeCountBefore: applyResult.ProjectChangeCountBefore,
		ProjectChangeCountAfter:  applyResult.ProjectChangeCountAfter,
		AppliedCount:             applied, SkippedCount: skipped, FailedCount: failed,
		SkippedReasons: tidySkippedReasons(applyResult.Items),
		OrderStatus:    applyResult.Order.Status, OrderReason: applyResult.Order.Reason,
		UndoSummary: tidyUndoSummary(applyResult.ProjectChangeCountBefore, applyResult.ProjectChangeCountAfter),
	}, nil
}

// tidySkippedReasons counts the applier's reasons, first seen first. They are
// fixed sentences that name nothing in the project.
func tidySkippedReasons(items []TidyApplyResultItem) []TidyReasonCount {
	counts := []TidyReasonCount{}
	positions := make(map[string]int)
	for _, item := range items {
		if item.Status != TidyApplyStatusSkipped {
			continue
		}
		position, seen := positions[item.Reason]
		if !seen {
			if len(counts) == maxTidyReasonCounts {
				continue
			}
			position = len(counts)
			positions[item.Reason] = position
			counts = append(counts, TidyReasonCount{Reason: item.Reason})
		}
		counts[position].Count++
	}
	return counts
}

func (s *Service) runTidyInspection(ctx context.Context, host HostContext) (TidyInspectedState, error) {
	statePath := filepath.Join(s.manager.OriDir(), "state.json")
	if err := removeStaleTidyRunnerFile(statePath); err != nil {
		return TidyInspectedState{}, err
	}
	if result, runErr := s.runner.RunReadOnlyInspection(ctx, canonicalTidyInspectorLua); runErr != nil || result.Outcome != "ok" {
		// The runner writes its version on every run, so after a refusal it is
		// the version that refused.
		if s.probes.Runner != nil {
			if runner := s.probes.Runner.DetectRunner(ctx); runner.State == ProbeReady && runner.Version < tidyRunnerVersion {
				return TidyInspectedState{}, errTidyRunnerOutdated
			}
		}
		return TidyInspectedState{}, errors.New("tidy survey inspection failed")
	}
	state, err := readTidyInspection(statePath)
	if err != nil {
		return TidyInspectedState{}, err
	}
	if !sameProjectPath(state.Project.Path, host.ProjectEntry) {
		return TidyInspectedState{}, errors.New("tidy survey project does not match the workspace")
	}
	return state, nil
}

// parseTidySelection reads "1-40,42" against a proposal with total rows to
// tick. The ranges must rise and must add up to count.
func parseTidySelection(ranges string, count, total int) ([]bool, error) {
	invalid := errors.New("tidy apply selection is invalid")
	if len(ranges) > maxTidySelectionBytes || count < 1 || count > total {
		return nil, invalid
	}
	selected := make([]bool, total)
	last, found := 0, 0
	for _, part := range strings.Split(ranges, ",") {
		from, to, isRange := strings.Cut(strings.TrimSpace(part), "-")
		first, err := strconv.Atoi(from)
		end := first
		if err == nil && isRange {
			end, err = strconv.Atoi(to)
		}
		if err != nil || first <= last || end < first || end > total {
			return nil, invalid
		}
		for row := first; row <= end; row++ {
			selected[row-1] = true
			found++
		}
		last = end
	}
	if found != count {
		return nil, invalid
	}
	return selected, nil
}

// selectedTidyPlan keeps the ticked items and works out the order again for
// them. A track that was renamed since the survey is skipped by the applier, so
// it keeps its slot here like one that was never ticked. In the same way a group
// that would now change the sound, or one of whose tracks changed, is left out of
// the order; the applier finds the reason and reports it skipped.
func selectedTidyPlan(plan TidyEditPlan, rows []TidyProposalRow, moves []TidyMove, selected []bool, state TidyInspectedState) (TidyEditPlan, error) {
	liveNames := make(map[string]string, len(state.Tracks))
	for _, track := range state.Tracks {
		liveNames[track.GUID] = track.Name
	}
	joining, snapshotNames := make(map[string]bool), make(map[string]string)
	for index, item := range plan.Items {
		if item.Verb == TidyVerbTidyTrack && selected[index] {
			joining[item.Target.TrackGUID] = true
			snapshotNames[item.Target.TrackGUID] = *item.Target.SnapshotName
		}
	}
	reader := newTidyGroupReader(state)
	result := plan
	result.Items = nil
	ticked := make(map[string]bool, len(plan.Items))
	for index, item := range plan.Items {
		if !selected[index] {
			continue
		}
		switch item.Verb {
		case TidyVerbTidyTrack:
			name, exists := liveNames[item.Target.TrackGUID]
			ticked[item.ID] = exists && name == *item.Target.SnapshotName
		case TidyVerbGroupTracks:
			// A guess is on no group row: it goes along only when its own row is
			// ticked too.
			kind := ""
			for _, row := range rows {
				if row.ItemID == item.ID {
					kind = row.Kind
				}
			}
			tracks := []string(nil)
			for _, row := range rows {
				if joining[row.TrackGUID] && (slices.Contains(item.Payload.Tracks, row.TrackGUID) || row.isGuess() && row.Joins && row.Kind == kind) {
					tracks = append(tracks, row.TrackGUID)
				}
			}
			item.Payload.Tracks = tracks
			ticked[item.ID] = reader.holds(item, func(guid string) bool { return liveNames[guid] == snapshotNames[guid] })
		}
		result.Items = append(result.Items, item)
	}
	renamed := make(map[string]bool)
	for _, row := range rows {
		if name, exists := liveNames[row.TrackGUID]; row.Type == TidyRowTrack && exists && name != row.Name {
			renamed[row.TrackGUID] = true
		}
	}
	result.TrackOrder = tidyOrderForRows(rows, ticked, renamed, moves...)
	moved := result.TrackOrder.movedGUIDs(result.Items)
	for index, item := range result.Items {
		if item.Verb != TidyVerbTidyTrack {
			continue
		}
		// A row whose only change was its place stays in the plan when the rows
		// left out mean it no longer moves. The applier reports it skipped.
		onlyPlace := item.Payload.Color == nil && item.Payload.NewName == nil
		result.Items[index].Payload.Move = moved[item.Target.TrackGUID] || onlyPlace
	}
	if result.Validate() != nil {
		return TidyEditPlan{}, errors.New("tidy apply selection is invalid")
	}
	return result, nil
}

func writeTidyRunnerPlan(root string, data []byte) error {
	info, err := os.Lstat(root) // #nosec G304 -- trusted runner root resolved by the service
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("tidy apply runner root is unsafe")
	}
	if err := atomicWriteTidyFile(root, filepath.Join(root, "plan.json"), data); err != nil {
		return errors.New("tidy apply plan could not be written")
	}
	return nil
}

func removeStaleTidyRunnerFile(path string) error {
	info, err := os.Lstat(path) // #nosec G304 -- fixed output file in the trusted runner exchange
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("tidy runner output path is unsafe")
	}
	if err := os.Remove(path); err != nil { // #nosec G304 -- validated fixed output file in the trusted runner exchange
		return errors.New("tidy runner could not clear stale output")
	}
	return nil
}

func readTidyInspection(path string) (TidyInspectedState, error) {
	info, err := os.Lstat(path) // #nosec G304 -- fixed state file in the trusted runner exchange
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxTidyStateBytes {
		return TidyInspectedState{}, errors.New("tidy survey state is unavailable")
	}
	data, err := os.ReadFile(path) // #nosec G304 -- bounded regular file in the trusted runner exchange
	if err != nil {
		return TidyInspectedState{}, errors.New("tidy survey state is unavailable")
	}
	state, err := DecodeTidyInspectedState(data)
	if err != nil {
		return TidyInspectedState{}, errors.New("tidy survey state is invalid")
	}
	return state, nil
}

func readTidyApplyResult(path string) (TidyApplyResult, error) {
	info, err := os.Lstat(path) // #nosec G304 -- fixed result file in the trusted runner exchange
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxTidyResultBytes {
		return TidyApplyResult{}, errors.New("tidy apply result is unavailable")
	}
	data, err := os.ReadFile(path) // #nosec G304 -- bounded regular file in the trusted runner exchange
	if err != nil {
		return TidyApplyResult{}, errors.New("tidy apply result is unavailable")
	}
	result, err := DecodeTidyApplyResult(data)
	if err != nil {
		return TidyApplyResult{}, errors.New("tidy apply result is invalid")
	}
	return result, nil
}
