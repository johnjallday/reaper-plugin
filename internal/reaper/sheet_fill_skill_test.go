package reaper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The skill a fill run is given says how to use the one tool and when to stop,
// and offers no other way to a project. It is listed on the role the Home's
// recorded assistant holds, which is where the host looks for it.
func TestSheetFillSkillIsTheOneTheAssistantsRoleLists(t *testing.T) {
	root := filepath.Join("..", "..")
	skill, err := os.ReadFile(filepath.Join(root, "skills", "reaper-sheet-fill", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(skill)
	if !strings.HasPrefix(text, "---\nname: reaper-sheet-fill\ndescription: ") {
		t.Fatalf("skill frontmatter is malformed:\n%s", text[:min(len(text), 120)])
	}
	for _, phrase := range []string{
		"`fill_rows` with no argument first", "at most 20 `failed_rows`", "at most twice by itself",
		"`too_large`, `unreadable` and `changed`", "Stop when nothing is left to try",
		"no shell, no Web Remote, no other tool", "You write no value yourself", "never fill a gap with\na guess",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("skill lacks %q", phrase)
		}
	}
	for _, forbidden := range []string{"curl ", "~/.ori-reaper", "inbox.lua", "runner.id", "sheet.fill", ".rpp", "read_listed_songs"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("skill offers another way: %q", forbidden)
		}
	}
	// The run pays for it on each of its few calls.
	if len(text) > 2400 {
		t.Errorf("skill is %d bytes", len(text))
	}
	readme, err := os.ReadFile(filepath.Join(root, "skills", "README.md"))
	if err != nil || !strings.Contains(string(readme), "[`reaper-sheet-fill`](reaper-sheet-fill/SKILL.md)") {
		t.Fatalf("skills README does not list the fill skill: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(root, "blueprints", "reaper-song", "template.json"))
	if err != nil {
		t.Fatal(err)
	}
	var template struct {
		Tools struct {
			Skills []string `json:"skills"`
		} `json:"tools"`
		AssistantProject struct {
			Version int `json:"version"`
			Roles   []struct {
				ID     string   `json:"id"`
				Skills []string `json:"skills"`
			} `json:"roles"`
		} `json:"assistant_project"`
	}
	if err := json.Unmarshal(data, &template); err != nil {
		t.Fatal(err)
	}
	roles := template.AssistantProject.Roles
	if template.AssistantProject.Version != 1 || len(roles) != 1 || roles[0].ID != "reaper-assistant" ||
		!slices.Equal(roles[0].Skills, []string{"reaper-session-setup", "reaper-project-tidy", "reaper-sheet-fill"}) {
		t.Fatalf("team version %d, roles %+v", template.AssistantProject.Version, roles)
	}
	// It is for a Home's fill, not for the song workspace itself.
	if slices.Contains(template.Tools.Skills, "reaper-sheet-fill") {
		t.Fatal("the song workspace binds the fill skill")
	}
}
