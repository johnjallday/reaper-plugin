package reaper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func suggestedAt(t *testing.T, service *Service, host HostContext, stage string) *TidyTypeSuggestion {
	t.Helper()
	host.ProjectStage = stage
	status, err := service.TidyStatus(host)
	if err != nil {
		t.Fatal(err)
	}
	checkTidyOutput(t, "tidy.status", status)
	return status.SuggestedType
}

func TestTidySuggestsTheTypeOfTheSongsStage(t *testing.T) {
	added := func(id, name string) func(*TidyRuleSet) {
		return func(rules *TidyRuleSet) {
			rules.Types = append(rules.Types, TidyTypeRule{ID: id, Name: name, Order: rules.kindIDs(), NameStyle: TidyNamesKeep, Groups: []string{}})
		}
	}
	renamed := func(id, name string) func(*TidyRuleSet) {
		return func(rules *TidyRuleSet) { rules.typeRule(id).Name = name }
	}
	removed := func(id string) func(*TidyRuleSet) {
		return func(rules *TidyRuleSet) {
			rules.Types = slices.DeleteFunc(rules.Types, func(rule TidyTypeRule) bool { return rule.ID == id })
		}
	}
	standard := map[string]string{
		"idea": "production", "writing": "production", "recording": "production", "editing": "production",
		"mixing": "mixing", "mastering": "mixing",
		// No stage, and words that are none of the six.
		"": "", "released": "", "Mixing": "", "mixing ": "",
	}
	for name, test := range map[string]struct {
		edits []func(*TidyRuleSet)
		want  map[string]string
	}{
		"the standard types":      {nil, standard},
		"the standard type named": {[]func(*TidyRuleSet){renamed("mixing", "Final mix")}, standard},
		"the standard Mixing type removed": {[]func(*TidyRuleSet){removed("mixing")},
			map[string]string{"mixing": "", "mastering": "", "editing": "production"}},
		"the standard Production type removed": {[]func(*TidyRuleSet){removed("production")},
			map[string]string{"writing": "", "mixing": "mixing"}},
		"a type named as a stage": {[]func(*TidyRuleSet){added("type-master", "MASTERING")},
			map[string]string{"mastering": "type-master", "mixing": "mixing", "editing": "production"}},
		"a type named as a stage, the standard one removed": {[]func(*TidyRuleSet){removed("mixing"), added("type-mine", "mixing")},
			map[string]string{"mixing": "type-mine", "mastering": ""}},
		"a type that only holds the word": {[]func(*TidyRuleSet){added("type-near", "Mastering prep")},
			map[string]string{"mastering": "mixing"}},
		"a type named as a word that is no stage": {[]func(*TidyRuleSet){added("type-done", "Released")},
			map[string]string{"released": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			service, host := &Service{}, tidyRulesHost(t, "Song.rpp")
			view := readTidyRules(t, service, host)
			for _, edit := range test.edits {
				edit(&view.Rules)
			}
			if len(test.edits) > 0 {
				saveTidyRules(t, service, host, view, TidyRulesSaved)
			}
			for stage, want := range test.want {
				got := suggestedAt(t, service, host, stage)
				if want == "" {
					if got != nil {
						t.Errorf("at %q %+v is suggested", stage, got)
					}
					continue
				}
				if got == nil || got.ID != want {
					t.Errorf("at %q the suggestion is %+v, want %q", stage, got, want)
					continue
				}
				typeName, label := view.Rules.typeRule(want).Name, strings.ToUpper(stage[:1])+stage[1:]
				if got.Reason != typeName+" is suggested because this song's stage in the Base is "+label+"." {
					t.Errorf("at %q the reason is %q", stage, got.Reason)
				}
			}
		})
	}
}

func TestTidySuggestionChoosesAndKeepsNothing(t *testing.T) {
	service, host := &Service{}, tidyRulesHost(t, "Song.rpp")
	unasked := tidyRulesIDFor(t, host)
	host.ProjectStage = "mixing"
	if suggested := suggestedAt(t, service, host, "mixing"); suggested == nil {
		t.Fatal("nothing is suggested")
	}
	// Until the press the rules for every session are in force, as with no stage.
	rules, err := tidyRulesFor(host)
	if err != nil || rules.typeRule != nil || rules.note != tidyNoTypeNote || rules.id != unasked {
		t.Fatalf("a suggestion put rules in force: %+v, %v", rules, err)
	}
	if entries, err := os.ReadDir(host.PluginDataRoot); err == nil && len(entries) != 0 {
		t.Fatalf("a suggestion wrote %v", entries)
	}
	// Another type than the suggested one is kept like any answer, and what is kept
	// does not say what was suggested or at which stage.
	chooseTidyType(t, service, host, "production", TidyTypeChosen)
	data, err := os.ReadFile(filepath.Join(host.PluginDataRoot, tidyProjectTypesFileName))
	if err != nil {
		t.Fatal(err)
	}
	var kept struct {
		Projects []map[string]any `json:"projects"`
	}
	if err := json.Unmarshal(data, &kept); err != nil || len(kept.Projects) != 1 || len(kept.Projects[0]) != 3 ||
		kept.Projects[0]["type_id"] != "production" || strings.Contains(string(data), "mixing") {
		t.Fatalf("kept %s, %v", data, err)
	}
	// Once a type is chosen, no stage suggests anything.
	for _, stage := range []string{"mixing", "mastering", "idea"} {
		if suggested := suggestedAt(t, service, host, stage); suggested != nil {
			t.Fatalf("at %s, with a type chosen: %+v", stage, suggested)
		}
	}
}

func TestTidySuggestsNothingFromFilesItCannotRead(t *testing.T) {
	for _, name := range []string{tidyRulesFileName, tidyProjectTypesFileName} {
		service, host := &Service{}, tidyRulesHost(t, "Song.rpp")
		if err := os.MkdirAll(host.PluginDataRoot, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(host.PluginDataRoot, name), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if suggested := suggestedAt(t, service, host, "mixing"); suggested != nil {
			t.Fatalf("with an unreadable %s: %+v", name, suggested)
		}
	}
}

// Ori tells the stage to the operations that ask for it, so the manifest is what
// keeps it to the one status that the pop-up reads.
func TestOnlyTheTidyStatusAsksForTheStage(t *testing.T) {
	data, err := os.ReadFile("../../.ori-plugin/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		RequiresHostFeatures []string `json:"requires_host_features"`
		Capabilities         []struct {
			AgentOperations []string `json:"agent_operations"`
		} `json:"capabilities"`
		Services []struct {
			Operations []struct {
				ID          string   `json:"id"`
				HostContext []string `json:"host_context"`
			} `json:"operations"`
		} `json:"services"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	var asking []string
	for _, operation := range manifest.Services[0].Operations {
		if operation.HostContext != nil {
			asking = append(asking, operation.ID+":"+strings.Join(operation.HostContext, ","))
		}
	}
	if !slices.Equal(asking, []string{"tidy.status:project_stage"}) || !slices.Contains(manifest.RequiresHostFeatures, "project_stage_v1") {
		t.Fatalf("asking = %v, features = %v", asking, manifest.RequiresHostFeatures)
	}
	for _, capability := range manifest.Capabilities {
		if slices.Contains(capability.AgentOperations, "tidy.status") {
			t.Fatal("an assistant can read the status that names the stage")
		}
	}
}
