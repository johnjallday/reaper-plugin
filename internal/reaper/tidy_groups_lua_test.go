package reaper

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func (l *tidyLua) add(tracks ...string) {
	for _, track := range tracks {
		l.do("add{%s}", track)
	}
}

// tidyRowNamed finds the row of a track or group in the panel's first page.
func tidyRowNamed(t *testing.T, view TidyProposalView, rowType, name string) TidyRowView {
	t.Helper()
	for _, row := range view.Rows {
		if row.Type == rowType && row.Name == name {
			return row
		}
	}
	t.Fatalf("no %s row %q in %+v", rowType, name, view.Rows)
	return TidyRowView{}
}

func TestTidyLuaMakesANewGroupInOneUndo(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Vox"`, `name="Kick", selected=true`, `name="Bass"`, `name="Snare"`)
	lua.do(`set_config("panlaw", "0.5")`)
	lua.do(`set_master("I_NCHAN", 4)`)
	before := lua.do("show()")
	survey, view := lua.survey()
	checkTidyOutput(t, "tidy.survey", survey)
	encoded, _ := json.Marshal(survey)
	for _, name := range []string{"Kick", "Snare", "Drums"} {
		if strings.Contains(string(encoded), name) {
			t.Fatalf("the assistant's answer names %q: %s", name, encoded)
		}
	}
	group := view.Rows[0]
	if group.Type != TidyRowGroup || group.Name != "Drums" || group.GroupPlace != 0 || !strings.Contains(group.Reason, `"Kick", "Snare"`) {
		t.Fatalf("group row = %+v", group)
	}
	if snare := tidyRowNamed(t, view, TidyRowTrack, "Snare"); !snare.Joins || !strings.Contains(snare.Reason, `Joins the new group "Drums"`) {
		t.Fatalf("Snare = %+v", snare)
	}

	// Without the group row an apply does what it did before there were groups.
	lua.apply(survey.ProposalID, "2-5", 4)
	lua.wantTracks("Kick*!, Snare*, Bass*, Vox*")
	lua.do("undo()")
	lua.do("touch()")
	lua.wantTracks(before)

	survey, _ = lua.survey()
	result := lua.apply(survey.ProposalID, "1-5", 5)
	checkTidyOutput(t, "tidy.apply_selection", result)
	if result.Outcome != TidyReportOutcomeApplied || result.AppliedCount != 5 || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Drums*, Drums/Kick*!, Drums/Snare*, Bass*, Vox*")
	if law, channels := lua.do(`track_value("Drums", "D_PANLAW")`), lua.do(`track_value("Drums", "I_NCHAN")`); law != "1" || channels != "4.0" {
		t.Fatalf("the new group has pan law %s and %s channels", law, channels)
	}
	if again, _ := lua.survey(); !again.AlreadyTidy {
		t.Fatalf("a second survey = %+v", again)
	}
	lua.do("undo()")
	lua.wantTracks(before)
}

func TestTidyLuaUntickedTrackStaysOutOfItsGroup(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Kick"`, `name="Snare"`, `name="Tom"`)
	survey, _ := lua.survey()
	if result := lua.apply(survey.ProposalID, "1-2,4", 3); result.AppliedCount != 3 {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Drums*, Drums/Kick*, Drums/Tom*, Snare")

	// One track is not enough for a new group. The rest of the apply goes on.
	lua.do("undo()")
	lua.do("touch()")
	survey, _ = lua.survey()
	result := lua.apply(survey.ProposalID, "1-2", 2)
	if result.AppliedCount != 1 || result.SkippedCount != 1 || !strings.Contains(result.SkippedReasons[0].Reason, "Fewer than two") {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Kick*, Snare, Tom")
}

func TestTidyLuaPutsTracksInTheGroupsThatAreThere(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Snare"`, `name="Guitars", depth=1`, `name="Kick", depth=-1`, `name="Drums", depth=1`, `name="Tom", depth=-1`)
	before := lua.do("show()")
	survey, view := lua.survey()
	if group := tidyRowNamed(t, view, TidyRowGroup, "Drums"); group.GroupPlace != 4 || !strings.Contains(group.Reason, `"Snare", "Kick" from "Guitars"`) {
		t.Fatalf("group row = %+v", group)
	}
	count := survey.ItemCount
	if result := lua.apply(survey.ProposalID, fmt.Sprintf("1-%d", count), count); result.AppliedCount != count || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	// Guitars stays, without a track in it.
	lua.wantTracks("Drums*, Drums/Tom*, Drums/Snare*, Drums/Kick*, Guitars*")
	lua.do("undo()")
	lua.wantTracks(before)
}

func TestTidyLuaLeavesAloneWhatWouldChangeTheSound(t *testing.T) {
	tests := map[string]string{
		"effect": `"effect", "VST: ReaComp"`, "input_effect": `"input_effects", 1`, "fader": `"D_VOL", 0.5`,
		"pan": `"D_PAN", -0.2`, "width": `"D_WIDTH", 0.5`, "mute": `"B_MUTE", 1`, "phase": `"B_PHASE", 1`,
		"solo_defeat": `"B_SOLO_DEFEAT", 1`, "master_send": `"B_MAINSEND", 0`, "send": `"sends", 1`,
		"hardware_output": `"outputs", 1`, "envelope": `"envelopes", 1`, "vca": `"vca", 40`,
		"pan_mode": `"I_PANMODE", 1`, "pan_law": `"D_PANLAW", 0.5`,
	}
	for change := range tidySoundChanges {
		if tests[change] == "" && change != "solo" {
			t.Errorf("no case for %q", change)
		}
	}
	lua := startTidyLua(t)
	for change, set := range tests {
		t.Run(change, func(t *testing.T) {
			lua.do("clear()")
			lua.add(`name="Guitars", depth=1`, `name="Gtr L", depth=-1`, `name="Gtr R"`)
			// A change that was there at the survey.
			lua.do(`set_track("Guitars", %s)`, set)
			survey, view := lua.survey()
			row := tidyRowNamed(t, view, TidyRowTrack, "Gtr R")
			words := tidySoundChanges[change]
			if change == "effect" {
				words = `has the effect "VST: ReaComp"`
			}
			if row.Joins || view.Rows[0].Type == TidyRowGroup || !strings.Contains(row.Reason, tidyLeftAloneWords+` The group "Guitars" `+words) {
				t.Fatalf("row = %+v", row)
			}
			if !strings.Contains(survey.Summary, "1 track(s) stay out of their group") {
				t.Fatalf("summary = %q", survey.Summary)
			}

			// The same change after the survey, with the apply as the only guard.
			lua.do("clear()")
			lua.add(`name="Guitars", depth=1`, `name="Gtr L", depth=-1`, `name="Gtr R"`)
			survey, _ = lua.survey()
			lua.do(`set_track("Guitars", %s)`, set)
			result := lua.apply(survey.ProposalID, "1-4", 4)
			if result.AppliedCount != 3 || result.SkippedCount != 1 || !strings.Contains(result.SkippedReasons[0].Reason, "now changes the sound") {
				t.Fatalf("result = %+v", result)
			}
			lua.wantTracks("Guitars*, Guitars/Gtr L*, Gtr R*")
		})
	}
}

func TestTidyLuaChecksTheGroupThatATrackLeaves(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Guitars", depth=1`, `name="Kick", depth=-1`, `name="Drums", depth=1`, `name="Snare", depth=-1`)
	lua.do(`set_track("Guitars", "effect", "VST: ReaComp")`)
	_, view := lua.survey()
	if row := tidyRowNamed(t, view, TidyRowTrack, "Kick"); row.Joins || !strings.Contains(row.Reason, `The group "Guitars" has the effect`) {
		t.Fatalf("row = %+v", row)
	}
}

func TestTidyLuaSoloAndChannels(t *testing.T) {
	lua := startTidyLua(t)
	fill := func() {
		lua.do("clear()")
		lua.add(`name="Drums", depth=1`, `name="Kick", depth=-1`, `name="Snare"`)
	}
	fill()
	lua.do(`set_track("Snare", "I_SOLO", 1)`)
	survey, view := lua.survey()
	if view.Rows[0].Type == TidyRowGroup || !strings.Contains(survey.Summary, tidySoloedNote) {
		t.Fatalf("soloed: %+v", survey)
	}

	fill()
	lua.do(`set_track("Snare", "B_SOLO_DEFEAT", 1)`)
	if _, view = lua.survey(); !strings.Contains(tidyRowNamed(t, view, TidyRowTrack, "Snare").Reason, "Solo defeat") {
		t.Fatalf("solo defeat: %+v", view.Rows)
	}

	// Four channels pass a group with two only when the master has two as well.
	fill()
	lua.do(`set_track("Snare", "I_NCHAN", 4)`)
	if _, view = lua.survey(); view.Rows[0].Type != TidyRowGroup {
		t.Fatalf("a stereo master: %+v", view.Rows)
	}
	lua.do(`set_master("I_NCHAN", 4)`)
	if _, view = lua.survey(); view.Rows[0].Type == TidyRowGroup || !strings.Contains(tidyRowNamed(t, view, TidyRowTrack, "Snare").Reason, "more than two channels") {
		t.Fatalf("a wide master: %+v", view.Rows)
	}
	lua.do(`set_master("I_NCHAN", 2)`)

	for name, change := range map[string]string{
		"A track is soloed": `"I_SOLO", 1`, "solo defeat on": `"B_SOLO_DEFEAT", 1`,
	} {
		fill()
		survey, _ = lua.survey()
		lua.do(`set_track("Snare", %s)`, change)
		result := lua.apply(survey.ProposalID, "1-4", 4)
		if result.SkippedCount != 1 || !strings.Contains(result.SkippedReasons[0].Reason, name) {
			t.Fatalf("%s: %+v", name, result)
		}
		lua.wantTracks("Drums*, Drums/Kick*, Snare*")
	}
}

// A group inside another feeds that one and not the master, so a wide track would
// lose the channels that the outer group gets.
func TestTidyLuaWideTrackStaysOutOfANarrowInnerGroup(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Band", depth=1, effect="VST: ReaComp", values={I_NCHAN=4}`, `name="Vox"`, `name="Kick", values={I_NCHAN=4}`,
		`name="Drums", depth=1`, `name="Snare", depth=-2`)
	_, view := lua.survey()
	if row := tidyRowNamed(t, view, TidyRowTrack, "Kick"); row.Joins || !strings.Contains(row.Reason, "the group around it") {
		t.Fatalf("Kick = %+v", row)
	}

	// The same after the survey: the track gets its channels only then.
	lua.do(`set_track("Kick", "I_NCHAN", 2)`)
	survey, view := lua.survey()
	if view.Rows[0].Type != TidyRowGroup {
		t.Fatalf("rows = %+v", view.Rows)
	}
	lua.do(`set_track("Kick", "I_NCHAN", 4)`)
	result := lua.apply(survey.ProposalID, fmt.Sprintf("1-%d", survey.ItemCount), survey.ItemCount)
	if result.SkippedCount == 0 || !strings.Contains(result.SkippedReasons[0].Reason, "more channels") {
		t.Fatalf("result = %+v", result)
	}
}

func TestTidyLuaCountsAnUnreadableVCAAsAChange(t *testing.T) {
	lua := startTidyLua(t)
	lua.do(`drop_api("GetSetTrackGroupMembershipEx")`)
	lua.add(`name="Drums", depth=1, vca=40`, `name="Kick", depth=-1`, `name="Snare"`)
	_, view := lua.survey()
	if row := tidyRowNamed(t, view, TidyRowTrack, "Snare"); row.Joins || !strings.Contains(row.Reason, tidySoundChanges["vca"]) {
		t.Fatalf("Snare = %+v", row)
	}
}

func TestTidyLuaTidyProjectStillSaysWhatIsLeftAlone(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Guitars", depth=1, effect="VST: ReaComp"`, `name="Gtr L", depth=-1`, `name="Gtr R"`)
	survey, _ := lua.survey()
	lua.apply(survey.ProposalID, "1-3", 3)
	survey, view := lua.survey()
	checkTidyOutput(t, "tidy.proposal.read", view)
	if !survey.AlreadyTidy || survey.ItemCount != 0 || len(view.Rows) != 1 || view.Rows[0].Name != "Gtr R" || view.Rows[0].Selectable ||
		!strings.Contains(view.Rows[0].Reason, `has the effect "VST: ReaComp"`) {
		t.Fatalf("survey = %+v, rows = %+v", survey, view.Rows)
	}
}

func TestTidyLuaRenamedTrackWithNothingToTickKeepsItsSlot(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Kick"`, `name="Bass"`, `name="Snare"`, `name="Vox"`)
	survey, _ := lua.survey()
	lua.apply(survey.ProposalID, "3-5", 3) // Kick, Bass and Snare: colors and places.
	lua.do("clear()")
	lua.add(`name="Vox"`, `name="Bass"`, `name="Kick"`, `name="Snare"`)
	survey, _ = lua.survey()
	lua.do(`rename("Bass", "Mystery")`)
	result := lua.apply(survey.ProposalID, fmt.Sprintf("1-%d", survey.ItemCount), survey.ItemCount)
	if result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Drums*, Drums/Kick*, Drums/Snare*, Mystery, Vox*")
}

func TestTidyLuaPanLawOfTheProject(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Drums", depth=1`, `name="Kick", depth=-1`, `name="Snare"`)
	for _, test := range []struct {
		law, mode, flags string
		offered          bool
	}{
		{"1", "3", "0", true}, {"0.5", "3", "3", false}, {"1.41421356", "3", "3", true},
		{"1.41421356", "3", "0", false}, {"1.41421356", "5", "3", false},
	} {
		lua.do(`set_config("panlaw", %q)`, test.law)
		lua.do(`set_config("panmode", %q)`, test.mode)
		lua.do(`set_config("panlawflags", %q)`, test.flags)
		if _, view := lua.survey(); (view.Rows[0].Type == TidyRowGroup) != test.offered {
			t.Errorf("%+v: first row = %+v", test, view.Rows[0])
		}
	}
}

func TestTidyLuaSaysWhyATrackStays(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Drums", depth=1`, `name="Kick", depth=-1`, `name="Drums B", depth=1`, `name="Snare", depth=-1`, `name="Tom"`)
	survey, view := lua.survey()
	if row := tidyRowNamed(t, view, TidyRowTrack, "Tom"); row.Joins || !strings.Contains(row.Reason, `both "Drums" and "Drums B"`) {
		t.Fatalf("Tom = %+v", row)
	}
	if strings.Contains(survey.Summary, "Drums") {
		t.Fatalf("summary = %q", survey.Summary)
	}

	lua.do("clear()")
	lua.add(`name="Drums", depth=1`, `name="Kick", depth=-1`, `name="Guitars", depth=1`, `name="Amps", depth=1`, `name="Gtr"`, `name="Snare", depth=-2`)
	if _, view = lua.survey(); !strings.Contains(tidyRowNamed(t, view, TidyRowTrack, "Snare").Reason, "more than one group deep") {
		t.Fatalf("rows = %+v", view.Rows)
	}
}

// A song with colors that fit already, so that places and groups are all there is
// to do. Every ticked row is carried out, also the vocal's, which only makes way.
func TestTidyLuaAcceptanceDemo(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Vox Low"`, `name="Kick"`, `name="Snare"`, `name="Tom"`, `name="Hat"`, `name="Ride Drum"`,
		`name="Vocals", depth=1`, `name="Vox", depth=-1`, `name="Guitars", depth=1, effect="VST: ReaComp"`, `name="Gtr L", depth=-1`, `name="Gtr R"`)
	survey, view := lua.survey()
	count := survey.ItemCount
	lua.apply(survey.ProposalID, fmt.Sprintf("3-%d", count), count-2)
	survey, view = lua.survey()
	drums, vocals := view.Rows[0], view.Rows[1]
	if drums.Name != "Drums" || drums.GroupPlace != 0 || !strings.HasPrefix(drums.Reason, "5 loose") || vocals.Name != "Vocals" || vocals.GroupPlace == 0 {
		t.Fatalf("groups = %+v, %+v", drums, vocals)
	}
	if row := tidyRowNamed(t, view, TidyRowTrack, "Gtr R"); row.Selectable || !strings.Contains(row.Reason, `would change the sound. The group "Guitars" has the effect "VST: ReaComp"`) {
		t.Fatalf("Gtr R = %+v", row)
	}
	before := lua.do("show()")
	// The drums group and its five tracks.
	result := lua.apply(survey.ProposalID, "1,3-7", 6)
	if result.AppliedCount != 6 || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Drums*, Drums/Kick*, Drums/Snare*, Drums/Tom*, Drums/Hat*, Drums/Ride Drum*, Guitars*, Guitars/Gtr L*, Gtr R*, Vox Low*, Vocals*, Vocals/Vox*")
	lua.do("undo()")
	lua.do("touch()")
	lua.wantTracks(before)

	survey, _ = lua.survey()
	lua.do(`set_track("Vocals", "effect", "VST: ReaEQ")`)
	result = lua.apply(survey.ProposalID, "2,8", 2)
	if result.AppliedCount != 0 || result.SkippedCount != 2 || !strings.Contains(result.SkippedReasons[0].Reason, "now changes the sound") ||
		result.SkippedReasons[1].Reason != "Its group was skipped" {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks(before)
}

func TestTidyLuaReportsATrackThatMakesWayForANewGroup(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Vox"`, `name="Kick"`, `name="Snare"`)
	survey, _ := lua.survey()
	lua.apply(survey.ProposalID, "2-4", 3)
	lua.do("drag_first_to_end()")
	lua.do("drag_first_to_end()")
	survey, _ = lua.survey()
	if result := lua.apply(survey.ProposalID, "1-4", 4); result.AppliedCount != 4 {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Drums*, Drums/Kick*, Drums/Snare*, Vox*")
}

// When one of a group's tracks changed, the whole group is left as it is, and so
// is one that REAPER would have half made.
func TestTidyLuaNeverHalfMakesAGroup(t *testing.T) {
	lua := startTidyLua(t)
	lua.add(`name="Kick"`, `name="Snare"`, `name="Tom"`)
	survey, _ := lua.survey()
	lua.do(`rename("Tom", "Shaker")`)
	result := lua.apply(survey.ProposalID, "1-4", 4)
	if result.AppliedCount != 2 || result.SkippedCount != 2 || !strings.Contains(result.SkippedReasons[0].Reason, "renamed") {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Kick*, Snare*, Shaker")

	lua.do("clear()")
	lua.add(`name="Kick"`, `name="Snare"`)
	lua.do(`set_new_track("B_MUTE", 1)`)
	survey, _ = lua.survey()
	result = lua.apply(survey.ProposalID, "1-3", 3)
	checkTidyOutput(t, "tidy.apply_selection", result)
	if result.OrderStatus != TidyApplyStatusFailed || result.UndoSummary != TidyUndoSentence {
		t.Fatalf("result = %+v", result)
	}
	lua.do("undo()")
	lua.wantTracks("Kick, Snare")
}

// The applier checks every place and group against the plan by itself, so an
// "applied" on random projects says that Go and REAPER's moves agree.
func TestTidyLuaRandomProjects(t *testing.T) {
	lua := startTidyLua(t)
	random := rand.New(rand.NewSource(7)) // #nosec G404 -- a repeatable test, not a secret
	names := []string{"Kick", "Snare", "Bass", "Gtr", "Vox", "Mystery"}
	groups := []string{"Drums", "Guitars", "Vocals", "Stuff"}
	grouped := 0
	for round := range 40 {
		lua.do("clear()")
		open := 0
		for number := range 2 + random.Intn(14) {
			if open < 2 && random.Intn(5) == 0 {
				lua.do(`add{name="%s %d", depth=1}`, groups[random.Intn(len(groups))], number)
				open++
				continue
			}
			depth := -random.Intn(open + 1)
			open += depth
			lua.do(`add{name="%s %d", depth=%d}`, names[random.Intn(len(names))], number, depth)
		}
		lua.do(`add{name="Last", depth=%d}`, -open)
		before := lua.do("show()")
		survey, view := lua.survey()
		if survey.AlreadyTidy {
			continue
		}
		var rows []string
		for number, row := range tidySelectableRows(view) {
			if row.Type == TidyRowGroup || row.GroupOnly || random.Intn(6) > 0 {
				rows = append(rows, fmt.Sprint(number+1))
			}
		}
		if len(rows) == 0 {
			continue
		}
		result := lua.apply(survey.ProposalID, strings.Join(rows, ","), len(rows))
		if result.FailedCount != 0 || result.OrderStatus == TidyApplyStatusFailed || result.OrderStatus == TidyApplyStatusSkipped {
			t.Fatalf("round %d: %s\nrows %v: %+v", round, before, rows, result)
		}
		if view.Rows[0].Type == TidyRowGroup && result.OrderStatus == TidyApplyStatusApplied {
			grouped++
		}
		if result.AppliedCount > 0 {
			lua.do("undo()")
			lua.wantTracks(before)
		}
	}
	if grouped < 10 {
		t.Fatalf("only %d of the projects had a group to make", grouped)
	}
}

func tidySelectableRows(view TidyProposalView) []TidyRowView {
	var rows []TidyRowView
	for _, row := range view.Rows {
		if row.Selectable {
			rows = append(rows, row)
		}
	}
	return rows
}

func TestTidyLuaThreeHundredTracksInGroups(t *testing.T) {
	lua := startTidyLua(t)
	for number := 1; number <= 300; number++ {
		lua.do(`add{name="%s %d"}`, []string{"Vox", "Gtr", "Kick"}[number%3], number)
	}
	survey, _ := lua.survey()
	result := lua.apply(survey.ProposalID, "1-303", 303)
	if result.AppliedCount != 303 || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	if again, _ := lua.survey(); !again.AlreadyTidy || again.TrackCount != 303 {
		t.Fatalf("a second survey = %+v", again)
	}
}
