package reaper

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// TidyStateOutdated is an open proposal that an earlier version saved, or a
	// survey from before the session rules or the type of the project changed.
	TidyStateOutdated = "outdated"

	TidyOutdatedByVersion = "version"
	TidyOutdatedByRules   = "rules"

	// Ori carries at most 256 rows and 64 KiB in one message to the panel, so a
	// proposal is read in pages. The rest of the message is the report.
	maxTidyPageRows    = 200
	maxTidyPageBytes   = 36 << 10
	maxTidyReportRows  = 100
	maxTidyReportBytes = 14 << 10
	maxTidyDetailRunes = 300
)

type TidyProposalReadInput struct {
	ProposalID string `json:"proposal_id,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

type TidyProposalActionInput struct {
	ProposalID string `json:"proposal_id"`
}

type TidySurfaceStatus struct {
	State             string `json:"state"`
	OutdatedBy        string `json:"outdated_by,omitempty"`
	ProposalID        string `json:"proposal_id,omitempty"`
	HasOpenProposal   bool   `json:"has_open_proposal"`
	ItemCount         int    `json:"item_count"`
	Revision          int    `json:"revision"`
	AlreadyTidy       bool   `json:"already_tidy"`
	UpdatedAt         string `json:"updated_at,omitempty"`
	LastReportOutcome string `json:"last_report_outcome,omitempty"`
	// Guesses says where the assistant's guesses for this proposal stand. The panel
	// reads the proposal again when it changes.
	Guesses string `json:"guesses"`
	// NeedsType means that Tidy should ask which of Types this project file is.
	NeedsType   bool           `json:"needs_type"`
	ProjectType *TidyTypeName  `json:"project_type,omitempty"`
	Types       []TidyTypeName `json:"types"`
	// SuggestedType is the one of Types that goes with the song's stage in the
	// Base, while no type is chosen.
	SuggestedType *TidyTypeSuggestion `json:"suggested_type,omitempty"`
}

type TidyProposalView struct {
	ProposalID      string               `json:"proposal_id,omitempty"`
	State           string               `json:"state"`
	OutdatedBy      string               `json:"outdated_by,omitempty"`
	HasOpenProposal bool                 `json:"has_open_proposal"`
	AlreadyTidy     bool                 `json:"already_tidy"`
	CreatedAt       string               `json:"created_at,omitempty"`
	ConventionsNote string               `json:"conventions_note,omitempty"`
	UnplacedCount   int                  `json:"unplaced_count"`
	TotalRows       int                  `json:"total_rows"`
	Offset          int                  `json:"offset"`
	Rows            []TidyRowView        `json:"rows"`
	LastReport      *TidyApplyReportView `json:"last_report,omitempty"`
	// Revision changes with every fix. The rest is on the first page of a proposal
	// that can be reviewed. Fixable is false when the tracks it was made from are not
	// kept any more, and then there are no Kinds to choose.
	Revision int            `json:"revision"`
	Fixable  bool           `json:"fixable"`
	Kinds    []TidyKindView `json:"kinds,omitempty"`
	Moves    []TidyMoveView `json:"moves,omitempty"`
	// AssistantNote says in words what the assistant was shown and what it answered.
	AssistantNote string `json:"assistant_note,omitempty"`
}

// TidyKindView is a kind to choose, with the color it has on this proposal.
type TidyKindView struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Color TidyRGB `json:"color"`
}

// TidyMoveView is one move of the owner's. Place names the track, from 1, as the
// survey read it.
type TidyMoveView struct {
	Place int `json:"place"`
	By    int `json:"by"`
}

// TidyRowView is one proposal row as the panel gets it. It has no track
// identity: the panel picks rows, and the service knows which tracks they are.
type TidyRowView struct {
	Selectable bool     `json:"selectable"`
	Type       string   `json:"type"`
	Label      string   `json:"label,omitempty"`
	Name       string   `json:"name"`
	NewName    string   `json:"new_name,omitempty"`
	Removed    bool     `json:"removed,omitempty"`
	Color      *TidyRGB `json:"color,omitempty"`
	NewColor   *TidyRGB `json:"new_color,omitempty"`
	Depth      int      `json:"depth"`
	Kind       string   `json:"kind,omitempty"`
	KindOrder  int      `json:"kind_order"`
	Joins      bool     `json:"joins,omitempty"`
	GroupOnly  bool     `json:"group_only,omitempty"`
	Ticked     bool     `json:"ticked,omitempty"`
	// GroupPlace is the place of the group that a group row is about, from 1. It
	// is absent for a new group.
	GroupPlace int    `json:"group_place,omitempty"`
	Reason     string `json:"reason"`
	// Place is a track's place now, from 1, and names it for a fix.
	Place  int      `json:"place,omitempty"`
	KindID string   `json:"kind_id,omitempty"`
	Fixed  []string `json:"fixed,omitempty"`
	// RuleFrom is the name of the kind that would lose RuleWord.
	RuleWord string `json:"rule_word,omitempty"`
	RuleFrom string `json:"rule_from,omitempty"`
	// Guess marks a row whose kind the assistant guessed, and Assistant says in words
	// what became of a track that it was shown.
	Guess     bool   `json:"guess,omitempty"`
	Assistant string `json:"assistant,omitempty"`
}

// TidyApplyReportView counts every row and lists the ones that were not
// applied. NotListed is how many of those did not fit.
type TidyApplyReportView struct {
	ProposalID             string              `json:"proposal_id"`
	Outcome                string              `json:"outcome"`
	CreatedAt              string              `json:"created_at"`
	AppliedCount           int                 `json:"applied_count"`
	SkippedCount           int                 `json:"skipped_count"`
	FailedCount            int                 `json:"failed_count"`
	OrderStatus            string              `json:"order_status"`
	OrderDetail            string              `json:"order_detail,omitempty"`
	Items                  []TidyReportRowView `json:"items"`
	NotListed              int                 `json:"not_listed"`
	FreshSurveyRecommended bool                `json:"fresh_survey_recommended"`
	UndoSummary            string              `json:"undo_summary"`
}

type TidyReportRowView struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func (s *Service) TidyStation(ctx context.Context, host HostContext) StationResult {
	live := s.Station(ctx, host)
	if live.State != "ready" {
		return live
	}
	status, err := s.TidyStatus(host)
	if err != nil {
		return StationResult{State: "degraded", Value: "Proposal unavailable", Description: "Project Tidy artifacts could not be read.", CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	}
	switch status.State {
	case TidyProposalStatusOpen:
		live.Value = "1 proposal"
		live.Description = "A tidy-up proposal is ready to review."
	case TidyStateOutdated:
		live.Value = "Fresh survey needed"
		live.Description = "The open proposal is from an earlier version."
		if status.OutdatedBy == TidyOutdatedByRules {
			live.Description = "The session rules or the type of this project changed since the latest survey."
		}
	case TidyProposalStatusAlreadyTidy:
		live.Value = "Project tidy"
		live.Description = "The latest survey found nothing to change."
	case TidyProposalStatusApplied:
		live.Value = "Tidy complete"
		live.Description = "The latest approved tidy plan has been applied."
	case TidyProposalStatusApplySkipped:
		live.Value = "Fresh survey needed"
		live.Description = "No selected row was changed."
	case TidyProposalStatusApplyFailed:
		live.Value = "Review tidy report"
		live.Description = "The latest tidy apply reported failures."
	default:
		live.Value = "Ready"
		live.Description = "Survey this project for track names, order, groups, colors and markers."
	}
	return live
}

func (s *Service) TidyStatus(host HostContext) (TidySurfaceStatus, error) {
	if s == nil {
		return TidySurfaceStatus{}, errors.New("tidy status is unavailable")
	}
	store, err := tidyStoreForHost(host)
	if err != nil {
		return TidySurfaceStatus{}, errors.New("tidy status is unavailable")
	}
	s.tidyProposalMu.Lock()
	defer s.tidyProposalMu.Unlock()
	latest, found, err := store.LatestProposal()
	if err != nil {
		return TidySurfaceStatus{}, errors.New("tidy status is unavailable")
	}
	rules, err := tidyRulesFor(host)
	if err != nil {
		return TidySurfaceStatus{}, errors.New("tidy status is unavailable")
	}
	status := TidySurfaceStatus{
		State: "none", NeedsType: rules.needsType, ProjectType: rules.projectType(), Types: []TidyTypeName{},
		SuggestedType: rules.suggestedType(host.ProjectStage), Guesses: TidyGuessesNone,
	}
	if !rules.Unreadable {
		for _, rule := range rules.Rules.Types {
			status.Types = append(status.Types, TidyTypeName{ID: rule.ID, Name: rule.Name})
		}
	}
	if !found {
		return status, nil
	}
	status.State, status.OutdatedBy = tidySurfaceState(latest.Record, rules.id)
	status.ProposalID, status.ItemCount = latest.Record.ProposalID, latest.Record.itemCount()
	status.Revision = latest.Record.Revision
	status.HasOpenProposal = status.State == TidyProposalStatusOpen
	status.AlreadyTidy = status.State == TidyProposalStatusAlreadyTidy
	if status.HasOpenProposal || status.AlreadyTidy {
		status.Guesses = s.guessState(latest.Record)
	}
	status.UpdatedAt = latest.Record.CreatedAt.UTC().Format(time.RFC3339Nano)
	if report, reportFound, reportErr := store.LatestApplyReport(); reportErr != nil {
		return TidySurfaceStatus{}, errors.New("tidy status is unavailable")
	} else if reportFound {
		status.LastReportOutcome = report.Record.Outcome
	}
	return status, nil
}

func tidySurfaceState(record TidyProposalRecord, rulesID string) (state, outdatedBy string) {
	if record.Outdated() {
		return TidyStateOutdated, TidyOutdatedByVersion
	}
	if record.followsOtherRules(rulesID) {
		return TidyStateOutdated, TidyOutdatedByRules
	}
	return record.Status, ""
}

func (s *Service) ReadTidyProposal(host HostContext, input TidyProposalReadInput) (TidyProposalView, error) {
	if s == nil || input.Offset < 0 || input.Offset > maxTidyPlanItems {
		return TidyProposalView{}, errors.New("tidy proposal is unavailable")
	}
	store, err := tidyStoreForHost(host)
	if err != nil {
		return TidyProposalView{}, errors.New("tidy proposal is unavailable")
	}
	s.tidyProposalMu.Lock()
	defer s.tidyProposalMu.Unlock()
	var stored TidyStoredProposal
	if strings.TrimSpace(input.ProposalID) == "" {
		var found bool
		stored, found, err = store.LatestProposal()
		if err == nil && !found {
			return TidyProposalView{State: "none", Rows: []TidyRowView{}}, nil
		}
	} else {
		if !validTidyID(input.ProposalID) {
			return TidyProposalView{}, errors.New("tidy proposal is unavailable")
		}
		stored, err = store.ReadProposal(input.ProposalID)
	}
	if err != nil {
		return TidyProposalView{}, errors.New("tidy proposal is unavailable")
	}
	rules, err := tidyRulesFor(host)
	if err != nil {
		return TidyProposalView{}, errors.New("tidy proposal is unavailable")
	}
	state, outdatedBy := tidySurfaceState(stored.Record, rules.id)
	rows := stored.Record.Rows
	if state == TidyStateOutdated {
		// Nothing in it can be ticked any more.
		rows = nil
	}
	view := TidyProposalView{
		ProposalID: stored.Record.ProposalID, State: state, OutdatedBy: outdatedBy,
		HasOpenProposal: state == TidyProposalStatusOpen,
		AlreadyTidy:     state == TidyProposalStatusAlreadyTidy,
		CreatedAt:       stored.Record.CreatedAt.UTC().Format(time.RFC3339Nano),
		ConventionsNote: stored.Record.ConventionsNote,
		UnplacedCount:   stored.Record.UnplacedCount,
		TotalRows:       len(rows), Offset: input.Offset,
		Rows:     tidyRowPage(rows, stored.Record.KindNames, input.Offset),
		Revision: stored.Record.Revision,
	}
	if input.Offset > 0 {
		// The first page already carried the report and what a fix needs.
		return view, nil
	}
	if view.HasOpenProposal || view.AlreadyTidy {
		view.forFixes(store, stored.Record, rules.conventions)
		view.AssistantNote = stored.Record.fixes().Assistant.note(s.guessState(stored.Record))
	}
	if report, reportFound, reportErr := store.LatestApplyReport(); reportErr != nil {
		return TidyProposalView{}, errors.New("tidy proposal is unavailable")
	} else if reportFound {
		var rows []TidyProposalRow
		if proposal, err := store.ReadProposal(report.Record.ProposalID); err == nil {
			rows = proposal.Record.Rows
		}
		projection := tidyApplyReportProjection(report.Record, rows)
		view.LastReport = &projection
	}
	return view, nil
}

func (v *TidyProposalView) forFixes(store *TidyArtifactStore, record TidyProposalRecord, conventions TidyConventions) {
	// An apply carries out the moves whether or not a row can still be changed.
	fixes := record.fixes()
	at := make(map[string]int, len(record.Rows))
	for _, row := range record.Rows {
		if row.Type == TidyRowTrack {
			at[row.TrackGUID] = row.Place - 1
		}
	}
	for _, step := range tidySteps(fixes.Moves, at) {
		v.Moves = append(v.Moves, TidyMoveView{Place: step.At + 1, By: step.By})
	}
	if _, found := store.TracksOf(record); !found {
		return
	}
	v.Fixable = true
	for _, role := range fixes.colored(conventions.Roles) {
		v.Kinds = append(v.Kinds, TidyKindView{ID: role.Name, Name: role.Label, Color: role.Color})
	}
}

func tidyRowPage(rows []TidyProposalRow, kindNames map[string]string, offset int) []TidyRowView {
	page := []TidyRowView{}
	size := 0
	for _, row := range rows[min(offset, len(rows)):] {
		view := TidyRowView{
			Selectable: row.ItemID != "", Type: row.Type, Label: row.Label, Name: row.Name, NewName: row.NewName,
			Removed: row.Removed, Color: row.Color, NewColor: row.NewColor, Depth: row.Depth,
			Kind: kindNames[row.Kind], KindOrder: row.KindOrder, Joins: row.Joins, GroupOnly: row.GroupOnly, Ticked: row.Ticked, Reason: row.Reason,
			KindID: row.Kind, Fixed: row.Fixed, RuleWord: row.RuleWord, RuleFrom: kindNames[row.RuleFrom],
			Guess: row.isGuess(), Assistant: tidyAssistantWords[row.Assistant],
		}
		if row.Type == TidyRowGroup {
			view.GroupPlace = row.Place
		} else {
			view.Place = row.Place
		}
		size += tidyEncodedSize(view)
		if len(page) == maxTidyPageRows || len(page) > 0 && size > maxTidyPageBytes {
			break
		}
		page = append(page, view)
	}
	return page
}

// tidyEncodedSize is the length of a value in JSON as the panel's message
// carries it. Go writes "<" and "&" as six bytes, so it is never too low.
func tidyEncodedSize(value any) int {
	data, err := json.Marshal(value)
	if err != nil {
		return maxTidyPageBytes
	}
	return len(data) + 1
}

func tidyApplyReportProjection(record TidyApplyReportRecord, rows []TidyProposalRow) TidyApplyReportView {
	view := TidyApplyReportView{
		ProposalID: record.ProposalID, Outcome: record.Outcome,
		CreatedAt:              record.CreatedAt.UTC().Format(time.RFC3339Nano),
		OrderStatus:            TidyOrderStatusNone,
		Items:                  []TidyReportRowView{},
		FreshSurveyRecommended: record.Outcome == TidyReportOutcomeFullySkipped,
		UndoSummary:            tidyUndoSummary(record.ProjectChangeCountBefore, record.ProjectChangeCountAfter),
	}
	view.AppliedCount, view.SkippedCount, view.FailedCount = tidyResultCounts(record.Items)
	if record.Order != nil {
		view.OrderStatus = record.Order.Status
		view.OrderDetail = shortTidyDetail(record.Order.Reason + record.Order.Error)
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.ItemID] = row.title()
	}
	size := 0
	for _, status := range []string{TidyApplyStatusFailed, TidyApplyStatusSkipped} {
		for _, item := range record.Items {
			if item.Status != status {
				continue
			}
			name := names[item.ID]
			if name == "" {
				name = item.ID
			}
			row := TidyReportRowView{Name: name, Status: status, Detail: shortTidyDetail(item.Reason + item.Error)}
			size += tidyEncodedSize(row)
			if len(view.Items) == maxTidyReportRows || size > maxTidyReportBytes {
				view.NotListed++
				continue
			}
			view.Items = append(view.Items, row)
		}
	}
	return view
}

// shortTidyDetail keeps one long REAPER error from filling the whole message.
func shortTidyDetail(detail string) string {
	runes := []rune(detail)
	if len(runes) <= maxTidyDetailRunes {
		return detail
	}
	return string(runes[:maxTidyDetailRunes]) + "…"
}

func (s *Service) DismissTidyProposal(host HostContext, input TidyProposalActionInput) (OperationResult, error) {
	if s == nil || !validTidyID(input.ProposalID) {
		return OperationResult{}, errors.New("tidy proposal is unavailable")
	}
	store, err := tidyStoreForHost(host)
	s.tidyProposalMu.Lock()
	defer s.tidyProposalMu.Unlock()
	if err != nil || store.DismissProposal(input.ProposalID) != nil {
		return OperationResult{}, errors.New("tidy proposal is unavailable")
	}
	return OperationResult{Outcome: "dismissed", Summary: "Tidy-up proposal dismissed without changing REAPER."}, nil
}

func tidyStoreForHost(host HostContext) (*TidyArtifactStore, error) {
	projectRoot, err := resolveTidyProjectRoot(host)
	if err != nil {
		return nil, err
	}
	return NewTidyArtifactStore(projectRoot)
}

func resolveTidyProjectRoot(host HostContext) (string, error) {
	if strings.TrimSpace(host.WorkspaceID) == "" || !validHostProject(host.ProjectEntry) {
		return "", errors.New("tidy host context is invalid")
	}
	projectEntry := filepath.Clean(host.ProjectEntry)
	entryInfo, err := os.Lstat(projectEntry) // #nosec G304 -- host-injected authoritative project entry
	if err != nil || !entryInfo.Mode().IsRegular() || entryInfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("tidy project entry is invalid")
	}
	projectRoot := filepath.Dir(projectEntry)
	rootInfo, err := os.Lstat(projectRoot) // #nosec G304 -- parent of host-injected authoritative project entry
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("tidy project root is invalid")
	}
	if strings.TrimSpace(host.WorkspaceRoot) != "" {
		workspaceRoot := filepath.Clean(host.WorkspaceRoot)
		if !filepath.IsAbs(workspaceRoot) {
			return "", errors.New("tidy workspace root is invalid")
		}
		workspaceInfo, err := os.Lstat(workspaceRoot) // #nosec G304 -- host-injected authorized workspace root
		if err != nil || !workspaceInfo.IsDir() || workspaceInfo.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("tidy workspace root is invalid")
		}
		relative, err := filepath.Rel(workspaceRoot, projectRoot)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return "", errors.New("tidy project is outside the workspace")
		}
	}
	return projectRoot, nil
}
