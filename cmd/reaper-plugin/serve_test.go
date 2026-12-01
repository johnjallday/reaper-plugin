package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fixtureHome is a home directory that holds a REAPER installation in the
// user's own Applications folder and a per-user resource folder with two
// project templates, one track template and a file that is not a template.
// The service is pointed at it, so the test never reads the developer's own
// REAPER settings.
func fixtureHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	contents := filepath.Join(home, "Applications", "REAPER.app", "Contents")
	resource := filepath.Join(home, "Library", "Application Support", "REAPER")
	for _, dir := range []string{contents, filepath.Join(resource, "ProjectTemplates"), filepath.Join(resource, "TrackTemplates")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	info := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleShortVersionString</key><string>7.28.0_fixture</string></dict></plist>
`
	files := map[string]string{
		filepath.Join(contents, "Info.plist"):                                info,
		filepath.Join(resource, "ProjectTemplates", "Band Session.RPP"):      "<REAPER_PROJECT\n>\n",
		filepath.Join(resource, "ProjectTemplates", "Vocal & Comp.RPP"):      "<REAPER_PROJECT\n>\n",
		filepath.Join(resource, "ProjectTemplates", "notes.txt"):             "not a template",
		filepath.Join(resource, "TrackTemplates", "Drum Bus.RTrackTemplate"): "<TRACK\n>\n",
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestPrivateServiceConformsToMCPStdioAndDeclaredHealthOperation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "run", ".", "serve") // #nosec G204 -- fixed test command/arguments
	fixture := fixtureHome(t)
	command.Env = append(os.Environ(), "REAPER_PLUGIN_HOME="+fixture)
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "reaper-plugin-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "service.version",
		Arguments: map[string]any{
			"protocol_version": 1,
			"operation_id":     "service.version",
			"context":          map[string]any{"workspace_id": "fixture"},
			"input":            map[string]any{},
		},
	})
	if err != nil || result.IsError {
		t.Fatalf("service.version = %+v, %v", result, err)
	}
	content, ok := result.StructuredContent.(map[string]any)
	if !ok || content["name"] != "reaper-plugin" || content["protocol_version"] != float64(1) || content["healthy"] != true {
		t.Fatalf("structured health = %#v", result.StructuredContent)
	}

	// The profile read is called by the host itself with an empty context: no
	// workspace, project or scope.
	read := func(input map[string]any) (*sdkmcp.CallToolResult, error) {
		return session.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: "profile.read",
			Arguments: map[string]any{
				"protocol_version": 1,
				"operation_id":     "profile.read",
				"context": map[string]any{
					"workspace_id": "", "workspace_root": "", "project_entry": "", "plugin_data_root": "", "scopes": []string{},
				},
				"input": input,
			},
		})
	}

	// Asked for installation and version only, it names no template.
	result, err = read(map[string]any{"include_templates": false})
	if err != nil || result.IsError {
		t.Fatalf("profile.read = %+v, %v", result, err)
	}
	facts, ok := result.StructuredContent.(map[string]any)
	if !ok || facts["app"] != "REAPER" || facts["installed"] != true {
		t.Fatalf("structured profile facts = %#v", result.StructuredContent)
	}
	if version, _ := facts["version"].(string); version == "" {
		t.Fatalf("no version in %#v", facts)
	}
	if _, listed := facts["templates"]; listed || facts["truncated"] != false || facts["templates_available"] == nil {
		t.Fatalf("a version-only read named templates: %#v", facts)
	}

	// Asked for templates, the answer crosses the service's own declared
	// output shape with a populated list.
	result, err = read(map[string]any{"include_templates": true})
	if err != nil || result.IsError {
		t.Fatalf("profile.read with templates = %+v, %v", result, err)
	}
	facts, ok = result.StructuredContent.(map[string]any)
	if !ok || facts["app"] != "REAPER" {
		t.Fatalf("structured profile facts = %#v", result.StructuredContent)
	}
	// A computer whose system REAPER is a portable installation keeps its
	// settings beside the application, not in the fixture home; the names
	// below are then that installation's, and only the shape is checked.
	if _, err := os.Lstat("/Applications/reaper.ini"); err != nil {
		listed, _ := facts["templates"].([]any)
		got := make([]string, 0, len(listed))
		for _, entry := range listed {
			template, _ := entry.(map[string]any)
			kind, _ := template["kind"].(string)
			name, _ := template["name"].(string)
			file, _ := template["file"].(string)
			if _, hasTime := template["modified_at"].(string); !hasTime || file == "" {
				t.Fatalf("template = %#v", template)
			}
			got = append(got, kind+":"+name)
		}
		want := []string{"project:Band Session", "project:Vocal & Comp", "track:Drum Bus"}
		if len(got) != len(want) {
			t.Fatalf("templates = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("templates = %v, want %v", got, want)
			}
		}
		if facts["truncated"] != false || facts["templates_available"] != true {
			t.Fatalf("facts = %#v", facts)
		}
	}

	// The one input is required: a call without it is refused, not defaulted.
	if result, err = read(map[string]any{}); err == nil && !result.IsError {
		t.Fatalf("profile.read without include_templates was accepted: %#v", result.StructuredContent)
	}
	if result, err = read(map[string]any{"include_templates": true, "folder": "/Users/me"}); err == nil && !result.IsError {
		t.Fatalf("profile.read with an extra input was accepted: %#v", result.StructuredContent)
	}

	// The sheet fill is called by the host with an empty context too,
	// needs no running REAPER and no Web Remote, and its answer crosses the
	// service's own declared output shape.
	songDir := t.TempDir()
	song := filepath.Join(songDir, "Song.rpp")
	project := "<REAPER_PROJECT 0.1 \"7.28\" 1\n  TEMPO 96 4 4\n  MARKER 1 4 Intro 0\n  <TRACK\n    NAME \"Lead Vox\"\n    <ITEM\n      POSITION 1\n      LENGTH 9.5\n    >\n  >\n>\n"
	if err := os.WriteFile(song, []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	details := []string{"tempo_bpm", "tempo_varies", "length_seconds", "track_count"}
	every := append(append([]string{}, details...), "track_names", "markers")
	fill := func(columns []string, extra map[string]any) (*sdkmcp.CallToolResult, error) {
		input := map[string]any{
			"schema_version": 1, "columns": columns, "max_file_bytes": 33554432,
			"files": []map[string]any{
				{"id": 0, "format": "reaper", "path": song, "size": len(project)},
				{"id": 1, "format": "reaper", "path": filepath.Join(songDir, "Gone.rpp"), "size": 10},
			},
		}
		for key, value := range extra {
			input[key] = value
		}
		return session.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: "sheet.fill",
			Arguments: map[string]any{
				"protocol_version": 1, "operation_id": "sheet.fill",
				"context": map[string]any{"workspace_id": "", "workspace_root": "", "project_entry": "", "plugin_data_root": "", "scopes": []string{}}, "input": input,
			},
		})
	}
	result, err = fill(every, nil)
	if err != nil || result.IsError {
		t.Fatalf("sheet.fill = %+v, %v", result, err)
	}
	answer, _ := result.StructuredContent.(map[string]any)
	entriesRead, _ := answer["files"].([]any)
	if answer["schema_version"] != float64(1) || len(entriesRead) != 2 {
		t.Fatalf("filled = %#v", answer)
	}
	first, _ := entriesRead[0].(map[string]any)
	second, _ := entriesRead[1].(map[string]any)
	cells, _ := first["cells"].(map[string]any)
	trackNames, _ := cells["track_names"].(map[string]any)
	tracks, _ := trackNames["items"].([]any)
	markers, _ := cells["markers"].(map[string]any)
	points, _ := markers["items"].([]any)
	if first["result"] != "read" || cells["tempo_bpm"] != float64(96) || cells["length_seconds"] != 10.5 || cells["track_count"] != float64(1) ||
		len(tracks) != 1 || tracks[0] != "Lead Vox" || len(points) != 1 || markers["left_out"] != float64(0) || len(cells) != 6 {
		t.Fatalf("first file = %#v", first)
	}
	if len(second) != 2 || second["id"] != float64(1) || second["result"] != "failed" {
		t.Fatalf("second file = %#v", second)
	}
	result, err = fill(details, nil)
	if err != nil || result.IsError {
		t.Fatalf("sheet.fill without names = %+v, %v", result, err)
	}
	answer, _ = result.StructuredContent.(map[string]any)
	entriesRead, _ = answer["files"].([]any)
	first, _ = entriesRead[0].(map[string]any)
	if cells, _ = first["cells"].(map[string]any); len(cells) != 4 {
		t.Fatalf("a details-only fill named something: %#v", first)
	}
	for name, extra := range map[string]map[string]any{
		"an extra input":    {"follow_links": true},
		"schema_version 2":  {"schema_version": 2},
		"an unknown column": {"columns": []string{"key"}},
		"no columns":        {"columns": []string{}},
	} {
		if result, err = fill(every, extra); err == nil && !result.IsError {
			t.Fatalf("sheet.fill with %s was accepted: %#v", name, result.StructuredContent)
		}
	}
	if result, err = session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project.facts.read", Arguments: map[string]any{}}); err == nil && !result.IsError {
		t.Fatalf("the retired read still answers: %#v", result.StructuredContent)
	}

	// The catalog operations are machine-level too. The sources answer names
	// the fixture's folders; the inventory pages one of them.
	call := func(name string, input map[string]any) (map[string]any, *sdkmcp.CallToolResult, error) {
		result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: name,
			Arguments: map[string]any{
				"protocol_version": 1, "operation_id": name,
				"context": map[string]any{"workspace_id": "", "workspace_root": "", "project_entry": "", "plugin_data_root": "", "scopes": []string{}},
				"input":   input,
			},
		})
		if err != nil || result.IsError {
			return nil, result, err
		}
		content, _ := result.StructuredContent.(map[string]any)
		return content, result, nil
	}
	sources, result, err := call("studio.sources.read", map[string]any{"schema_version": 1})
	if err != nil || result.IsError {
		t.Fatalf("studio.sources.read = %+v, %v", result, err)
	}
	installation, _ := sources["installation"].(map[string]any)
	installationID, _ := installation["id"].(string)
	if sources["schema_version"] != float64(1) || len(installationID) < 8 || installation["layout"] == nil || installation["app_installed"] == nil {
		t.Fatalf("installation = %#v", installation)
	}
	listed, _ := sources["sources"].([]any)
	states := map[string]string{}
	for _, item := range listed {
		source, _ := item.(map[string]any)
		id, _ := source["id"].(string)
		state, _ := source["state"].(string)
		states[id] = state
	}
	if len(states) != 5 || states["project_templates"] != "ready" || states["track_templates"] != "ready" || states["reaper_scripts"] != "absent" || states["ori_scripts"] != "absent" {
		t.Fatalf("source states = %v", states)
	}
	if _, err := os.Lstat("/Applications/reaper.ini"); err != nil && states["audio_plugins"] != "web_remote_off" {
		t.Fatalf("audio_plugins = %s with no Web Remote configured under the fixture home", states["audio_plugins"])
	}
	if _, err := os.Lstat(filepath.Join(fixture, "Library", "Application Support", "REAPER", "Scripts")); !os.IsNotExist(err) {
		t.Fatal("reporting an absent source created its folder")
	}

	inventory, result, err := call("studio.inventory.read", map[string]any{
		"schema_version": 1, "installation_id": installationID, "source_id": "project_templates", "cursor": "", "limit": 256,
	})
	if err != nil || result.IsError {
		t.Fatalf("studio.inventory.read = %+v, %v", result, err)
	}
	entries, _ := inventory["entries"].([]any)
	names := make([]string, 0, len(entries))
	for _, item := range entries {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		facts, hasFacts := entry["facts"].([]any)
		if !hasFacts || len(facts) != 0 || entry["kind"] != "project_template" {
			t.Fatalf("entry = %#v", entry)
		}
		names = append(names, name)
	}
	coverage, _ := inventory["coverage"].(map[string]any)
	if inventory["state"] != "ok" || inventory["installation_id"] != installationID || inventory["next_cursor"] != "" ||
		len(names) != 2 || names[0] != "Band Session" || names[1] != "Vocal & Comp" || coverage["visited"] != float64(3) {
		t.Fatalf("inventory = %#v", inventory)
	}
	if _, result, err = call("studio.inventory.read", map[string]any{"schema_version": 1, "installation_id": installationID, "source_id": "project_templates", "cursor": "", "limit": 0}); err == nil && !result.IsError {
		t.Fatal("an out-of-range limit was accepted")
	}

	// A folder the owner added (contract §4.5) travels by its canonical path
	// and comes back as one more file source, read by the same walker.
	resolvedHome, err := filepath.EvalSymlinks(fixture)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(resolvedHome, "Music", "Templates Archive")
	if err := os.MkdirAll(filepath.Join(archive, "Live"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archive, "Live", "Drum room.RPP"), []byte("<REAPER_PROJECT\n>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("templates\x00" + archive))
	folderID := "folder_" + hex.EncodeToString(digest[:8])
	folder := map[string]any{"id": folderID, "category": "templates", "path": archive}
	sources, result, err = call("studio.sources.read", map[string]any{"schema_version": 1, "folders": []any{folder}})
	if err != nil || result.IsError {
		t.Fatalf("studio.sources.read with a folder = %+v, %v", result, err)
	}
	listed, _ = sources["sources"].([]any)
	var answered map[string]any
	for _, item := range listed {
		source, _ := item.(map[string]any)
		if source["id"] == folderID {
			answered = source
		}
	}
	if len(listed) != 6 || answered == nil || answered["category"] != "templates" || answered["access"] != "file" || answered["state"] != "ready" ||
		answered["label"] != "Templates Archive" || answered["location"] != "~/Music/Templates Archive" {
		t.Fatalf("folder source = %#v among %d sources", answered, len(listed))
	}
	inventory, result, err = call("studio.inventory.read", map[string]any{
		"schema_version": 1, "installation_id": installationID, "source_id": folderID, "cursor": "", "limit": 256,
		"folder": map[string]any{"category": "templates", "path": archive},
	})
	if err != nil || result.IsError {
		t.Fatalf("studio.inventory.read of a folder = %+v, %v", result, err)
	}
	entries, _ = inventory["entries"].([]any)
	entry, _ := entries[0].(map[string]any)
	if inventory["state"] != "ok" || len(entries) != 1 || entry["native_id"] != "Live/Drum room.RPP" || entry["kind"] != "project_template" {
		t.Fatalf("folder inventory = %#v", inventory)
	}
	inventory, result, err = call("studio.inventory.read", map[string]any{
		"schema_version": 1, "installation_id": installationID, "source_id": folderID, "cursor": "", "limit": 256,
	})
	if err != nil || result.IsError || inventory["state"] != "unsupported" {
		t.Fatalf("a folder page without its folder = %#v, %+v, %v", inventory, result, err)
	}
}
