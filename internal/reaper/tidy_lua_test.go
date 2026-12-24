package reaper

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The tests in this file run the real runner, inspector and applier in a Lua
// 5.4 interpreter against testdata/tidy/fake_reaper.lua. They need REAPER_LUA to
// name one, because neither macOS nor CI has it:
//
//	REAPER_LUA=/path/to/lua go test ./internal/reaper -run TestTidyLua
type tidyLua struct {
	t       *testing.T
	in      io.Writer
	out     *bufio.Scanner
	service *Service
	host    HostContext
	runner  string
}

func startTidyLua(t *testing.T) *tidyLua {
	t.Helper()
	interpreter := os.Getenv("REAPER_LUA")
	if interpreter == "" {
		t.Skip("REAPER_LUA does not name a Lua 5.4 interpreter")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, ".ori-reaper")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	projectRoot := t.TempDir()
	entry := filepath.Join(projectRoot, "song.rpp")
	if err := os.WriteFile(entry, []byte("<REAPER_PROJECT 0.1\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := filepath.Join(home, "runner.lua")
	if err := os.WriteFile(runner, []byte(runnerLua), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(interpreter, filepath.Join("testdata", "tidy", "fake_reaper.lua")) // #nosec G204 -- interpreter named by the person running the test
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = command.Wait() })
	lua := &tidyLua{t: t, in: in, out: bufio.NewScanner(out), runner: runner}
	lua.out.Buffer(nil, 1<<20)

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/_/_RSdeadBEEF" {
			lua.do("run(%q)", lua.runner)
		}
	}))
	t.Cleanup(server.Close)
	port, err := strconv.Atoi(strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	if err != nil {
		t.Fatal(err)
	}
	probe := clientProbe{web: WebRemoteObservation{State: ProbeReady, Port: port}, transport: LiveTransportObservation{State: TransportAvailable, Port: port}}
	lua.service = NewService(NewManagerFromEnv(), ProbeSet{
		WebRemote: probe, Transport: probe,
		Runner: runnerProbeStub{observation: RunnerObservation{State: ProbeReady, Root: root, CommandID: "_RSdeadBEEF"}},
	}, runnerRootStub{root: root})
	lua.service.client.http = server.Client()
	lua.host = HostContext{WorkspaceID: "workspace-1", WorkspaceRoot: projectRoot, ProjectEntry: entry, PluginDataRoot: filepath.Join(home, "data")}
	lua.do("open_project(%q)", entry)
	return lua
}

func (l *tidyLua) do(format string, args ...any) string {
	if _, err := fmt.Fprintf(l.in, format+"\n", args...); err != nil {
		l.t.Error(err)
		return ""
	}
	if !l.out.Scan() {
		l.t.Error("the Lua process ended")
		return ""
	}
	if strings.HasPrefix(l.out.Text(), "ERROR") {
		l.t.Errorf("%s: %s", format, l.out.Text())
	}
	return l.out.Text()
}

func (l *tidyLua) sample() {
	l.do(`add{name="Vox 2", selected=true}`)
	l.do(`add{name="Audio 3", files={"/songs/kick_in.wav"}}`)
	l.do(`add{instrument="VSTi: ReaSynth (Cockos)"}`)
	l.do(`add{name="Guitars", depth=1}`)
	l.do(`add{name="Gtr L"}`)
	l.do(`add{name="Gtr R", depth=-1}`)
	l.do(`add{name="Mystery"}`)
	l.do(`add{name="Bass DI"}`)
}

func (l *tidyLua) survey() (TidySurveyResult, TidyProposalView) {
	l.t.Helper()
	result, err := l.service.RunTidySurvey(context.Background(), l.host)
	if err != nil {
		status, _ := os.ReadFile(filepath.Join(filepath.Dir(l.runner), ".ori-reaper", "last_status.txt"))
		l.t.Fatalf("survey: %v (%s)", err, status)
	}
	view, err := l.service.ReadTidyProposal(l.host, TidyProposalReadInput{})
	if err != nil {
		l.t.Fatal(err)
	}
	return result, view
}

func (l *tidyLua) apply(proposalID, rows string, count int) TidyApplyOperationResult {
	l.t.Helper()
	result, err := l.service.RunTidyApplySelection(context.Background(), l.host, TidyApplySelectionInput{ProposalID: proposalID, SelectedRows: rows, SelectedCount: count})
	if err != nil {
		status, _ := os.ReadFile(filepath.Join(filepath.Dir(l.runner), ".ori-reaper", "last_status.txt"))
		l.t.Fatalf("apply: %v (%s)", err, status)
	}
	return result
}

func (l *tidyLua) wantTracks(want string) {
	l.t.Helper()
	if got := l.do("show()"); got != want {
		l.t.Fatalf("tracks =\n  %s, want\n  %s", got, want)
	}
}

const tidySampleTracks = "Vox 2!, Audio 3, , Guitars, Guitars/Gtr L, Guitars/Gtr R, Mystery, Bass DI"

func TestTidyLuaAppliesTickedNamesAndOrderInOneUndo(t *testing.T) {
	lua := startTidyLua(t)
	lua.sample()
	survey, view := lua.survey()
	if survey.TrackCount != 8 || survey.UnplacedCount != 1 || survey.ItemCount != 7 {
		t.Fatalf("survey = %+v", survey)
	}
	checkTidyOutput(t, "tidy.survey", survey)
	encoded, _ := json.Marshal(survey)
	if len(survey.UnplacedTracks) != 1 || survey.UnplacedTracks[0].Name != "Mystery" {
		t.Fatalf("shown = %+v", survey.UnplacedTracks)
	}
	for _, name := range []string{"Vox", "kick", "ReaSynth", "Gtr", "/songs"} {
		if strings.Contains(string(encoded), name) {
			t.Fatalf("the assistant's answer names %q: %s", name, encoded)
		}
	}
	kick, synth, mystery := view.Rows[1], view.Rows[2], view.Rows[6]
	if kick.NewName != "Kick In" || kick.Kind != "Drums" || !strings.Contains(kick.Reason, "kick_in.wav") {
		t.Fatalf("Audio 3 = %+v", kick)
	}
	if synth.NewName != "ReaSynth" || synth.Kind != "Keys" || synth.Name != "" {
		t.Fatalf("nameless track = %+v", synth)
	}
	if mystery.Selectable || mystery.Reason != tidyUnplacedReason {
		t.Fatalf("Mystery = %+v", mystery)
	}

	// Every row but the vocal, which is the first.
	result := lua.apply(survey.ProposalID, "2-7", 6)
	if result.Outcome != TidyReportOutcomeApplied || result.AppliedCount != 6 || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Vox 2!, Kick In*, Bass DI*, Guitars*, Guitars/Gtr L*, Guitars/Gtr R*, Mystery, ReaSynth*")
	if label := lua.do("undo()"); label != "Ori: tidy project" {
		t.Fatalf("undo label = %q", label)
	}
	lua.wantTracks(tidySampleTracks)
}

func TestTidyLuaMovesNothingWhenTheTrackListChanged(t *testing.T) {
	lua := startTidyLua(t)
	lua.sample()
	survey, _ := lua.survey()
	lua.do(`rename("Bass DI", "Bass amp")`)
	lua.do("drag_first_to_end()")
	result := lua.apply(survey.ProposalID, "1-7", 7)
	checkTidyOutput(t, "tidy.apply_selection", result)
	if result.Outcome != TidyReportOutcomePartial || result.OrderStatus != TidyApplyStatusSkipped || result.SkippedCount != 1 ||
		!strings.Contains(result.OrderReason, "track order") || !strings.Contains(result.SkippedReasons[0].Reason, "renamed") {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Kick In*, ReaSynth*, Guitars*, Guitars/Gtr L*, Guitars/Gtr R*, Mystery, Bass amp, Vox 2*!")

	view, err := lua.service.ReadTidyProposal(lua.host, TidyProposalReadInput{})
	if err != nil || view.LastReport == nil || len(view.LastReport.Items) != 1 || view.LastReport.Items[0].Name != "Bass DI" ||
		view.LastReport.OrderStatus != TidyApplyStatusSkipped {
		t.Fatalf("report = %+v, %v", view.LastReport, err)
	}
}

func TestTidyLuaRenamedTrackKeepsItsPlace(t *testing.T) {
	lua := startTidyLua(t)
	lua.sample()
	survey, _ := lua.survey()
	lua.do(`rename("Vox 2", "Lead")`)
	result := lua.apply(survey.ProposalID, "1-7", 7)
	if result.OrderStatus != TidyApplyStatusApplied || result.SkippedCount != 1 {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("Lead!, Kick In*, Bass DI*, Guitars*, Guitars/Gtr L*, Guitars/Gtr R*, Mystery, ReaSynth*")
}

// With the other row left out nothing can move. An undo offered then would take
// back the person's own last step.
func TestTidyLuaRowThatCannotMoveIsSkippedWithoutAnUndo(t *testing.T) {
	lua := startTidyLua(t)
	lua.do(`add{name="Vox"}`)
	lua.do(`add{name="Bass"}`)
	survey, _ := lua.survey()
	if colored := lua.apply(survey.ProposalID, "1", 1); colored.AppliedCount != 1 || colored.UndoSummary != TidyUndoSentence {
		t.Fatalf("first pass = %+v", colored)
	}
	survey, _ = lua.survey()
	result := lua.apply(survey.ProposalID, "1", 1)
	checkTidyOutput(t, "tidy.apply_selection", result)
	if result.AppliedCount != 0 || result.SkippedCount != 1 || result.UndoSummary != "" ||
		result.ProjectChangeCountAfter != result.ProjectChangeCountBefore || !strings.Contains(result.SkippedReasons[0].Reason, "Nothing to move") {
		t.Fatalf("result = %+v", result)
	}
	view, err := lua.service.ReadTidyProposal(lua.host, TidyProposalReadInput{})
	if err != nil || view.LastReport == nil || view.LastReport.UndoSummary != "" {
		t.Fatalf("report = %+v, %v", view.LastReport, err)
	}
	lua.wantTracks("Vox*, Bass")
}

func TestTidyLuaSaysWhyAnOpenGroupKeepsTheOrder(t *testing.T) {
	lua := startTidyLua(t)
	lua.do(`add{name="Vox"}`)
	lua.do(`add{name="Kick"}`)
	lua.do(`add{name="Guitars", depth=1}`)
	lua.do(`add{name="Gtr"}`)
	survey, view := lua.survey()
	checkTidyOutput(t, "tidy.survey", survey)
	if !strings.Contains(survey.Summary, tidyOrderKeptNote) || !strings.Contains(view.ConventionsNote, tidyOrderKeptNote) {
		t.Fatalf("summary = %q, note = %q", survey.Summary, view.ConventionsNote)
	}
	if result := lua.apply(survey.ProposalID, "1-4", 4); result.OrderStatus != TidyOrderStatusNone || result.AppliedCount != 4 {
		t.Fatalf("result = %+v", result)
	}
}

func TestTidyLuaThreeHundredTracks(t *testing.T) {
	lua := startTidyLua(t)
	for number := 1; number <= 300; number++ {
		lua.do(`add{name="%s %d"}`, []string{"Vox", "Gtr", "Kick"}[number%3], number)
	}
	survey, view := lua.survey()
	if survey.ItemCount != 303 || view.TotalRows != 303 || len(view.Rows) == 300 {
		t.Fatalf("survey = %+v, rows on the first page = %d", survey, len(view.Rows))
	}
	// Every row but the three groups, which come first. They are all that is left.
	result := lua.apply(survey.ProposalID, "4-303", 300)
	if result.AppliedCount != 300 || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	if _, view = lua.survey(); !view.Rows[0].Selectable || view.Rows[0].Type != TidyRowGroup || !view.Rows[3].GroupOnly {
		t.Fatalf("a second survey = %+v", view.Rows[:4])
	}
}
