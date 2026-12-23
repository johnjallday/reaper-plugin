package reaper

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTidyServiceProjectsLatestProposalWithoutPathsOrRawPlan(t *testing.T) {
	host, store := tidyServiceFixture(t)
	service := &Service{}
	status, err := service.TidyStatus(host)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != TidyProposalStatusOpen || !status.HasOpenProposal || status.ProposalID != "surface-001" || status.ItemCount == 0 {
		t.Fatalf("status = %+v", status)
	}
	view, err := service.ReadTidyProposal(host, TidyProposalReadInput{})
	if err != nil {
		t.Fatal(err)
	}
	if view.ProposalID != "surface-001" || !view.HasOpenProposal || len(view.Rows) != view.TotalRows || view.TotalRows != status.ItemCount+view.UnplacedCount {
		t.Fatalf("view = %+v", view)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), host.WorkspaceRoot) || strings.Contains(string(encoded), "plan_file") || strings.Contains(string(encoded), "track_guid") {
		t.Fatalf("public tidy projection exposed private path/raw plan: %s", encoded)
	}

	dismissed, err := service.DismissTidyProposal(host, TidyProposalActionInput{ProposalID: "surface-001"})
	if err != nil || dismissed.Outcome != "dismissed" || !strings.Contains(dismissed.Summary, "without changing REAPER") {
		t.Fatalf("dismiss = %+v, %v", dismissed, err)
	}
	status, err = service.TidyStatus(host)
	if err != nil || status.HasOpenProposal || status.State != TidyProposalStatusDismissed {
		t.Fatalf("dismissed status = %+v, %v", status, err)
	}

	stored, err := store.ReadProposal("surface-001")
	if err != nil || stored.Plan == nil {
		t.Fatalf("private artifact plan missing: %+v, %v", stored, err)
	}
}

func TestTidyServiceProjectsLastReportAndFreshSurveyRecommendation(t *testing.T) {
	host, store := tidyServiceFixture(t)
	stored, err := store.ReadProposal("surface-001")
	if err != nil {
		t.Fatal(err)
	}
	items := make([]TidyApplyResultItem, len(stored.Plan.Items))
	for index, item := range stored.Plan.Items {
		items[index] = TidyApplyResultItem{ID: item.ID, Verb: item.Verb, Status: TidyApplyStatusSkipped, Reason: "snapshot changed"}
	}
	result := TidyApplyResult{
		SchemaVersion: TidySchemaVersion, PlanID: stored.Plan.PlanID,
		ProjectChangeCountBefore: 20, ProjectChangeCountAfter: 20,
		Order: TidyApplyOrder{Status: TidyApplyStatusSkipped, Reason: "The track order changed"}, Items: items,
	}
	if _, err := store.WriteApplyReport("surface-001", result, time.Date(2026, 8, 28, 12, 1, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	service := &Service{}
	view, err := service.ReadTidyProposal(host, TidyProposalReadInput{})
	if err != nil || view.LastReport == nil || !view.LastReport.FreshSurveyRecommended ||
		view.LastReport.UndoSummary != "" || view.State != TidyProposalStatusApplySkipped {
		t.Fatalf("report view = %+v, %v", view, err)
	}
	status, err := service.TidyStatus(host)
	if err != nil || status.LastReportOutcome != TidyReportOutcomeFullySkipped || status.HasOpenProposal {
		t.Fatalf("report status = %+v, %v", status, err)
	}
}

func TestTidyServicePagesFitOneMessageToThePanel(t *testing.T) {
	host, store := tidyServiceFixture(t)
	conventions, _ := ParseTidyConventions(DefaultTidyConventions())
	state := messyTidySurveyState()
	state.Tracks = nil
	for index := range 300 {
		name := []string{"Vox", "Kick <&>", "Mystery"}[index%3] + strings.Repeat(" long", 60)
		state.Tracks = append(state.Tracks, TidyInspectedTrack{GUID: fmt.Sprintf("{%08X-0000-4000-8000-000000000000}", index), Index: index, Name: name})
	}
	proposal, err := GenerateTidySurvey(state, conventions, "surface-300", "")
	if err != nil {
		t.Fatal(err)
	}
	proposal.RulesID = tidyRulesIDFor(t, host)
	created := time.Date(2026, 8, 28, 13, 0, 0, 0, time.UTC)
	stored, err := store.WriteProposal(proposal, created)
	if err != nil {
		t.Fatal(err)
	}
	items := make([]TidyApplyResultItem, len(stored.Plan.Items))
	for index, item := range stored.Plan.Items {
		items[index] = TidyApplyResultItem{ID: item.ID, Verb: item.Verb, Status: TidyApplyStatusFailed, Error: strings.Repeat("é", 1000)}
	}
	if _, err := store.WriteApplyReport("surface-300", TidyApplyResult{
		SchemaVersion: TidySchemaVersion, PlanID: "surface-300",
		Order: TidyApplyOrder{Status: TidyApplyStatusFailed, Error: strings.Repeat("é", 1000)}, Items: items,
	}, created.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	read := 0
	for pages := 1; ; pages++ {
		view, err := (&Service{}).ReadTidyProposal(host, TidyProposalReadInput{ProposalID: "surface-300", Offset: read})
		if err != nil || len(view.Rows) == 0 || len(view.Rows) > 256 {
			t.Fatalf("page %d: %d rows, %v", pages, len(view.Rows), err)
		}
		checkTidyOutput(t, "tidy.proposal.read", view)
		if size := tidyEncodedSize(view); size > 60<<10 {
			t.Fatalf("page %d is %d bytes", pages, size)
		}
		if pages == 1 && len(view.LastReport.Items)+view.LastReport.NotListed != len(items) {
			t.Fatalf("report leaves rows uncounted: %d + %d", len(view.LastReport.Items), view.LastReport.NotListed)
		}
		if read += len(view.Rows); read == view.TotalRows {
			break
		}
	}
	if read < 300 {
		t.Fatalf("read %d rows", read)
	}
}

// 0.15.0 saved these two files. An open proposal of its is out of date, and its
// report still shows.
func TestTidyServiceShowsAnEarlierVersionsProposalAsOutdated(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Song.rpp")
	files := map[string]string{
		project: "<REAPER_PROJECT\n>\n",
		filepath.Join(root, "tidy", "proposal-old-1.state.json"): `{"schema_version":1,"proposal_id":"old-1","created_at":"2026-08-28T12:00:00Z","status":"applied","already_tidy":false,
			"plan_file":"plan-old-1.json","summary_file":"proposal-old-1.md","items":[{"item_id":"color-track-1","line":"Track \"Vox\"","reason":"vocals"}]}`,
		filepath.Join(root, "tidy", "proposal-old-1.md"): "# old\n",
		filepath.Join(root, "tidy", "report-old-1.state.json"): `{"schema_version":1,"proposal_id":"old-1","created_at":"2026-08-28T12:01:00Z","outcome":"applied",
			"result_file":"apply-result-old-1.json","markdown_file":"report-old-1.md","project_change_count_before":1,"project_change_count_after":2,
			"items":[{"id":"color-track-1","verb":"set_track_color","status":"applied"}]}`,
		filepath.Join(root, "tidy", "proposal-old-2.state.json"): `{"schema_version":1,"proposal_id":"old-2","created_at":"2026-08-28T13:00:00Z","status":"open","already_tidy":false,
			"plan_file":"plan-old-2.json","summary_file":"proposal-old-2.md","items":[{"item_id":"color-track-1","line":"Track \"Vox\"","reason":"vocals"}]}`,
		filepath.Join(root, "tidy", "proposal-old-2.md"): "# old\n",
	}
	if err := os.Mkdir(filepath.Join(root, "tidy"), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	host := HostContext{WorkspaceID: "workspace-a", WorkspaceRoot: root, ProjectEntry: project}
	service := &Service{}
	status, err := service.TidyStatus(host)
	checkTidyOutput(t, "tidy.status", status)
	if err != nil || status.State != TidyStateOutdated || status.HasOpenProposal {
		t.Fatalf("status = %+v, %v", status, err)
	}
	view, err := service.ReadTidyProposal(host, TidyProposalReadInput{})
	if err != nil || view.State != TidyStateOutdated || len(view.Rows) != 0 || view.LastReport == nil || view.LastReport.AppliedCount != 1 {
		t.Fatalf("view = %+v, %v", view, err)
	}

	// A new survey takes its place.
	store, _ := NewTidyArtifactStore(root)
	conventions, _ := ParseTidyConventions(DefaultTidyConventions())
	proposal, _ := GenerateTidySurvey(messyTidySurveyState(), conventions, "new-1", "")
	if _, err := store.WriteProposal(proposal, time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	old, err := store.ReadProposal("old-2")
	if err != nil || old.Record.Status != TidyProposalStatusSuperseded {
		t.Fatalf("old proposal = %+v, %v", old.Record, err)
	}
}

func TestTidyServiceReturnsNoneWithoutCreatingArtifactDirectory(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Song.rpp")
	if err := os.WriteFile(project, []byte("<REAPER_PROJECT\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := HostContext{WorkspaceID: "workspace-a", WorkspaceRoot: root, ProjectEntry: project}
	status, err := (&Service{}).TidyStatus(host)
	if err != nil || status.State != "none" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if _, err := os.Stat(filepath.Join(root, "tidy")); !os.IsNotExist(err) {
		t.Fatalf("read-only status created artifact state: %v", err)
	}
}

func TestTidyServiceRejectsTraversalSymlinksOversizeAndForeignRoots(t *testing.T) {
	host, _ := tidyServiceFixture(t)
	service := &Service{}
	if _, err := service.ReadTidyProposal(host, TidyProposalReadInput{ProposalID: "../surface-001"}); err == nil {
		t.Fatalf("traversal proposal ID was accepted")
	}

	foreignRoot := t.TempDir()
	foreign := host
	foreign.WorkspaceRoot = foreignRoot
	if _, err := service.TidyStatus(foreign); err == nil {
		t.Fatalf("project outside host workspace was accepted")
	}

	symlinkRoot := t.TempDir()
	symlinkProject := filepath.Join(symlinkRoot, "Song.rpp")
	if err := os.Symlink(host.ProjectEntry, symlinkProject); err != nil {
		t.Fatal(err)
	}
	if _, err := service.TidyStatus(HostContext{WorkspaceID: "workspace-b", WorkspaceRoot: symlinkRoot, ProjectEntry: symlinkProject}); err == nil {
		t.Fatalf("symlink project entry was accepted")
	}

	summary := filepath.Join(host.WorkspaceRoot, "tidy", tidySummaryFileName("surface-001"))
	if err := os.WriteFile(summary, []byte(strings.Repeat("x", maxTidyArtifactSummaryBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadTidyProposal(host, TidyProposalReadInput{ProposalID: "surface-001"}); err == nil {
		t.Fatalf("oversized proposal summary was accepted")
	}
}

func tidyServiceFixture(t *testing.T) (HostContext, *TidyArtifactStore) {
	t.Helper()
	root := t.TempDir()
	project := filepath.Join(root, "Song.rpp")
	if err := os.WriteFile(project, []byte("<REAPER_PROJECT\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewTidyArtifactStore(root)
	if err != nil {
		t.Fatal(err)
	}
	host := HostContext{WorkspaceID: "workspace-a", WorkspaceRoot: root, ProjectEntry: project, PluginDataRoot: filepath.Join(t.TempDir(), "data")}
	conventions, _ := ParseTidyConventions(DefaultTidyConventions())
	proposal, err := GenerateTidySurvey(messyTidySurveyState(), conventions, "surface-001", "")
	if err != nil {
		t.Fatal(err)
	}
	proposal.RulesID = tidyRulesIDFor(t, host)
	if _, err := store.WriteProposal(proposal, time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	return host, store
}

func tidyRulesIDFor(t *testing.T, host HostContext) string {
	t.Helper()
	rules, err := tidyRulesFor(host)
	if err != nil {
		t.Fatal(err)
	}
	return rules.id
}
