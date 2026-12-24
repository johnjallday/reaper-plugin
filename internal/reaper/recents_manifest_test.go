package reaper

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// agreedProjectRecentsDeclaration is the operation as it was agreed, value for
// value. A change here is a contract change Ori must mirror.
const agreedProjectRecentsDeclaration = `{
  "id": "project.recents.read",
  "policy": "read_only",
  "timeout_class": "fast",
  "max_output_bytes": 4096,
  "scopes": [],
  "input_schema": {
    "type": "object", "additionalProperties": false, "required": ["nonce", "candidate_keys"],
    "properties": {
      "nonce": {"type": "string", "minLength": 32, "maxLength": 32},
      "candidate_keys": {"type": "array", "minItems": 1, "maxItems": 256, "items": {"type": "string", "minLength": 64, "maxLength": 64}}
    }
  },
  "output_schema": {
    "type": "object", "additionalProperties": false, "required": ["complete", "indices"],
    "properties": {
      "complete": {"type": "boolean"},
      "indices": {"type": "array", "maxItems": 256, "items": {"type": "integer", "minimum": 0, "maximum": 255}}
    }
  }
}`

func repositoryJSON(t *testing.T, elements ...string) any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, elements...)...)) // #nosec G304 -- fixed repository files
	if err != nil {
		t.Fatal(err)
	}
	return recentsJSON(t, data)
}

func recentsJSON(t *testing.T, data []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestProjectRecentsIsDeclaredExactlyAsAgreed(t *testing.T) {
	manifest, _ := repositoryJSON(t, ".ori-plugin", "plugin.json").(map[string]any)
	services, _ := manifest["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("%d services", len(services))
	}
	service, _ := services[0].(map[string]any)
	operations, _ := service["operations"].([]any)
	declared := 0
	for _, item := range operations {
		operation, _ := item.(map[string]any)
		if operation["id"] != ProjectRecentsOperation {
			continue
		}
		declared++
		if want := recentsJSON(t, []byte(agreedProjectRecentsDeclaration)); !reflect.DeepEqual(operation, want) {
			t.Errorf("declared operation = %v", operation)
		}
	}
	if declared != 1 || service["id"] != "reaper-service" {
		t.Fatalf("declared %d times in %v", declared, service["id"])
	}

	// The bounds the service compiles in are the declared ones, and the schema
	// it advertises wraps exactly the declared input.
	agreed, _ := recentsJSON(t, []byte(agreedProjectRecentsDeclaration)).(map[string]any)
	if agreed["max_output_bytes"] != float64(maxRecentsOutputBytes) {
		t.Errorf("max_output_bytes = %v", agreed["max_output_bytes"])
	}
	var input schemaNode
	encoded, err := json.Marshal(agreed["input_schema"])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &input); err != nil {
		t.Fatal(err)
	}
	input.closed(t, "input")
	intBound(t, "candidate_keys maxItems", input.Properties["candidate_keys"].MaxItems, maxRecentsKeys)
	intBound(t, "nonce maxLength", input.Properties["nonce"].MaxLength, 2*recentsNonceBytes)
	advertised, _ := recentsJSON(t, []byte(ProjectRecentsCallSchema)).(map[string]any)
	properties, _ := advertised["properties"].(map[string]any)
	if !reflect.DeepEqual(properties["input"], agreed["input_schema"]) || advertised["additionalProperties"] != false {
		t.Errorf("advertised schema = %v", advertised)
	}
}

// Only the host calls the operation. Nothing in either manifest, a blueprint,
// a surface, a skill or a wire fixture names it outside its declaration, so no
// agent list, surface binding, runtime or setup provider, catalog, facts key
// or template can reach it.
func TestNothingReferencesProjectRecents(t *testing.T) {
	manifest, _ := repositoryJSON(t, ".ori-plugin", "plugin.json").(map[string]any)
	services, _ := manifest["services"].([]any)
	service, _ := services[0].(map[string]any)
	operations, _ := service["operations"].([]any)
	service["operations"] = slices.DeleteFunc(operations, func(item any) bool {
		operation, _ := item.(map[string]any)
		return operation["id"] == ProjectRecentsOperation
	})
	rest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rest), "recents") {
		t.Fatal("the manifest names the operation outside its declaration")
	}

	// No new top-level key, host feature or protocol came with it. (The
	// Studio's pop-up brought resource_catalog_surface and its feature in 0.19.0,
	// and the stage that tidy.status asks for brought project_stage_v1 in 0.22.0.)
	keys := sortedKeys(manifest)
	if !slices.Equal(keys, []string{"blueprints", "capabilities", "home_profile_facts", "name", "protocol", "requires_host_features", "resource_catalog", "resource_catalog_surface", "schema_version", "services", "setup_quests", "sheet_fill", "version"}) {
		t.Errorf("manifest keys = %v", keys)
	}
	if features, _ := manifest["requires_host_features"].([]any); len(features) != 10 {
		t.Errorf("host features = %v", features)
	}
	if manifest["schema_version"] != float64(1) || !reflect.DeepEqual(manifest["protocol"], map[string]any{"min": float64(1), "max": float64(1)}) {
		t.Errorf("schema %v, protocol %v", manifest["schema_version"], manifest["protocol"])
	}

	root := filepath.Join("..", "..")
	for _, name := range []string{".mcp.json", filepath.Join(".claude-plugin", ".mcp.json"), ".codex-plugin"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Errorf("%s would expose the private service: %v", name, err)
		}
	}
	for _, folder := range []string{".claude-plugin", "blueprints", "protocol", "skills", "ui"} {
		err := filepath.WalkDir(filepath.Join(root, folder), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() {
				return walkErr
			}
			data, err := os.ReadFile(path) // #nosec G304 G122 -- files of this repository
			if err != nil {
				return err
			}
			if strings.Contains(string(data), ProjectRecentsOperation) || strings.Contains(string(data), "mcpServers") {
				t.Errorf("%s names the operation or an MCP server", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
