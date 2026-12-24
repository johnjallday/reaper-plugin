package reaper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// studioRulesHost is what Ori sends from a Studio: the plugin's data folder and
// no project file.
func studioRulesHost(song HostContext, workspaceRoot string) HostContext {
	return HostContext{WorkspaceID: "studio", WorkspaceRoot: workspaceRoot, PluginDataRoot: song.PluginDataRoot}
}

func readStudioRules(t *testing.T, service *Service, host HostContext) TidyRulesView {
	t.Helper()
	view, err := service.ReadStudioRules(host)
	if err != nil {
		t.Fatal(err)
	}
	checkTidyOutput(t, "studio.rules.read", view)
	if view.ProjectType != nil {
		t.Fatalf("a Studio has a type of project: %+v", view.ProjectType)
	}
	return view
}

func saveStudioRules(t *testing.T, service *Service, host HostContext, view TidyRulesView, want string) TidyRulesSaveResult {
	t.Helper()
	result, err := service.SaveStudioRules(host, TidyRulesSaveInput{Revision: view.Revision, Rules: view.Rules})
	if err != nil || result.Outcome != want {
		t.Fatalf("save = %+v, %v; want %s", result, err, want)
	}
	checkTidyOutput(t, "studio.rules.save", result)
	return result
}

func TestStudioRulesAreTheSongsRules(t *testing.T) {
	service := &Service{}
	song := tidyRulesHost(t, "Mix.rpp")
	folder := t.TempDir()
	studio := studioRulesHost(song, folder)

	// Nothing is saved yet: the standard shows, and opening writes nothing.
	view := readStudioRules(t, service, studio)
	if view.Revision != tidyNoRulesRevision || view.Unreadable || !reflect.DeepEqual(view.Rules, view.Standard) {
		t.Fatalf("first view = %+v", view)
	}
	if _, err := os.Stat(studio.PluginDataRoot); !os.IsNotExist(err) {
		t.Fatalf("opening made the data folder: %v", err)
	}

	chooseTidyType(t, service, song, "mixing", TidyTypeChosen)
	types := filepath.Join(song.PluginDataRoot, tidyProjectTypesFileName)
	answers, err := os.ReadFile(types)
	if err != nil {
		t.Fatal(err)
	}
	before := tidyRulesIDFor(t, song)

	// A type that this song does not have leaves its proposal alone; a color
	// that it follows does not.
	mastering := view.Rules.Types[0]
	mastering.ID, mastering.Name = "type-mastering", "Mastering"
	view.Rules.Types = append(view.Rules.Types, mastering)
	saveStudioRules(t, service, studio, view, TidyRulesSaved)
	if after := tidyRulesIDFor(t, song); after != before {
		t.Fatal("a type for other songs made this song's proposal out of date")
	}
	view = readStudioRules(t, service, studio)
	view.Rules.kind("bass").Color = TidyRGB{Red: 40, Green: 90, Blue: 200}
	saved := saveStudioRules(t, service, studio, view, TidyRulesSaved)
	if after := tidyRulesIDFor(t, song); after == before {
		t.Fatal("a new color left the song's proposal as it was")
	}

	// The song reads the same file, and the answer for the song is untouched.
	onSong := readTidyRules(t, service, song)
	if onSong.Revision != saved.Revision || !reflect.DeepEqual(onSong.Rules, *saved.Rules) || onSong.ProjectType == nil || onSong.ProjectType.ID != "mixing" {
		t.Fatalf("on the song = %+v", onSong)
	}
	if now, err := os.ReadFile(types); err != nil || string(now) != string(answers) {
		t.Fatalf("the Studio changed the types of the projects: %v", err)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Fatalf("the Studio's own folder = %v, %v", entries, err)
	}
}

func TestStudioAndSongRefuseEachOthersStaleSave(t *testing.T) {
	service := &Service{}
	song := tidyRulesHost(t, "Mix.rpp")
	studio := studioRulesHost(song, t.TempDir())
	onSong, onStudio := readTidyRules(t, service, song), readStudioRules(t, service, studio)
	onStudio.Rules.kind("bass").Color = tidyGreen
	saveStudioRules(t, service, studio, onStudio, TidyRulesSaved)
	saveTidyRules(t, service, song, onSong, TidyRulesChangedElsewhere)

	onStudio = readStudioRules(t, service, studio)
	onSong = readTidyRules(t, service, song)
	onSong.Rules.kind("drums").Color = tidyGreen
	saveTidyRules(t, service, song, onSong, TidyRulesSaved)
	saveStudioRules(t, service, studio, onStudio, TidyRulesChangedElsewhere)
	if view := readStudioRules(t, service, studio); view.Rules.kind("drums").Color != tidyGreen || view.Rules.kind("bass").Color != tidyGreen {
		t.Fatalf("a refused save changed the rules: %+v", view.Rules.Kinds)
	}
}

func TestStudioLeavesUnreadableFilesAlone(t *testing.T) {
	service := &Service{}
	song := tidyRulesHost(t, "Mix.rpp")
	studio := studioRulesHost(song, t.TempDir())
	if err := os.MkdirAll(studio.PluginDataRoot, 0o750); err != nil {
		t.Fatal(err)
	}
	// The types of the projects are not the Studio's: a damaged file of them
	// changes nothing here.
	types := filepath.Join(studio.PluginDataRoot, tidyProjectTypesFileName)
	if err := os.WriteFile(types, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	view := readStudioRules(t, service, studio)
	if view.Unreadable {
		t.Fatal("the types of the projects made the rules unreadable")
	}
	saveStudioRules(t, service, studio, view, TidyRulesSaved)

	rules := filepath.Join(studio.PluginDataRoot, tidyRulesFileName)
	if err := os.WriteFile(rules, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	view = readStudioRules(t, service, studio)
	if !view.Unreadable || view.File != rules || !reflect.DeepEqual(view.Rules, view.Standard) {
		t.Fatalf("unreadable view = %+v", view)
	}
	saveStudioRules(t, service, studio, view, TidyRulesUnreadable)
	for _, path := range []string{types, rules} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
			t.Fatalf("%s = %q, %v", path, data, err)
		}
	}
}

func TestStudioPreviewIsAlwaysTheSample(t *testing.T) {
	service := &Service{}
	song := tidyRulesHost(t, "Mix.rpp")
	view := readStudioRules(t, service, studioRulesHost(song, t.TempDir()))
	view.Rules.kind("drums").Color = tidyGreen
	preview, err := service.PreviewStudioRules(TidyRulesPreviewInput{Rules: view.Rules, TypeID: "mixing"})
	if err != nil || !preview.Sample || preview.Total != 14 || *preview.Tracks[0].Color != tidyGreen {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	checkTidyOutput(t, "studio.rules.preview", preview)
}

// A song whose project file is gone refuses as it always did. It must not fall
// back to the Studio's page.
func TestSongRulesStillNeedTheProjectFile(t *testing.T) {
	service := &Service{}
	studio := studioRulesHost(tidyRulesHost(t, "Mix.rpp"), t.TempDir())
	if _, err := service.ReadTidyRules(studio); err == nil {
		t.Fatal("the song's page opened without a project file")
	}
	if _, err := service.SaveTidyRules(studio, TidyRulesSaveInput{Revision: tidyNoRulesRevision}); err == nil {
		t.Fatal("the song's page saved without a project file")
	}
}

// The pop-up is declared beside the catalog. Ori keeps a copy of the catalog's
// own declaration in the Studio, so nothing of the pop-up may be in it, and no
// assistant is offered these operations.
func TestStudioPopUpDeclaration(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".ori-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Surface struct {
			Label      string         `json:"label"`
			EntryAsset string         `json:"entry_asset"`
			ServiceID  string         `json:"service_id"`
			Modal      map[string]int `json:"modal"`
			Operations []string       `json:"operations"`
		} `json:"resource_catalog_surface"`
		Catalog      map[string]any   `json:"resource_catalog"`
		Capabilities []map[string]any `json:"capabilities"`
		Services     []struct {
			Operations []struct {
				ID     string          `json:"id"`
				Policy string          `json:"policy"`
				Scopes []string        `json:"scopes"`
				Input  json.RawMessage `json:"input_schema"`
			} `json:"operations"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	wanted := []string{"studio.rules.read", "studio.rules.preview", "studio.rules.save"}
	if s := manifest.Surface; s.Label != "Session rules" || s.EntryAsset != "ui/session-rules/index.html" || s.ServiceID != "reaper-service" ||
		s.Modal["width"] != 1100 || s.Modal["height"] != 760 || !slices.Equal(s.Operations, wanted) {
		t.Fatalf("pop-up = %+v", s)
	}
	if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(manifest.Surface.EntryAsset))); err != nil {
		t.Fatal(err)
	}
	rest, _ := json.Marshal([]any{manifest.Catalog, manifest.Capabilities})
	for _, operation := range wanted {
		if strings.Contains(string(rest), operation) {
			t.Fatalf("%s is named outside the pop-up", operation)
		}
	}
	// Each takes exactly what the song's operation takes.
	inputs, policies := map[string]string{}, map[string]string{}
	for _, operation := range manifest.Services[0].Operations {
		inputs[operation.ID] = string(operation.Input)
		scopes, _ := json.Marshal(operation.Scopes)
		policies[operation.ID] = operation.Policy + string(scopes)
	}
	for _, verb := range []string{"read", "preview", "save"} {
		studio, song := "studio.rules."+verb, "tidy.rules."+verb
		if inputs[studio] == "" || inputs[studio] != inputs[song] || policies[studio] != policies[song] {
			t.Fatalf("%s differs from %s", studio, song)
		}
	}
}
