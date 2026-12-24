package reaper

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// tidyFixSong is a song with an open proposal, as a survey leaves it.
type tidyFixSong struct {
	t       *testing.T
	service *Service
	host    HostContext
	id      string
}

func surveyTidySong(t *testing.T, service *Service, host HostContext, id string, state TidyInspectedState) tidyFixSong {
	t.Helper()
	store, err := tidyStoreForHost(host)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := tidyRulesFor(host)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := GenerateTidySurvey(state, rules.conventions, id, rules.note)
	if err != nil {
		t.Fatal(err)
	}
	proposal.RulesID = rules.id
	if proposal.TracksID, err = store.WriteTracks(state); err != nil {
		t.Fatal(err)
	}
	if _, err := store.WriteProposal(proposal, time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	return tidyFixSong{t: t, service: service, host: host, id: id}
}

func newTidyFixSong(t *testing.T, tracks ...TidyInspectedTrack) tidyFixSong {
	t.Helper()
	return surveyTidySong(t, &Service{}, tidyRulesHost(t, "a.rpp"), "song-a", tidyGroupState(tracks...))
}

func (s tidyFixSong) view() TidyProposalView {
	s.t.Helper()
	view, err := s.service.ReadTidyProposal(s.host, TidyProposalReadInput{})
	if err != nil {
		s.t.Fatal(err)
	}
	checkTidyOutput(s.t, "tidy.proposal.read", view)
	return view
}

func (s tidyFixSong) row(name string) TidyRowView {
	s.t.Helper()
	for _, row := range s.view().Rows {
		if row.Type == TidyRowTrack && row.Name == name {
			return row
		}
	}
	s.t.Fatalf("no row for %q", name)
	return TidyRowView{}
}

func (s tidyFixSong) record() TidyProposalRecord {
	s.t.Helper()
	store, err := tidyStoreForHost(s.host)
	if err != nil {
		s.t.Fatal(err)
	}
	stored, err := store.ReadProposal(s.id)
	if err != nil {
		s.t.Fatal(err)
	}
	return stored.Record
}

// order lists the tracks as they would be with every row ticked but the groups.
func (s tidyFixSong) order() string {
	s.t.Helper()
	names := make([]string, 0)
	rows := s.record().Rows
	slices.SortFunc(rows, func(a, b TidyProposalRow) int { return a.NewPlace - b.NewPlace })
	for _, row := range rows {
		if row.Type == TidyRowTrack {
			names = append(names, row.Name)
		}
	}
	return strings.Join(names, ", ")
}

func (s tidyFixSong) fix(input TidyFixInput, want string) OperationResult {
	s.t.Helper()
	input.ProposalID, input.Revision = s.id, s.record().Revision
	if input.Fix == TidyFixMove && input.SelectedRows == "" {
		input.SelectedRows, input.SelectedCount = s.selection()
	}
	result, err := s.service.FixTidyProposal(s.host, input)
	if err != nil {
		s.t.Fatal(err)
	}
	checkTidyOutput(s.t, "tidy.proposal.fix", result)
	if result.Outcome != want {
		s.t.Fatalf("fix %+v = %+v, want %s", input, result, want)
	}
	return result
}

// selection ticks every row but the groups and the tracks in leave.
func (s tidyFixSong) selection(leave ...string) (rows string, count int) {
	s.t.Helper()
	var numbers []string
	number := 0
	for _, row := range s.view().Rows {
		if !row.Selectable {
			continue
		}
		number++
		if row.Type == TidyRowTrack && !slices.Contains(leave, row.Name) {
			numbers = append(numbers, fmt.Sprint(number))
		}
	}
	return strings.Join(numbers, ","), len(numbers)
}

func (s tidyFixSong) kind(name, kind string) {
	s.t.Helper()
	s.fix(TidyFixInput{Fix: TidyFixKind, Place: s.row(name).Place, Kind: kind}, TidyFixed)
}

func (s tidyFixSong) saveRule(input TidyRuleFromFixInput, want string) OperationResult {
	s.t.Helper()
	input.ProposalID, input.Revision = s.id, s.record().Revision
	result, err := s.service.SaveTidyFixAsRule(s.host, input)
	if err != nil {
		s.t.Fatal(err)
	}
	checkTidyOutput(s.t, "tidy.proposal.save_rule", result)
	if result.Outcome != want {
		s.t.Fatalf("save %+v = %+v, want %s", input, result, want)
	}
	return result
}

func TestTidyFixGivesATrackAKindAndTheProposalFollows(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Vox"}, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Bass DI"},
		TidyInspectedTrack{Name: "808"}, TidyInspectedTrack{Name: "Audio 3"})
	view := song.view()
	if !view.Fixable || len(view.Kinds) != 7 || view.UnplacedCount != 2 || song.row("808").Selectable {
		t.Fatalf("before = %+v", view)
	}
	song.kind("808", "bass")
	row := song.row("808")
	if row.KindID != "bass" || !row.Selectable || row.NewColor == nil || !slices.Equal(row.Fixed, []string{TidyFixedKind}) || row.Reason != "Bass: you chose this kind. Joins the new group \"Bass\" if its row is ticked." || row.RuleWord != "808" {
		t.Fatalf("808 = %+v", row)
	}
	if got := song.order(); got != "Kick, Bass DI, 808, Vox, Audio 3" {
		t.Fatalf("order = %s", got)
	}
	view = song.view()
	if view.Revision != 1 || view.UnplacedCount != 1 || view.Rows[0].Type != TidyRowGroup || view.Rows[0].KindID != "bass" {
		t.Fatalf("after = %+v", view)
	}

	// The way back leaves nothing of the fix.
	song.fix(TidyFixInput{Fix: TidyFixPutBack, Place: 4}, TidyFixed)
	if row := song.row("808"); row.Selectable || row.KindID != "" || len(row.Fixed) != 0 || song.record().Fixes != nil {
		t.Fatalf("put back = %+v", row)
	}
	plans, _ := filepath.Glob(filepath.Join(song.host.WorkspaceRoot, "tidy", "plan-*"))
	if len(plans) != 1 || filepath.Base(plans[0]) != "plan-song-a.r2.json" {
		t.Fatalf("plan files = %v", plans)
	}
}

func TestTidyFixNamesATrack(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Audio 3"},
		TidyInspectedTrack{Name: "Audio 4", Files: []string{"clap_snare.wav"}})
	name := func(place int, name, want string) string {
		return song.fix(TidyFixInput{Fix: TidyFixName, Place: place, Name: name}, want).Summary
	}
	name(2, "  Room mic ", TidyFixed)
	row := song.row("Audio 3")
	if row.NewName != "Room mic" || !row.Selectable || row.KindID != "" || row.RuleWord != "" || row.Reason != tidyKindlessReason {
		t.Fatalf("Audio 3 = %+v", row)
	}
	for _, wrong := range []string{"", "   ", "kick", strings.Repeat("a", 513), "a\tb"} {
		name(2, wrong, TidyFixInvalid)
	}
	if got := name(3, "ROOM MIC", TidyFixInvalid); !strings.Contains(got, "Another track has the name") {
		t.Fatalf("summary = %s", got)
	}
	// The name that Tidy proposed is no fix, and neither is the name that is there.
	name(3, "Clap Snare", TidyFixUnchanged)
	name(2, "Audio 3", TidyFixed)
	if row := song.row("Audio 3"); row.Selectable || len(row.Fixed) != 0 || row.Reason != tidyUnplacedReason {
		t.Fatalf("Audio 3 = %+v", row)
	}
	// Keeping a name that Tidy would change is one.
	name(3, "Audio 4", TidyFixed)
	if row := song.row("Audio 4"); row.NewName != "" || !slices.Equal(row.Fixed, []string{TidyFixedName}) {
		t.Fatalf("Audio 4 = %+v", row)
	}
	// Tidy numbers its own name when the owner takes it for another track.
	song.fix(TidyFixInput{Fix: TidyFixPutBack, Place: 3}, TidyFixed)
	name(2, "Clap Snare 2", TidyFixed)
	name(1, "Clap Snare", TidyFixed)
	if row := song.row("Audio 4"); row.NewName != "Clap Snare 3" || len(row.Fixed) != 0 {
		t.Fatalf("Audio 4 = %+v", row)
	}
}

func TestTidyFixMovesARowInsideItsGroup(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Mystery"}, TidyInspectedTrack{Name: "Snare"},
		TidyInspectedTrack{Name: "Guitars", FolderDepth: 1}, TidyInspectedTrack{Name: "Gtr L"}, TidyInspectedTrack{Name: "Gtr R", FolderDepth: -1})
	move := func(name string, by int, want string) {
		t.Helper()
		song.fix(TidyFixInput{Fix: TidyFixMove, Place: song.row(name).Place, By: by}, want)
	}
	move("Snare", -1, TidyFixed)
	if got := song.order(); got != "Kick, Snare, Mystery, Guitars, Gtr L, Gtr R" {
		t.Fatalf("order = %s", got)
	}
	// What only makes room has nothing to tick.
	if song.row("Mystery").Selectable || !slices.Equal(song.row("Snare").Fixed, []string{TidyFixedPlace}) {
		t.Fatalf("rows = %+v", song.view().Rows)
	}
	move("Snare", 1, TidyFixed)
	if len(song.row("Snare").Fixed) != 0 || song.record().Fixes != nil {
		t.Fatalf("a move there and back is a fix: %+v", song.record().Fixes)
	}
	move("Mystery", -1, TidyFixed)
	move("Guitars", -1, TidyFixed)
	move("Gtr R", -1, TidyFixed)
	move("Gtr R", -1, TidyFixInvalid)
	if got := song.order(); got != "Mystery, Kick, Guitars, Gtr R, Gtr L, Snare" {
		t.Fatalf("order = %s", got)
	}
	if moves := song.view().Moves; !slices.Equal(moves, []TidyMoveView{{2, -1}, {4, -1}, {6, -1}}) {
		t.Fatalf("moves = %v", moves)
	}

	open := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick", FolderDepth: 1}, TidyInspectedTrack{Name: "Snare"})
	if got := open.fix(TidyFixInput{Fix: TidyFixMove, Place: 2, By: -1}, TidyFixInvalid); !strings.Contains(got.Summary, "not closed") {
		t.Fatalf("summary = %s", got.Summary)
	}
}

// With Kick left out, Vox stands first and can go down.
func TestTidyFixMovesWhatTheTickedRowsShow(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Vox"}, TidyInspectedTrack{Name: "Kick"})
	down := TidyFixInput{Fix: TidyFixMove, Place: 1, By: 1}
	song.fix(down, TidyFixInvalid)
	down.SelectedRows, down.SelectedCount = song.selection("Kick")
	song.fix(down, TidyFixed)
	if !slices.Equal(song.row("Vox").Fixed, []string{TidyFixedPlace}) {
		t.Fatalf("Vox = %+v", song.row("Vox"))
	}
	song.fix(down, TidyFixInvalid)
	down.SelectedRows = "7"
	song.fix(down, TidyFixInvalid)

	// Four steps up, and then the group makes the first of them all there is.
	song = newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Snare"}, TidyInspectedTrack{Name: "Tom"},
		TidyInspectedTrack{Name: "Bass DI"}, TidyInspectedTrack{Name: "Sub"})
	for range 4 {
		song.fix(TidyFixInput{Fix: TidyFixMove, Place: 5, By: -1}, TidyFixed)
	}
	if got := song.order(); got != "Sub, Kick, Snare, Tom, Bass DI" {
		t.Fatalf("order = %s", got)
	}
	record := song.record()
	ticked := map[string]bool{}
	for _, row := range record.Rows {
		ticked[row.ItemID] = row.Type == TidyRowTrack || row.Kind == "bass"
	}
	grouped := func() []string {
		record = song.record()
		return tidyOrderForRows(record.Rows, ticked, nil, record.fixes().Moves...).Proposed
	}
	before := grouped()
	all := song.view()
	song.fix(TidyFixInput{Fix: TidyFixMove, Place: 5, By: 1, SelectedRows: fmt.Sprintf("2-%d", len(all.Rows)), SelectedCount: len(all.Rows) - 1}, TidyFixed)
	if after := grouped(); slices.Equal(before, after) {
		t.Fatalf("one step changed nothing: %v", after)
	}
}

func TestTidyFixColorsAWholeKind(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Snare"}, TidyInspectedTrack{Name: "Vox"})
	song.fix(TidyFixInput{Fix: TidyFixColor, Kind: "drums", Color: &tidyGreen}, TidyFixed)
	drums := 0
	for _, row := range song.view().Rows {
		if isDrums := row.KindID == "drums"; isDrums != slices.Contains(row.Fixed, TidyFixedColor) || isDrums != (*row.NewColor == tidyGreen) {
			t.Fatalf("row = %+v", row)
		} else if isDrums {
			drums++
		}
	}
	if drums != 3 || song.view().Kinds[0].Color != tidyGreen {
		t.Fatalf("%d rows of drums, kinds %+v", drums, song.view().Kinds)
	}
	song.fix(TidyFixInput{Fix: TidyFixPutBackColor, Kind: "drums"}, TidyFixed)
	if song.record().Fixes != nil {
		t.Fatalf("fixes = %+v", song.record().Fixes)
	}
	song.fix(TidyFixInput{Fix: TidyFixColor, Kind: "gone", Color: &tidyGreen}, TidyFixInvalid)
	song.fix(TidyFixInput{Fix: TidyFixColor, Kind: "drums", Color: &TidyRGB{Red: 300}}, TidyFixInvalid)
}

func TestTidyFixNeverTakesATrackWhereTheSoundWouldChange(t *testing.T) {
	song := newTidyFixSong(t,
		TidyInspectedTrack{Name: "Bass", FolderDepth: 1, SoundChanges: []string{"fader"}}, TidyInspectedTrack{Name: "Bass DI", FolderDepth: -1},
		TidyInspectedTrack{Name: "808"})
	song.kind("808", "bass")
	row := song.row("808")
	if row.Joins || row.KindID != "bass" || !strings.Contains(row.Reason, tidyLeftAloneWords) || !strings.Contains(row.Reason, "fader") {
		t.Fatalf("808 = %+v", row)
	}
	for _, row := range song.view().Rows {
		if row.Type == TidyRowGroup {
			t.Fatalf("a group is offered: %+v", row)
		}
	}
}

func TestTidyFixIsRefusedWhenItCannotHold(t *testing.T) {
	tracks := []TidyInspectedTrack{{Name: "Kick"}, {Name: "808"}}
	bass := TidyFixInput{ProposalID: "song-a", Fix: TidyFixKind, Place: 2, Kind: "bass"}
	refused := func(song tidyFixSong, input TidyFixInput, want string) {
		t.Helper()
		result, err := song.service.FixTidyProposal(song.host, input)
		if err != nil || result.Outcome != want {
			t.Fatalf("fix = %+v, %v, want %s", result, err, want)
		}
		checkTidyOutput(t, "tidy.proposal.fix", result)
	}

	song := newTidyFixSong(t, tracks...)
	song.kind("808", "bass")
	refused(song, bass, TidyFixChanged)
	song.fix(TidyFixInput{Fix: TidyFixKind, Place: 2, Kind: "bass"}, TidyFixUnchanged)
	song.fix(TidyFixInput{Fix: TidyFixKind, Place: 9, Kind: "bass"}, TidyFixInvalid)
	song.fix(TidyFixInput{Fix: TidyFixKind, Place: 2, Kind: "kind-gone"}, TidyFixInvalid)
	song.fix(TidyFixInput{Fix: "delete", Place: 2}, TidyFixInvalid)

	// Another type is another order of kinds. The first one brings the fix back.
	chooseTidyType(t, song.service, song.host, "mixing", TidyTypeChosen)
	bass.Revision = 1
	refused(song, bass, TidyFixOutdated)

	song.service.tidyApplyMu.Lock()
	refused(song, bass, TidyFixBusy)
	song.service.tidyApplyMu.Unlock()

	bass.Revision = 0
	song = newTidyFixSong(t, tracks...)
	if err := os.Remove(filepath.Join(song.host.WorkspaceRoot, "tidy", tidyTracksFileName)); err != nil {
		t.Fatal(err)
	}
	if view := song.view(); view.Fixable || !view.HasOpenProposal || len(view.Kinds) != 0 {
		t.Fatalf("view = %+v", view)
	}
	refused(song, bass, TidyFixNeedsSurvey)

	// An apply still carries the moves out, so the panel still gets them.
	song = newTidyFixSong(t, tracks...)
	song.fix(TidyFixInput{Fix: TidyFixMove, Place: 2, By: -1}, TidyFixed)
	bass.Revision = 1
	if err := os.Remove(filepath.Join(song.host.WorkspaceRoot, "tidy", tidyTracksFileName)); err != nil {
		t.Fatal(err)
	}
	if view := song.view(); view.Fixable || !slices.Equal(view.Moves, []TidyMoveView{{2, -1}}) {
		t.Fatalf("view = %+v", view)
	}
	refused(song, bass, TidyFixNeedsSurvey)
	store, _ := tidyStoreForHost(song.host)
	if _, err := store.WriteTracks(tidyGroupState(TidyInspectedTrack{Name: "Another"}, TidyInspectedTrack{Name: "Session"})); err != nil {
		t.Fatal(err)
	}
	refused(song, bass, TidyFixNeedsSurvey)

	bass.Revision = 0
	song = newTidyFixSong(t, tracks...)
	if _, err := song.service.DismissTidyProposal(song.host, TidyProposalActionInput{ProposalID: "song-a"}); err != nil {
		t.Fatal(err)
	}
	refused(song, bass, TidyFixClosed)
	bass.ProposalID = "another"
	refused(song, bass, TidyFixClosed)
}

// 0.19.0 saved this record. It is reviewed and applied as before, and cannot be fixed.
func TestTidyProposalOf019StaysOpenWithoutFixes(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "808"})
	path := filepath.Join(song.host.WorkspaceRoot, "tidy", "proposal-song-a.state.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	record := song.record()
	older := strings.Replace(string(data), `"schema_version": 5`, `"schema_version": 3`, 1)
	older = strings.Replace(older, "  \"tracks_id\": \""+record.TracksID+"\"\n", "", 1)
	older = strings.Replace(older, "},\n}", "}\n}", 1)
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if view := song.view(); view.State != TidyProposalStatusOpen || view.Fixable || len(view.Rows) != 2 {
		t.Fatalf("view = %+v", view)
	}
	song.fix(TidyFixInput{Fix: TidyFixKind, Place: 2, Kind: "bass"}, TidyFixNeedsSurvey)
}

func TestTidyFixOnASessionThatIsAlreadyTidy(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick", Color: tidyColor(220, 68, 64)}, TidyInspectedTrack{Name: "808"})
	if view := song.view(); !view.AlreadyTidy || !view.Fixable || len(view.Rows) != 1 || view.Rows[0].Place != 2 {
		t.Fatalf("view = %+v", view)
	}
	song.kind("808", "bass")
	if view := song.view(); !view.HasOpenProposal || len(view.Rows) != 2 || !view.Rows[1].Selectable {
		t.Fatalf("view = %+v", view)
	}
	song.fix(TidyFixInput{Fix: TidyFixPutBack, Place: 2}, TidyFixed)
	if view := song.view(); !view.AlreadyTidy || view.HasOpenProposal || len(view.Rows) != 1 {
		t.Fatalf("view = %+v", view)
	}
}

func TestTidyFixAtTheLimitOfRows(t *testing.T) {
	tracks := make([]TidyInspectedTrack, maxTidyPlanItems)
	for index := range tracks {
		tracks[index].Name = fmt.Sprintf("Mystery %d", index)
	}
	tracks[0].Name = "Bass"
	song := newTidyFixSong(t, tracks...)
	started := time.Now()
	song.kind("Mystery 1", "bass")
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("a fix took %s", took)
	}
	view := song.view()
	if view.TotalRows != maxTidyPlanItems || view.Rows[1].KindID != "bass" || !strings.Contains(view.ConventionsNote, "too many tracks") {
		t.Fatalf("%d rows, %q, %+v", view.TotalRows, view.ConventionsNote, view.Rows[1])
	}
}

func TestTidyFixSaysWhenTheProjectIsTooLarge(t *testing.T) {
	tracks := make([]TidyInspectedTrack, maxTidyPlanItems+76)
	for index := range tracks {
		tracks[index].Name = fmt.Sprintf("Mystery %d", index)
	}
	song := newTidyFixSong(t, tracks...)
	if got := song.fix(TidyFixInput{Fix: TidyFixKind, Place: 1, Kind: "bass"}, TidyFixInvalid); !strings.Contains(got.Summary, "more tracks than") {
		t.Fatalf("summary = %s", got.Summary)
	}
}

// Whatever the owner changes, the plan holds: every group stays whole, and the rows
// they see are the rows that an apply carries out.
func TestTidyFixesAlwaysMakeAPlanThatHolds(t *testing.T) {
	random := rand.New(rand.NewSource(20261223)) // #nosec G404 -- repeatable test data
	conventions, err := ParseTidyConventions(DefaultTidyConventions())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"Kick", "Vox", "808", "Bass", "Synth Bass", "Snare Verb", "Audio 3", "Gtr", ""}
	for range 300 {
		tracks := make([]TidyInspectedTrack, 1+random.Intn(14))
		open := 0
		for index := range tracks {
			tracks[index].Name = names[random.Intn(len(names))]
			switch {
			case index == len(tracks)-1:
				tracks[index].FolderDepth = -open
			case random.Intn(4) == 0:
				tracks[index].FolderDepth, open = 1, open+1
			case open > 0 && random.Intn(3) == 0:
				tracks[index].FolderDepth, open = -1, open-1
			}
		}
		state := tidyGroupState(tracks...)
		var fixes TidyFixes
		for range random.Intn(8) {
			guid := state.Tracks[random.Intn(len(tracks))].GUID
			switch random.Intn(4) {
			case 0:
				fixes = fixes.withTrack(TidyTrackFix{TrackGUID: guid, Kind: conventions.Roles[random.Intn(7)].Name})
			case 1:
				fixes = fixes.withColor(conventions.Roles[random.Intn(7)].Name, tidyGreen)
			default:
				fixes = fixes.withMove(guid, 2*random.Intn(2)-1)
			}
		}
		proposal, err := GenerateFixedTidySurvey(state, conventions, "random", "", fixes)
		if err != nil || validateTidySurveyProposal(proposal) != nil {
			t.Fatalf("%+v with %+v: %v", state.Tracks, fixes, err)
		}
		if proposal.AlreadyTidy {
			continue
		}
		selected := make([]bool, len(proposal.Plan.Items))
		count := 0
		for index := range selected {
			if selected[index] = random.Intn(4) > 0; selected[index] {
				count++
			}
		}
		if count == 0 {
			continue
		}
		plan, err := selectedTidyPlan(*proposal.Plan, proposal.Rows, fixes.Moves, selected, state)
		if err != nil {
			t.Fatalf("%+v with %+v: %v", state.Tracks, fixes, err)
		}
		moved := plan.TrackOrder.movedGUIDs(plan.Items)
		for _, item := range plan.Items {
			if item.Verb == TidyVerbTidyTrack && moved[item.Target.TrackGUID] != item.Payload.Move && item.Payload.Color != nil {
				t.Fatalf("item %+v, moved %t", item, moved[item.Target.TrackGUID])
			}
		}
	}
}

func TestTidyApplyRefusesAProposalThatWasFixedAfterThePress(t *testing.T) {
	lua := startTidyLua(t)
	lua.do(`add{name="Vox"}`)
	lua.do(`add{name="808"}`)
	survey, _ := lua.survey()
	song := tidyFixSong{t: t, service: lua.service, host: lua.host, id: survey.ProposalID}
	song.kind("808", "bass")
	result := lua.apply(survey.ProposalID, "1", 1)
	checkTidyOutput(t, "tidy.apply_selection", result)
	if result.Outcome != TidyApplyChanged || result.AppliedCount != 0 || result.UndoSummary != "" {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Vox, 808")
	if view := song.view(); !view.HasOpenProposal || view.LastReport != nil {
		t.Fatalf("view = %+v", view)
	}
}
