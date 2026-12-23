package reaper

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func tidyGroupState(tracks ...TidyInspectedTrack) TidyInspectedState {
	for index := range tracks {
		tracks[index].GUID = fmt.Sprintf("{%08X-0000-4000-8000-000000000000}", index+1)
		tracks[index].Index = index
	}
	return TidyInspectedState{
		SchemaVersion: TidySchemaVersion, Tracks: tracks,
		Project: TidyInspectedProject{Name: "Song", Path: "/tmp/song.RPP", MasterChannels: 2},
	}
}

func surveyTidyGroups(t *testing.T, state TidyInspectedState) TidySurveyProposal {
	t.Helper()
	conventions, err := ParseTidyConventions(DefaultTidyConventions())
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := GenerateTidySurvey(state, conventions, "groups", "")
	if err != nil {
		t.Fatal(err)
	}
	return proposal
}

func TestTidyGroupRowsOfAProject(t *testing.T) {
	proposal := surveyTidyGroups(t, tidyGroupState(
		TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Snare"},
		TidyInspectedTrack{Name: "Guitars", FolderDepth: 1, SoundChanges: []string{"effect", "fader"}, Effect: "VST: ReaComp"},
		TidyInspectedTrack{Name: "Gtr L", FolderDepth: -1}, TidyInspectedTrack{Name: "Gtr R"},
		TidyInspectedTrack{Name: "Vox"},
		TidyInspectedTrack{Name: "Drum Bus"}, TidyInspectedTrack{Name: "Reverb Bus"}, TidyInspectedTrack{Name: "FX Bus"},
	))
	if proposal.GroupCount != 1 || proposal.LeftAloneCount != 1 {
		t.Fatalf("groups = %d, left alone = %d", proposal.GroupCount, proposal.LeftAloneCount)
	}
	rows := proposal.Rows
	if rows[0].Type != TidyRowGroup || rows[0].Name != "Drums" || rows[1].Type != TidyRowTrack {
		t.Fatalf("rows = %+v", rows[:2])
	}
	for _, row := range rows {
		if row.Name == "Gtr R" {
			if want := tidyLeftAloneWords + ` The group "Guitars" has the effect "VST: ReaComp" and has its fader away from 0 dB.`; !strings.HasSuffix(row.Reason, want) {
				t.Errorf("Gtr R = %q", row.Reason)
			}
		}
		// One loose vocal makes no group, and buses never do.
		if row.Joins && row.Kind != "drums" {
			t.Errorf("%s joins a group", row.Name)
		}
	}
}

func TestTidyGroupReasonStaysShort(t *testing.T) {
	var tracks []TidyInspectedTrack
	for number := range 200 {
		tracks = append(tracks, TidyInspectedTrack{Name: fmt.Sprintf("Vox %d %s", number, strings.Repeat("é", 100))})
	}
	reason := surveyTidyGroups(t, tidyGroupState(tracks...)).Rows[0].Reason
	if len(reason) > maxTidyReasonBytes || !strings.Contains(reason, "more.") {
		t.Fatalf("%d bytes: %s", len(reason), reason)
	}
}

// A track with nothing to tick that was renamed since the survey is no longer the
// kind the survey saw, so making a group leaves it in its slot.
func TestTidyOrderLeavesARenamedIdleTrackInItsSlot(t *testing.T) {
	color := TidyRGB{Red: 1}
	row := func(number int, kind string, order int, joins bool) TidyProposalRow {
		row := TidyProposalRow{
			Type: TidyRowTrack, TrackGUID: fmt.Sprintf("{%08X-0000-4000-8000-000000000000}", number), Kind: kind, KindOrder: order,
			Place: number, NewPlace: number, Joins: joins, GroupOnly: joins, Reason: "x",
		}
		if joins {
			row.ItemID = fmt.Sprintf("track-%d", number)
		}
		return row
	}
	rows := []TidyProposalRow{
		{ItemID: "group-drums", Type: TidyRowGroup, Kind: "drums", KindOrder: 1, NewColor: &color, Reason: "x"},
		row(1, "drums", 1, true), row(2, "vocals", 5, false), row(3, "bass", 2, false), row(4, "drums", 1, true),
	}
	ticked := map[string]bool{"group-drums": true, "track-1": true, "track-4": true}
	last := func(renamed map[string]bool) string {
		order := tidyOrderForRows(rows, ticked, renamed)
		return order.Proposed[len(order.Proposed)-1]
	}
	if got := last(nil); got != rows[2].TrackGUID {
		t.Fatalf("the vocal is not last: %s", got)
	}
	if got := last(map[string]bool{rows[3].TrackGUID: true}); got != rows[3].TrackGUID {
		t.Fatalf("the renamed bass left its slot: %s", got)
	}
}

func TestTidyGoesWithoutGroupsWhenTheListWouldBeTooLong(t *testing.T) {
	tracks := make([]TidyInspectedTrack, maxTidyPlanItems)
	for index := range tracks {
		tracks[index].Name = fmt.Sprintf("%s %d", []string{"Kick", "Vox"}[index%2], index)
	}
	proposal := surveyTidyGroups(t, tidyGroupState(tracks...))
	if len(proposal.Rows) != maxTidyPlanItems || proposal.GroupCount != 0 || !strings.Contains(proposal.ConventionsNote, "too many tracks") {
		t.Fatalf("%d rows, %d groups, note %q", len(proposal.Rows), proposal.GroupCount, proposal.ConventionsNote)
	}
}

func TestTidyReportSaysWhichTracksWentIntoAGroup(t *testing.T) {
	proposal := surveyTidyGroups(t, tidyGroupState(TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Snare"}))
	stored := TidyStoredProposal{Record: TidyProposalRecord{Rows: proposal.Rows}}
	record := TidyApplyReportRecord{ProposalID: "groups", Order: &TidyApplyOrder{Status: TidyApplyStatusApplied}}
	for _, item := range proposal.Plan.Items {
		record.Items = append(record.Items, TidyApplyResultItem{ID: item.ID, Verb: item.Verb, Status: TidyApplyStatusApplied})
	}
	if report := renderTidyApplyReport(stored, record); strings.Count(report, `put in the group "Drums"`) != 2 {
		t.Fatal(report)
	}
	record.Items[0].Status = TidyApplyStatusSkipped
	if report := renderTidyApplyReport(stored, record); strings.Contains(report, "put in the group") {
		t.Fatal(report)
	}
}

// tidyGroupPlanSlips are changes to the example plan that would do more than its
// rows say. Go refuses each one, and so does the applier.
var tidyGroupPlanSlips = map[string]func(plan *TidyEditPlan){
	"a group item the order does not know": func(plan *TidyEditPlan) { plan.TrackOrder.Groups = []string{"group-bass"} },
	"a group made twice":                   func(plan *TidyEditPlan) { plan.TrackOrder.Groups = []string{"group-drums", "group-drums"} },
	"a group changed by no item":           func(plan *TidyEditPlan) { plan.TrackOrder.Groups = []string{} },
	"a new group with one track":           func(plan *TidyEditPlan) { plan.Items[0].Payload.Tracks = plan.Items[0].Payload.Tracks[:1] },
	"a track that is not ticked":           func(plan *TidyEditPlan) { plan.TrackOrder.Movable = plan.TrackOrder.Movable[:2] },
	"a track twice in a group": func(plan *TidyEditPlan) {
		plan.Items[0].Payload.Tracks = append(plan.Items[0].Payload.Tracks, plan.Items[0].Payload.Tracks[0])
	},
	"a track the project does not have": func(plan *TidyEditPlan) {
		plan.Items[0].Payload.Tracks = append(plan.Items[0].Payload.Tracks, "{AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA}")
	},
	"a third track in the order of the group": func(plan *TidyEditPlan) {
		order := plan.TrackOrder.Proposed
		plan.TrackOrder.Proposed = []string{order[0], order[1], order[3], order[2]}
	},
	"the group behind its tracks": func(plan *TidyEditPlan) {
		order := plan.TrackOrder.Proposed
		plan.TrackOrder.Proposed = []string{order[1], order[2], order[0], order[3]}
	},
	"a group left out of the order": func(plan *TidyEditPlan) { plan.TrackOrder.Proposed = plan.TrackOrder.Proposed[1:] },
	"a track out of a group into a new one": func(plan *TidyEditPlan) {
		plan.TrackOrder.Current[0].FolderDepth, plan.TrackOrder.Current[1].FolderDepth = 1, -1
	},
	"a group in a group": func(plan *TidyEditPlan) {
		plan.TrackOrder.Current[1].FolderDepth, plan.TrackOrder.Current[2].FolderDepth = 1, -1
	},
	"a track taken for a group": func(plan *TidyEditPlan) {
		name := "Vox 2"
		plan.Items[0].Target = TidyPlanTarget{TrackGUID: plan.TrackOrder.Current[0].GUID, SnapshotName: &name}
		plan.Items[0].Payload.NewName, plan.Items[0].Payload.Color = nil, nil
		plan.TrackOrder.Proposed = plan.TrackOrder.Proposed[1:]
		slices.Reverse(plan.TrackOrder.Proposed)
	},
	"a new group without a color": func(plan *TidyEditPlan) { plan.Items[0].Payload.Color = nil },
	"a group item that moves":     func(plan *TidyEditPlan) { plan.Items[0].Payload.Move = true },
}

func tidyGroupPlanExample(t *testing.T) TidyEditPlan {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "reaper-project-tidy", "schema", "examples", "edit-plan-v3.json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := DecodeTidyEditPlan(data)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestTidyPlanRefusesAGroupBeyondItsRow(t *testing.T) {
	for name, slip := range tidyGroupPlanSlips {
		plan := tidyGroupPlanExample(t)
		slip(&plan)
		if plan.Validate() == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestTidyLuaRefusesAGroupBeyondItsRow(t *testing.T) {
	lua := startTidyLua(t)
	root := filepath.Join(filepath.Dir(lua.runner), ".ori-reaper")
	applier := filepath.Join(root, "applier.lua")
	if err := os.WriteFile(applier, []byte(canonicalTidyApplierLua), 0o600); err != nil {
		t.Fatal(err)
	}
	try := func(plan TidyEditPlan) string {
		data, err := json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "plan.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		return lua.do("refusal(%q)", applier)
	}
	const otherProject = "open project does not match"
	if refusal := try(tidyGroupPlanExample(t)); !strings.Contains(refusal, otherProject) {
		t.Fatalf("the example plan: %s", refusal)
	}
	for name, slip := range tidyGroupPlanSlips {
		plan := tidyGroupPlanExample(t)
		slip(&plan)
		if refusal := try(plan); !strings.HasPrefix(refusal, "tidy applier:") || strings.Contains(refusal, otherProject) {
			t.Errorf("%s: %s", name, refusal)
		}
	}
}

// 0.16.0 saved the same files with schema 2. An open proposal is out of date, and
// a report still shows.
func TestTidyServiceShowsAProposalWithoutGroupsAsOutdated(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "Song.rpp")
	if err := os.WriteFile(project, []byte("<REAPER_PROJECT\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewTidyArtifactStore(root)
	if err != nil {
		t.Fatal(err)
	}
	conventions, _ := ParseTidyConventions(DefaultTidyConventions())
	created := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for number, id := range []string{"v2-applied", "v2-open"} {
		proposal, err := GenerateTidySurvey(messyTidySurveyState(), conventions, id, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.WriteProposal(proposal, created.Add(time.Duration(number)*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if number > 0 {
			continue
		}
		stored, err := store.ReadProposal(id)
		if err != nil {
			t.Fatal(err)
		}
		items := make([]TidyApplyResultItem, len(stored.Plan.Items))
		for index, item := range stored.Plan.Items {
			items[index] = TidyApplyResultItem{ID: item.ID, Verb: item.Verb, Status: TidyApplyStatusApplied}
		}
		if _, err := store.WriteApplyReport(id, TidyApplyResult{
			SchemaVersion: TidySchemaVersion, PlanID: id, ProjectChangeCountAfter: 1,
			Order: TidyApplyOrder{Status: TidyApplyStatusApplied}, Items: items,
		}, created.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(root, "tidy", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("files = %v, %v", files, err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		older := strings.Replace(strings.Replace(string(data), `"schema_version": 3`, `"schema_version": 2`, 1), `"schema_version":3`, `"schema_version":2`, 1)
		if older == string(data) {
			t.Fatalf("%s has no schema version", path)
		}
		if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	host := HostContext{WorkspaceID: "workspace-a", WorkspaceRoot: root, ProjectEntry: project}
	view, err := (&Service{}).ReadTidyProposal(host, TidyProposalReadInput{})
	if err != nil || view.State != TidyStateOutdated || len(view.Rows) != 0 || view.LastReport == nil || view.LastReport.AppliedCount == 0 {
		t.Fatalf("view = %+v, %v", view, err)
	}
}
