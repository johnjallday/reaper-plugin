package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The service is a real process here, pointed at a fixture home. A portable
// REAPER in the system Applications folder keeps its configuration beside the
// application, which no home directory isolates, so the test runs only where
// that file is absent. A link of that name, even a dangling one, counts.
func TestProjectRecentsThroughThePrivateService(t *testing.T) {
	if _, err := os.Lstat("/Applications/reaper.ini"); !os.IsNotExist(err) {
		t.Skip("a portable REAPER configuration may exist on this computer")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	fixture := fixtureHome(t)
	const nonce = "000102030405060708090a0b0c0d0e0f"
	key := func(path string) string {
		raw, err := hex.DecodeString(nonce)
		if err != nil {
			t.Fatal(err)
		}
		mac := hmac.New(sha256.New, raw)
		_, _ = mac.Write([]byte(path))
		return hex.EncodeToString(mac.Sum(nil))
	}
	const first, second, unrelated = "/Fixture/A/Song.rpp", "/Fixture/B/Song.rpp", "/Private-Elsewhere/Song.rpp"
	config := filepath.Join(fixture, "Library", "Application Support", "REAPER", "reaper.ini")
	write := func(content string) {
		if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var diagnostics bytes.Buffer
	binary := filepath.Join(t.TempDir(), "reaper-plugin")
	if output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput(); err != nil { // #nosec G204 -- fixed test command
		t.Fatalf("build: %v\n%s", err, output)
	}
	command := exec.CommandContext(ctx, binary, "serve") // #nosec G204 -- the binary built above
	command.Env = append(os.Environ(), "REAPER_PLUGIN_HOME="+fixture)
	command.Stderr = &diagnostics
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "reaper-plugin-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wire bytes.Buffer
	call := func(arguments any) *sdkmcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project.recents.read", Arguments: arguments})
		if err != nil {
			t.Fatalf("transport error: %v", err)
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = wire.Write(encoded)
		return result
	}
	arguments := func(host map[string]any, input map[string]any) map[string]any {
		if host == nil {
			host = map[string]any{"workspace_id": "", "workspace_root": "", "project_entry": "", "plugin_data_root": "", "scopes": []string{}}
		}
		return map[string]any{"protocol_version": 1, "operation_id": "project.recents.read", "context": host, "input": input}
	}
	read := func(paths ...string) string {
		t.Helper()
		keys := make([]string, 0, len(paths))
		for _, path := range paths {
			keys = append(keys, key(path))
		}
		result := call(arguments(nil, map[string]any{"nonce": nonce, "candidate_keys": keys}))
		if result.IsError {
			t.Fatalf("a valid call failed: %+v", result)
		}
		encoded, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		// What the host validates and the text beside it are the same answer.
		text, ok := result.Content[0].(*sdkmcp.TextContent)
		if !ok || len(result.Content) != 1 || text.Text != string(encoded) {
			t.Fatalf("content = %+v, structured = %s", result.Content, encoded)
		}
		return string(encoded)
	}

	if got := read(first, second); got != `{"complete":false,"indices":[]}` {
		t.Fatalf("never configured = %s", got)
	}
	write("[reaper]\nnumrecent=3\n[Recent]\nrecent01=" + first + "\nrecent02=" + unrelated + "\nrecent03=" + second + "\n")
	if got := read(first, second); got != `{"complete":true,"indices":[1,0]}` {
		t.Fatalf("two matches = %s", got)
	}
	if got := read("/Fixture/C/Song.rpp"); got != `{"complete":true,"indices":[]}` {
		t.Fatalf("no match = %s", got)
	}
	write("[reaper]\nnumrecent=0\n[Recent]\nrecent01=" + first + "\nrecent02=" + second + "\n")
	if got := read(first, second); got != `{"complete":true,"indices":[]}` {
		t.Fatalf("cleared list = %s", got)
	}
	write("[reaper]\nnumrecent=2\n[Recent]\nrecent01=" + first + "\n")
	if got := read(first, second); got != `{"complete":false,"indices":[]}` {
		t.Fatalf("gap = %s", got)
	}

	// Every invalid call gets the one fixed text, whatever was wrong with it.
	write("[reaper]\nnumrecent=1\n[Recent]\nrecent01=" + first + "\n")
	good := map[string]any{"nonce": nonce, "candidate_keys": []string{key(first)}}
	for name, arguments := range map[string]any{
		"a workspace":       arguments(map[string]any{"workspace_id": "sentinel-value"}, good),
		"a project":         arguments(map[string]any{"project_entry": "/sentinel-value.rpp"}, good),
		"a data root":       arguments(map[string]any{"plugin_data_root": "/sentinel-value"}, good),
		"a scope":           arguments(map[string]any{"scopes": []string{"sentinel-value"}}, good),
		"a wrong type":      arguments(nil, map[string]any{"nonce": 12345678, "candidate_keys": "sentinel-value"}),
		"a path as a key":   arguments(nil, map[string]any{"nonce": nonce, "candidate_keys": []string{"/sentinel-value.rpp"}}),
		"another input":     arguments(nil, map[string]any{"nonce": nonce, "candidate_keys": []string{key(first)}, "sentinel-value": true}),
		"no keys":           arguments(nil, map[string]any{"nonce": nonce, "candidate_keys": []string{}}),
		"no input":          map[string]any{"protocol_version": 1, "operation_id": "project.recents.read", "context": map[string]any{}},
		"another operation": map[string]any{"protocol_version": 1, "operation_id": "sentinel-value", "context": map[string]any{}, "input": good},
		"no arguments":      map[string]any{},
	} {
		result := call(arguments)
		text, ok := result.Content[0].(*sdkmcp.TextContent)
		if !result.IsError || len(result.Content) != 1 || !ok || text.Text != "project recents request is invalid" || result.StructuredContent != nil {
			t.Errorf("%s = %+v", name, result)
		}
	}

	if err := session.Close(); err != nil {
		t.Logf("close: %v", err)
	}
	for _, secret := range []string{"sentinel-value", "/Fixture/", "Private-Elsewhere", "Song.rpp", "reaper.ini", nonce, key(first), key(second), key(unrelated), fixture} {
		if strings.Contains(wire.String(), secret) {
			t.Errorf("an answer carries %q", secret)
		}
	}
	if diagnostics.Len() != 0 {
		t.Errorf("the service wrote diagnostics: %q", diagnostics.String())
	}
}
