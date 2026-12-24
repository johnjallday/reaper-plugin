package reaper

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var tidyGreen = TidyRGB{Red: 74, Green: 163, Blue: 84}

func tidyRulesHost(t *testing.T, project string) HostContext {
	t.Helper()
	root := t.TempDir()
	entry := filepath.Join(root, project)
	if err := os.WriteFile(entry, []byte("<REAPER_PROJECT\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return HostContext{WorkspaceID: "workspace-a", WorkspaceRoot: root, ProjectEntry: entry, PluginDataRoot: filepath.Join(t.TempDir(), "state", "plugin")}
}

func readTidyRules(t *testing.T, service *Service, host HostContext) TidyRulesView {
	t.Helper()
	view, err := service.ReadTidyRules(host)
	if err != nil {
		t.Fatal(err)
	}
	checkTidyOutput(t, "tidy.rules.read", view)
	return view
}

func saveTidyRules(t *testing.T, service *Service, host HostContext, view TidyRulesView, want string) TidyRulesSaveResult {
	t.Helper()
	result, err := service.SaveTidyRules(host, TidyRulesSaveInput{Revision: view.Revision, Rules: view.Rules})
	if err != nil {
		t.Fatal(err)
	}
	checkTidyOutput(t, "tidy.rules.save", result)
	if result.Outcome != want {
		t.Fatalf("save = %+v, want %s", result, want)
	}
	return result
}

func chooseTidyType(t *testing.T, service *Service, host HostContext, id, want string) {
	t.Helper()
	result, err := service.ChooseTidyType(host, TidyTypeChooseInput{TypeID: id})
	if err != nil || result.Outcome != want {
		t.Fatalf("choose %s = %+v, %v", id, result, err)
	}
	checkTidyOutput(t, "tidy.type.choose", result)
}

func TestTidyKindOrderCases(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "tidy_kind_order_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name                                      string
		Standard, Kinds, Order, Natural, Complete []string
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("cases = %d, %v", len(cases), err)
	}
	for _, test := range cases {
		natural := naturalTidyOrder(test.Standard, test.Kinds)
		if !slices.Equal(natural, test.Natural) {
			t.Errorf("%s: natural = %v", test.Name, natural)
		}
		if complete := completeTidyOrder(test.Order, natural); !slices.Equal(complete, test.Complete) {
			t.Errorf("%s: complete = %v", test.Name, complete)
		}
	}
}

func TestTidyRulesAreOneCopyForTheStudio(t *testing.T) {
	service := &Service{}
	host, other := tidyRulesHost(t, "Mix.rpp"), tidyRulesHost(t, "Beat.rpp")
	other.WorkspaceID, other.PluginDataRoot = "workspace-b", host.PluginDataRoot

	view := readTidyRules(t, service, host)
	if view.Revision != tidyNoRulesRevision || view.Unreadable || !reflect.DeepEqual(view.Rules, view.Standard) || len(view.Rules.Kinds) != 7 {
		t.Fatalf("first view = %+v", view)
	}
	if _, err := os.Stat(host.PluginDataRoot); !os.IsNotExist(err) {
		t.Fatalf("reading created the data folder: %v", err)
	}
	before := tidyRulesIDFor(t, other)

	view.Rules.kind("drums").Color = tidyGreen
	view.Rules.kind("drums").Words = append(view.Rules.kind("drums").Words, " cowbell ")
	view.Rules.typeRule("mixing").NameStyle = TidyNamesUpper
	saved := saveTidyRules(t, service, host, view, TidyRulesSaved)

	seen := readTidyRules(t, service, other)
	if seen.Revision != saved.Revision || !reflect.DeepEqual(seen.Rules, *saved.Rules) || seen.Rules.kind("drums").Color != tidyGreen ||
		!containsTidyWord(seen.Rules.kind("drums").Words, "cowbell") {
		t.Fatalf("the other workspace reads %+v", seen.Rules.kind("drums"))
	}
	if tidyRulesIDFor(t, other) == before {
		t.Fatal("new rules kept the same ID")
	}
	path := filepath.Join(host.PluginDataRoot, tidyRulesFileName)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("rules file = %v, %v", info, err)
	}
	data, _ := os.ReadFile(path)
	for _, standard := range []string{"kick", "bass", "production", "keep"} {
		if strings.Contains(string(data), standard) {
			t.Errorf("the file holds %q, which the owner did not set: %s", standard, data)
		}
	}
	for _, root := range []string{host.WorkspaceRoot, other.WorkspaceRoot} {
		if entries, _ := os.ReadDir(root); len(entries) != 1 {
			t.Errorf("the song's folder holds %v", entries)
		}
	}
}

func TestTidyRulesTakeALaterStandardWhereNothingWasSet(t *testing.T) {
	embedded, _ := embeddedTidyConventions()
	standard := standardTidyRules(embedded)
	set := tidyRulesFile{}.resolve(standard)
	drums := set.kind("drums")
	drums.Color, drums.Words = tidyGreen, append(slices.Clone(drums.Words[1:]), "cowbell")
	set.Kinds = append(set.Kinds, TidyKindRule{ID: "kind-brass", Name: "Brass", Color: tidyGreen, Words: []string{"horn"}})
	set.typeRule("mixing").Groups = []string{"drums", "kind-brass"}
	file := tidyRulesFileFrom(set, standard)

	later := standardTidyRules(embedded)
	removed := later.kind("drums").Words[0]
	later.kind("drums").Words = append(later.kind("drums").Words, "tabla")
	later.kind("drums").Color = TidyRGB{Red: 9}
	later.kind("bass").Color = TidyRGB{Red: 8}
	later.kind("keys").Words = append(later.kind("keys").Words, "horn")
	got := file.resolve(later)
	if drums := got.kind("drums"); drums.Color != tidyGreen || containsTidyWord(drums.Words, removed) || !containsTidyWord(drums.Words, "tabla") || !containsTidyWord(drums.Words, "cowbell") {
		t.Errorf("drums = %+v", drums)
	}
	if got.kind("bass").Color != (TidyRGB{Red: 8}) {
		t.Errorf("bass = %+v", got.kind("bass"))
	}
	if containsTidyWord(got.kind("keys").Words, "horn") || got.problem() != "" {
		t.Errorf("the owner's word is under two kinds: %+v, %s", got.kind("keys"), got.problem())
	}
	if order := got.typeRule("mixing").Order; order[len(order)-3] != "kind-brass" || !slices.Equal(got.typeRule("mixing").Groups, []string{"drums", "kind-brass"}) {
		t.Errorf("mixing = %+v", got.typeRule("mixing"))
	}
	if again := tidyRulesFileFrom(file.resolve(standard), standard); !reflect.DeepEqual(again, file) {
		t.Errorf("a saved file changed by being saved again:\n%+v\n%+v", file, again)
	}
	if data, _ := json.Marshal(tidyRulesFileFrom(standard, standard)); string(data) != `{"schema_version":1,"kinds":[],"types":[]}` {
		t.Errorf("the standard itself is kept as %s", data)
	}
}

func TestTidyRulesThatCannotBeReadAreLeftAsTheyAre(t *testing.T) {
	service := &Service{}
	for name, body := range map[string]string{
		"not JSON": "{", "a newer version": `{"schema_version":2,"kinds":[],"types":[]}`, "an unknown field": `{"schema_version":1,"kinds":[],"types":[],"x":1}`,
		"an added kind with no color": `{"schema_version":1,"kinds":[{"id":"kind-aaaa","added":true,"name":"X"}],"types":[]}`,
		"empty":                       "", "too large": strings.Repeat(" ", maxTidyRulesFileBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			host := tidyRulesHost(t, "Song.rpp")
			path := filepath.Join(host.PluginDataRoot, tidyRulesFileName)
			if err := os.MkdirAll(host.PluginDataRoot, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			view := readTidyRules(t, service, host)
			if !view.Unreadable || !reflect.DeepEqual(view.Rules, view.Standard) || view.File != path {
				t.Fatalf("view = %+v", view)
			}
			rules, err := tidyRulesFor(host)
			if err != nil || rules.needsType || rules.note != tidyRulesUnreadableNote {
				t.Fatalf("rules = %+v, %v", rules, err)
			}
			status, err := service.TidyStatus(host)
			if err != nil || status.NeedsType || len(status.Types) != 0 {
				t.Fatalf("status = %+v, %v", status, err)
			}
			checkTidyOutput(t, "tidy.status", status)
			view.Rules.kind("drums").Color = tidyGreen
			saveTidyRules(t, service, host, view, TidyRulesUnreadable)
			chooseTidyType(t, service, host, "mixing", TidyTypeUnknown)
			if data, err := os.ReadFile(path); err != nil || string(data) != body {
				t.Fatalf("the file changed: %v", err)
			}
		})
	}

	host := tidyRulesHost(t, "Song.rpp")
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	_ = os.WriteFile(target, []byte(`{"schema_version":1,"kinds":[],"types":[]}`), 0o600)
	_ = os.MkdirAll(host.PluginDataRoot, 0o700)
	if err := os.Symlink(target, filepath.Join(host.PluginDataRoot, tidyRulesFileName)); err != nil {
		t.Fatal(err)
	}
	if !readTidyRules(t, service, host).Unreadable {
		t.Fatal("a symbolic link was followed")
	}
}

func TestTidyRulesSaveIsRefused(t *testing.T) {
	service := &Service{}
	host := tidyRulesHost(t, "Song.rpp")
	mine, theirs := readTidyRules(t, service, host), readTidyRules(t, service, host)
	theirs.Rules.kind("bass").Name = "Low end"
	saveTidyRules(t, service, host, theirs, TidyRulesSaved)
	mine.Rules.kind("drums").Color = tidyGreen
	saveTidyRules(t, service, host, mine, TidyRulesChangedElsewhere)
	if got := readTidyRules(t, service, host); got.Rules.kind("bass").Name != "Low end" || got.Rules.kind("drums").Color == tidyGreen {
		t.Fatalf("the refused save changed the rules: %+v", got.Rules)
	}

	for name, test := range map[string]struct {
		change func(*TidyRuleSet)
		says   string
	}{
		"empty name":        {func(s *TidyRuleSet) { s.Kinds[0].Name = "  " }, "has no name"},
		"same name":         {func(s *TidyRuleSet) { s.Types[1].Name = "production" }, "Two types are named"},
		"word twice":        {func(s *TidyRuleSet) { s.Kinds[0].Words = append(s.Kinds[0].Words, "Low End", "low-end") }, "belongs to one kind"},
		"not a word":        {func(s *TidyRuleSet) { s.Kinds[0].Words = []string{"--"} }, "not a word"},
		"long name":         {func(s *TidyRuleSet) { s.Kinds[0].Name = strings.Repeat("a", 41) }, "too long"},
		"group of buses":    {func(s *TidyRuleSet) { s.Types[0].Groups = []string{"bus_fx"} }, "not rules"},
		"unknown kind":      {func(s *TidyRuleSet) { s.Types[0].Order = []string{"nothing"} }, "not rules"},
		"unknown style":     {func(s *TidyRuleSet) { s.Types[0].NameStyle = "lower" }, "not rules"},
		"made-up kind":      {func(s *TidyRuleSet) { s.Kinds[0].ID = "strings" }, "not rules"},
		"more than allowed": {func(s *TidyRuleSet) { s.Kinds[0].Words = make([]string, maxTidyKindWords+1) }, "more rules"},
	} {
		view := readTidyRules(t, service, host)
		test.change(&view.Rules)
		if result := saveTidyRules(t, service, host, view, TidyRulesInvalid); !strings.Contains(result.Summary, test.says) {
			t.Errorf("%s: %s", name, result.Summary)
		}
	}

	host.PluginDataRoot = t.TempDir()
	if err := os.Chmod(host.PluginDataRoot, 0o500); err != nil {
		t.Fatal(err)
	}
	if view := readTidyRules(t, service, host); view.Unreadable || saveTidyRules(t, service, host, view, TidyRulesNotWritten).Rules != nil {
		t.Fatal("a failed save answered with rules")
	}
}

func TestTidyRulesWithTheLastKindAndTypeRemoved(t *testing.T) {
	service := &Service{}
	host := tidyRulesHost(t, "Song.rpp")
	view := readTidyRules(t, service, host)
	view.Rules = TidyRuleSet{Kinds: []TidyKindRule{}, Types: []TidyTypeRule{}}
	saveTidyRules(t, service, host, view, TidyRulesSaved)
	view = readTidyRules(t, service, host)
	if len(view.Rules.Kinds)+len(view.Rules.Types) != 0 {
		t.Fatalf("rules = %+v", view.Rules)
	}
	rules, err := tidyRulesFor(host)
	if err != nil || rules.needsType || rules.note != "" {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	proposal, err := GenerateTidySurvey(messyTidySurveyState(), rules.conventions, "none", rules.note)
	if err != nil || proposal.UnplacedCount == 0 || proposal.GroupCount != 0 {
		t.Fatalf("proposal = %+v, %v", proposal, err)
	}
	preview, err := service.PreviewTidyRules(host, TidyRulesPreviewInput{Rules: view.Rules})
	if err != nil || len(preview.Tracks) == 0 || preview.Tracks[0].Kind != "" {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
}

func TestTidyTypeIsAskedOncePerProjectFile(t *testing.T) {
	service := &Service{}
	host := tidyRulesHost(t, "Mix.rpp")
	second := host
	second.ProjectEntry = filepath.Join(host.WorkspaceRoot, "Beat.rpp")
	if err := os.WriteFile(second.ProjectEntry, []byte("<REAPER_PROJECT\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	needs := func(host HostContext, want bool) TidySurfaceStatus {
		t.Helper()
		status, err := service.TidyStatus(host)
		if err != nil || status.NeedsType != want {
			t.Fatalf("status = %+v, %v; want needs_type %v", status, err, want)
		}
		checkTidyOutput(t, "tidy.status", status)
		return status
	}
	if status := needs(host, true); status.ProjectType != nil || len(status.Types) != 2 {
		t.Fatalf("a type is chosen already: %+v", status)
	}
	chooseTidyType(t, service, host, "nothing", TidyTypeUnknown)
	chooseTidyType(t, service, host, "mixing", TidyTypeChosen)
	if status := needs(host, false); status.ProjectType == nil || status.ProjectType.Name != "Mixing" {
		t.Fatalf("status = %+v", status)
	}
	needs(second, true)
	before := tidyRulesIDFor(t, host)

	// A type the owner added, and then removed again.
	view := readTidyRules(t, service, host)
	view.Rules.Types = append(view.Rules.Types, TidyTypeRule{ID: "type-live", Name: "Live", Order: view.Rules.kindIDs(), NameStyle: TidyNamesKeep, Groups: []string{}})
	saveTidyRules(t, service, host, view, TidyRulesSaved)
	if tidyRulesIDFor(t, host) != before {
		t.Fatal("a rule for another type made this proposal out of date")
	}
	chooseTidyType(t, service, host, "type-live", TidyTypeChosen)
	if tidyRulesIDFor(t, host) == before {
		t.Fatal("another type kept the proposal current")
	}
	view = readTidyRules(t, service, host)
	view.Rules.Types = view.Rules.Types[:2]
	saveTidyRules(t, service, host, view, TidyRulesSaved)
	needs(host, true)

	path := filepath.Join(host.PluginDataRoot, tidyProjectTypesFileName)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	needs(host, false)
	if rules, _ := tidyRulesFor(host); rules.note != tidyTypesUnreadableNote {
		t.Fatalf("note = %q", rules.note)
	}
	chooseTidyType(t, service, host, "mixing", TidyRulesNotWritten)
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Fatalf("the unreadable file changed: %s", data)
	}
}

func TestTidyProjectTypesDropTheOldestAnswers(t *testing.T) {
	host := tidyRulesHost(t, "Song.rpp")
	store := newTidyDataStore(host)
	file := tidyProjectTypesFile{SchemaVersion: TidyRulesSchemaVersion}
	for number := range 3000 {
		file.Projects = append(file.Projects, tidyProjectType{Project: fmt.Sprintf("/songs/%s/%d.rpp", strings.Repeat("x", 230), number), TypeID: "mixing"})
	}
	if _, err := store.write(tidyProjectTypesFileName, file, 2*maxTidyTypesFileBytes); err != nil {
		t.Fatal(err)
	}
	for {
		data, _ := os.ReadFile(filepath.Join(host.PluginDataRoot, tidyProjectTypesFileName))
		if len(data) <= maxTidyTypesFileBytes {
			break
		}
		file.Projects = file.Projects[10:]
		if _, err := store.write(tidyProjectTypesFileName, file, 2*maxTidyTypesFileBytes); err != nil {
			t.Fatal(err)
		}
	}
	long := "/songs/" + strings.Repeat("y", 3500) + ".rpp"
	if err := store.chooseProjectType(long, "production", time.Now()); err != nil {
		t.Fatal(err)
	}
	after, err := store.loadProjectTypes()
	if err != nil || len(after.Projects) >= len(file.Projects) || after.index(file.Projects[0].Project) >= 0 || after.index(long) != len(after.Projects)-1 {
		t.Fatalf("projects = %d of %d, %v", len(after.Projects), len(file.Projects), err)
	}
}

func TestStyleTidyName(t *testing.T) {
	for _, test := range [][3]string{
		{"lead vox comp", TidyNamesTitle, "Lead Vox Comp"}, {"bass DI", TidyNamesTitle, "Bass DI"}, {"ReaSynth", TidyNamesTitle, "ReaSynth"},
		{"don't stop", TidyNamesTitle, "Don't Stop"}, {"gtr-l (2nd take)", TidyNamesTitle, "Gtr-L (2nd Take)"}, {"élan 808s", TidyNamesTitle, "Élan 808s"},
		{"lead vox", TidyNamesUpper, "LEAD VOX"}, {"lead vox", TidyNamesKeep, "lead vox"}, {"", TidyNamesTitle, ""},
	} {
		if got := styleTidyName(test[0], test[1]); got != test[2] {
			t.Errorf("%q in %s = %q, want %q", test[0], test[1], got, test[2])
		}
	}
}

func TestTidyTypeSetsOrderNamesAndTickedGroups(t *testing.T) {
	embedded, _ := embeddedTidyConventions()
	set := tidyRulesFile{}.resolve(standardTidyRules(embedded))
	mixing := set.typeRule("mixing")
	mixing.Order, mixing.NameStyle, mixing.Groups = []string{"vocals", "drums", "bass", "guitars", "keys", "bus_fx", "reference"}, TidyNamesUpper, []string{"drums"}
	state := tidyGroupState(
		TidyInspectedTrack{Name: "kick"}, TidyInspectedTrack{Name: "gtr l"}, TidyInspectedTrack{Name: "snare"}, TidyInspectedTrack{Name: "gtr r"},
		TidyInspectedTrack{Name: "mystery"}, TidyInspectedTrack{Name: "lead vox"},
		// Its own effect keeps this group's tracks where they are.
		TidyInspectedTrack{Name: "drum loop", SoundChanges: []string{"send"}},
	)
	proposal, err := GenerateTidySurvey(state, set.conventionsFor("mixing", embedded), "typed", "")
	if err != nil {
		t.Fatal(err)
	}
	if proposal.GroupCount != 2 || proposal.TickedGroupCount != 1 {
		t.Fatalf("groups = %d, ticked = %d", proposal.GroupCount, proposal.TickedGroupCount)
	}
	for _, row := range proposal.Rows {
		switch {
		case row.Type == TidyRowGroup && (row.Ticked != (row.Kind == "drums") || row.Name != strings.ToUpper(row.Name)):
			t.Errorf("group = %+v", row)
		case row.Name == "kick" && row.NewName != "KICK", row.Name == "mystery" && row.NewName != "", row.Type != TidyRowGroup && row.Ticked:
			t.Errorf("row = %+v", row)
		}
	}
	tracks := proposal.tracksAfter(state, set.conventionsFor("mixing", embedded).Roles)
	names := make([]string, len(tracks))
	for index, track := range tracks {
		names[index] = strings.Repeat("/", track.Level) + track.Name
	}
	if got := strings.Join(names, ", "); !strings.HasPrefix(got, "LEAD VOX, DRUMS, /KICK, /SNARE") || strings.Contains(got, "GUITARS") {
		t.Fatalf("after = %s", got)
	}
	plain, err := GenerateTidySurvey(state, set.conventionsFor("", embedded), "plain", "")
	if err != nil || plain.TickedGroupCount != 0 || slices.ContainsFunc(plain.Rows, func(row TidyProposalRow) bool { return row.NewName != "" }) {
		t.Fatalf("with no type = %+v, %v", plain, err)
	}
}

func TestTidyPreviewFollowsRulesThatAreNotSaved(t *testing.T) {
	service := &Service{}
	host := tidyRulesHost(t, "Song.rpp")
	view := readTidyRules(t, service, host)
	view.Rules.kind("drums").Color = tidyGreen
	view.Rules.typeRule("mixing").Groups = []string{"drums"}
	preview, err := service.PreviewTidyRules(host, TidyRulesPreviewInput{Rules: view.Rules, TypeID: "mixing"})
	if err != nil || !preview.Sample || preview.Total != 15 || !preview.Tracks[0].New || preview.Tracks[0].Name != "Drums" ||
		*preview.Tracks[1].Color != tidyGreen || preview.Tracks[1].Name != "Kick In" || preview.Tracks[1].Was != "Audio 3" || preview.Tracks[1].Level != 1 {
		t.Fatalf("sample = %+v, %v", preview, err)
	}
	checkTidyOutput(t, "tidy.rules.preview", preview)
	if entries, _ := os.ReadDir(host.WorkspaceRoot); len(entries) != 1 {
		t.Fatalf("a preview wrote to the song's folder: %v", entries)
	}

	store, _ := NewTidyArtifactStore(host.WorkspaceRoot)
	state := tidyGroupState(TidyInspectedTrack{Name: "vox"})
	for index := range 700 {
		state.Tracks = append(state.Tracks, TidyInspectedTrack{Index: index + 1, Name: strings.Repeat("kick ", 60), GUID: fmt.Sprintf("{%08X-0000-4000-8000-000000000001}", index)})
	}
	if _, err := store.WriteTracks(state); err != nil {
		t.Fatal(err)
	}
	preview, err = service.PreviewTidyRules(host, TidyRulesPreviewInput{Rules: view.Rules})
	if err != nil || preview.Sample || preview.Total != 701 || preview.NotListed == 0 || len(preview.Tracks)+preview.NotListed != 701 {
		t.Fatalf("own tracks = %d of %d, %v", len(preview.Tracks), preview.Total, err)
	}
	checkTidyOutput(t, "tidy.rules.preview", preview)
	if size := tidyEncodedSize(preview); size > 60<<10 {
		t.Fatalf("the preview is %d bytes", size)
	}
	if err := os.WriteFile(filepath.Join(host.WorkspaceRoot, "tidy", tidyTracksFileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if preview, err = service.PreviewTidyRules(host, TidyRulesPreviewInput{Rules: view.Rules}); err != nil || !preview.Sample {
		t.Fatalf("with a damaged track list = %+v, %v", preview, err)
	}
}

func TestTidyRulesFullSetFitsOneMessage(t *testing.T) {
	embedded, _ := embeddedTidyConventions()
	set := TidyRuleSet{Kinds: []TidyKindRule{}, Types: []TidyTypeRule{}}
	for number := range maxTidyKinds {
		words := []string{}
		for word := range 6 {
			words = append(words, fmt.Sprintf("%s %d %d", strings.Repeat("w", 30), number, word))
		}
		set.Kinds = append(set.Kinds, TidyKindRule{ID: fmt.Sprintf("kind-%016d", number), Name: fmt.Sprintf("Kind %d", number), Words: words})
	}
	for number := range maxTidyTypes {
		set.Types = append(set.Types, TidyTypeRule{ID: fmt.Sprintf("type-%016d", number), Name: fmt.Sprintf("Type %d", number), Order: set.kindIDs(), NameStyle: TidyNamesKeep, Groups: set.kindIDs()})
	}
	if err := set.checkShape(standardTidyRules(embedded)); err != nil {
		t.Fatalf("a large set of %d bytes is refused", tidyEncodedSize(set))
	}
	service := &Service{}
	host := tidyRulesHost(t, "Song.rpp")
	view := readTidyRules(t, service, host)
	view.Rules = set
	saveTidyRules(t, service, host, view, TidyRulesSaved)
	if view = readTidyRules(t, service, host); tidyEncodedSize(view) > 60<<10 || len(view.Rules.Types) != maxTidyTypes {
		t.Fatalf("the page opens with %d bytes", tidyEncodedSize(view))
	}
}

func TestTidyPreviewNamesTheKindsOfATidySong(t *testing.T) {
	embedded, _ := embeddedTidyConventions()
	conventions := standardTidyRules(embedded).conventionsFor("", embedded)
	state := sampleTidyState()
	state.Tracks = state.Tracks[:2]
	state.Tracks[0] = TidyInspectedTrack{GUID: state.Tracks[0].GUID, Name: "kick", Color: &conventions.Roles[0].Color, Channels: 2, SendChannels: 2}
	state.Tracks[1] = TidyInspectedTrack{Index: 1, GUID: state.Tracks[1].GUID, Name: "bass DI", Color: &conventions.Roles[1].Color, Channels: 2, SendChannels: 2}
	proposal, err := GenerateTidySurvey(state, conventions, "tidy", "")
	if err != nil || !proposal.AlreadyTidy {
		t.Fatalf("proposal = %+v, %v", proposal, err)
	}
	if tracks := proposal.tracksAfter(state, conventions.Roles); tracks[0].Kind != "Drums" || tracks[1].Kind != "Bass" {
		t.Fatalf("tracks = %+v", tracks)
	}
}

func TestTidyPlacesByTheLongestWordAndTheNameOfAKind(t *testing.T) {
	roles := []TidyTrackRoleConvention{
		{Name: "vocals", Label: "Vocals", Keywords: []string{"vocal", "vox"}},
		{Name: "kind-lead", Label: "Lead vocals", Keywords: []string{"lead vox"}},
		{Name: "kind-throws", Label: "Vocal throws", Keywords: []string{"throw"}},
	}
	for name, want := range map[string]int{
		"lead vox 2": 2, "vox": 1, "vocal double": 1, "Vocal throws": 3, "throw 1": 3, "vox throw": 0, "LEAD VOCALS": 2,
	} {
		if got := placeTidyTracks([]TidyInspectedTrack{{Name: name}}, roles, nil)[0].kindOrder; got != want {
			t.Errorf("%q is kind %d, not %d", name, got, want)
		}
	}
}

// A survey, a change of the rules, and the apply that was already on its way.
func TestTidyApplyRefusesAProposalFromOtherRules(t *testing.T) {
	host, _ := tidyServiceFixture(t)
	service := NewService(NewManagerFromEnv(), ProbeSet{}, runnerRootStub{})
	view := readTidyRules(t, service, host)
	view.Rules.kind("drums").Color = tidyGreen
	saveTidyRules(t, service, host, view, TidyRulesSaved)

	status, err := service.TidyStatus(host)
	if err != nil || status.State != TidyStateOutdated || status.OutdatedBy != TidyOutdatedByRules || status.HasOpenProposal {
		t.Fatalf("status = %+v, %v", status, err)
	}
	proposal, err := service.ReadTidyProposal(host, TidyProposalReadInput{})
	if err != nil || proposal.OutdatedBy != TidyOutdatedByRules || len(proposal.Rows) != 0 {
		t.Fatalf("proposal = %+v, %v", proposal, err)
	}
	checkTidyOutput(t, "tidy.proposal.read", proposal)
	result, err := service.RunTidyApplySelection(context.Background(), host, TidyApplySelectionInput{ProposalID: "surface-001", SelectedRows: "1", SelectedCount: 1})
	if err != nil || result.Outcome != TidyApplyOutdated || result.AppliedCount != 0 {
		t.Fatalf("apply = %+v, %v", result, err)
	}
	checkTidyOutput(t, "tidy.apply_selection", result)
}

// The acceptance demo's core, through the real runner, inspector and applier.
func TestTidyLuaFollowsTheRulesAndTheTypeOfTheProject(t *testing.T) {
	lua := startTidyLua(t)
	for _, name := range []string{"kick", "bass DI", "snare", "lead vox"} {
		lua.do(`add{name=%q}`, name)
	}
	survey, view := lua.survey()
	checkTidyOutput(t, "tidy.survey", survey)
	if !strings.Contains(survey.Summary, tidyNoTypeNote) || !strings.Contains(view.ConventionsNote, tidyNoTypeNote) {
		t.Fatalf("a survey with no type says %q, %q", survey.Summary, view.ConventionsNote)
	}

	chooseTidyType(t, lua.service, lua.host, "mixing", TidyTypeChosen)
	rules := readTidyRules(t, lua.service, lua.host)
	rules.Rules.kind("drums").Color = tidyGreen
	rules.Rules.kind("drums").Name = "Secret kit"
	mixing := rules.Rules.typeRule("mixing")
	mixing.Order, mixing.NameStyle, mixing.Groups = []string{"vocals", "drums", "bass", "guitars", "keys", "bus_fx", "reference"}, TidyNamesUpper, []string{"drums"}
	saveTidyRules(t, lua.service, lua.host, rules, TidyRulesSaved)

	survey, view = lua.survey()
	if encoded, _ := json.Marshal(survey); strings.Contains(string(encoded), "Secret") || strings.Contains(string(encoded), "Mixing") || strings.Contains(string(encoded), "vox") {
		t.Fatalf("the assistant's answer holds a name: %s", encoded)
	}
	if !strings.Contains(survey.Summary, "1, of which 1 arrive ticked") || view.Rows[0].Type != TidyRowGroup || !view.Rows[0].Ticked {
		t.Fatalf("summary = %q, rows = %+v", survey.Summary, view.Rows)
	}
	result := lua.apply(survey.ProposalID, "1-5", 5)
	if result.AppliedCount != 5 || result.OrderStatus != TidyApplyStatusApplied {
		t.Fatalf("result = %+v", result)
	}
	lua.wantTracks("LEAD VOX*, SECRET KIT*, SECRET KIT/KICK*, SECRET KIT/SNARE*, BASS DI*")
	if survey, _ = lua.survey(); !survey.AlreadyTidy {
		t.Fatalf("a second survey = %+v", survey)
	}
	if entries, _ := filepath.Glob(filepath.Join(lua.host.WorkspaceRoot, "conventions.md")); len(entries) != 0 {
		t.Fatal("a survey made conventions.md")
	}
}
