package reaper

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

type sheetFillManifest struct {
	Capabilities []struct {
		AgentOperations []string `json:"agent_operations"`
	} `json:"capabilities"`
	Services []struct {
		ID         string `json:"id"`
		Operations []struct {
			ID             string          `json:"id"`
			Policy         string          `json:"policy"`
			Scopes         []string        `json:"scopes"`
			TimeoutClass   string          `json:"timeout_class"`
			MaxOutputBytes int             `json:"max_output_bytes"`
			InputSchema    json.RawMessage `json:"input_schema"`
			OutputSchema   json.RawMessage `json:"output_schema"`
		} `json:"operations"`
	} `json:"services"`
	RequiresHostFeatures []string        `json:"requires_host_features"`
	SheetFill            json.RawMessage `json:"sheet_fill"`
	ProjectFacts         json.RawMessage `json:"project_facts"`
}

// schemaNode is the part of a JSON Schema the manifest uses.
type schemaNode struct {
	Type                 string                `json:"type"`
	Properties           map[string]schemaNode `json:"properties"`
	Required             []string              `json:"required"`
	AdditionalProperties *bool                 `json:"additionalProperties"`
	Items                *schemaNode           `json:"items"`
	MinItems             *int                  `json:"minItems"`
	MaxItems             *int                  `json:"maxItems"`
	MinLength            *int                  `json:"minLength"`
	MaxLength            *int                  `json:"maxLength"`
	Minimum              *float64              `json:"minimum"`
	Maximum              *float64              `json:"maximum"`
	Enum                 []string              `json:"enum"`
}

// closed reports every object in the schema that allows other properties.
func (n schemaNode) closed(t *testing.T, path string) {
	t.Helper()
	if n.Type == "object" && (n.AdditionalProperties == nil || *n.AdditionalProperties) {
		t.Errorf("%s allows other properties", path)
	}
	for name, child := range n.Properties {
		child.closed(t, path+"."+name)
	}
	if n.Items != nil {
		n.Items.closed(t, path+"[]")
	}
}

func readSheetFillManifest(t *testing.T) sheetFillManifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".ori-plugin", "plugin.json")) // #nosec G304 -- fixed repository manifest
	if err != nil {
		t.Fatal(err)
	}
	var manifest sheetFillManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

// A host finds the filler through the manifest: `sheet_fill` names a read-only
// operation of the declared service, the formats and columns it covers, the Home
// whose sheet it fills and the skill the run is given, behind the host feature
// that introduced the key, so an older host refuses the whole contribution
// instead of ignoring it. It is the eighth required feature, the most a host
// accepts.
func TestContributionNamesItsReadOnlySheetFill(t *testing.T) {
	manifest := readSheetFillManifest(t)
	var got, want any
	if err := json.Unmarshal(manifest.SheetFill, &got); err != nil {
		t.Fatal(err)
	}
	const contract = `{"schema_version": 1, "service_id": "reaper-service", "operation": "sheet.fill",
		"formats": ["reaper"], "skill": "reaper-sheet-fill",
		"home": {"provider_plugin_id": "music-project-management", "program_id": "music-producer-assistant", "sheet_schema_version": 1},
		"columns": ["tempo_bpm", "tempo_varies", "length_seconds", "track_count", "track_names", "markers"]}`
	if err := json.Unmarshal([]byte(contract), &want); err != nil {
		t.Fatal(err)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("sheet_fill = %s\nwant %s", gotJSON, wantJSON)
	}
	if manifest.ProjectFacts != nil {
		t.Fatal("the contribution still declares project_facts")
	}
	if n := len(manifest.RequiresHostFeatures); n != 8 || manifest.RequiresHostFeatures[n-1] != "home_sheet_v1" || slices.Contains(manifest.RequiresHostFeatures, "project_facts_v1") {
		t.Fatalf("host features = %v, want home_sheet_v1 as the eighth and no project_facts_v1", manifest.RequiresHostFeatures)
	}
	// The host calls it itself; no agent is offered it.
	for _, capability := range manifest.Capabilities {
		if slices.Contains(capability.AgentOperations, "sheet.fill") {
			t.Fatal("sheet.fill is offered to agents")
		}
	}
	declared := 0
	for _, operation := range manifest.Services[0].Operations {
		if operation.ID == "project.facts.read" {
			t.Fatal("project.facts.read is still declared")
		}
		if operation.ID != "sheet.fill" {
			continue
		}
		declared++
		if operation.Policy != "read_only" || operation.Scopes == nil || len(operation.Scopes) != 0 || operation.TimeoutClass != "long" ||
			operation.MaxOutputBytes != maxSheetFillOutputBytes {
			t.Fatalf("sheet.fill = %+v", operation)
		}
	}
	if declared != 1 || manifest.Services[0].ID != "reaper-service" {
		t.Fatalf("sheet.fill is declared %d times", declared)
	}
}

func sheetFillSchemas(t *testing.T) (schemaNode, schemaNode) {
	t.Helper()
	manifest := readSheetFillManifest(t)
	for _, operation := range manifest.Services[0].Operations {
		if operation.ID != "sheet.fill" {
			continue
		}
		var input, output schemaNode
		if err := json.Unmarshal(operation.InputSchema, &input); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(operation.OutputSchema, &output); err != nil {
			t.Fatal(err)
		}
		return input, output
	}
	t.Fatal("sheet.fill is not declared")
	return schemaNode{}, schemaNode{}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func intBound(t *testing.T, name string, got *int, want int) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s: the manifest declares %v, the service uses %d", name, got, want)
	}
}

func numberRange(t *testing.T, name string, node schemaNode, low, high float64) {
	t.Helper()
	if node.Minimum == nil || node.Maximum == nil || *node.Minimum != low || *node.Maximum != high {
		t.Errorf("%s: the manifest declares %v to %v, the service uses %v to %v", name, node.Minimum, node.Maximum, low, high)
	}
}

// The service checks its input and cuts its answer to bounds compiled into
// it; a host checks both against the bounds the manifest declares. The two
// sets must be the same numbers, every object closed, and every key the
// service can answer declared.
func TestSheetFillBoundsAreTheOnesTheManifestDeclares(t *testing.T) {
	input, output := sheetFillSchemas(t)
	input.closed(t, "input")
	output.closed(t, "output")

	if got := sortedKeys(input.Properties); !slices.Equal(got, []string{"columns", "files", "max_file_bytes", "schema_version"}) ||
		!slices.Equal(input.Required, []string{"schema_version", "columns", "max_file_bytes", "files"}) {
		t.Fatalf("input = %v, required %v", got, input.Required)
	}
	numberRange(t, "schema_version", input.Properties["schema_version"], SheetFillSchemaVersion, SheetFillSchemaVersion)
	numberRange(t, "max_file_bytes", input.Properties["max_file_bytes"], 1, maxProjectFactsFileBytes)
	columns := input.Properties["columns"]
	intBound(t, "columns minItems", columns.MinItems, 1)
	intBound(t, "columns maxItems", columns.MaxItems, len(SheetFillColumns))
	if !slices.Equal(columns.Items.Enum, SheetFillColumns) {
		t.Errorf("columns = %v", columns.Items.Enum)
	}
	files := input.Properties["files"]
	intBound(t, "files minItems", files.MinItems, 1)
	intBound(t, "files maxItems", files.MaxItems, maxSheetFillFiles)
	file := *files.Items
	if !slices.Equal(file.Required, []string{"id", "format", "path", "size"}) || len(file.Properties) != 4 {
		t.Fatalf("input file = %+v", file)
	}
	numberRange(t, "file id", file.Properties["id"], 0, maxSheetFillFileID)
	intBound(t, "format maxLength", file.Properties["format"].MaxLength, maxSheetFillFormatChars)
	intBound(t, "path maxLength", file.Properties["path"].MaxLength, maxSheetFillPathChars)
	if size := file.Properties["size"]; size.Type != "integer" || size.Minimum == nil || *size.Minimum != 0 {
		t.Errorf("size = %+v", size)
	}

	if !slices.Equal(output.Required, []string{"schema_version", "files"}) {
		t.Errorf("output required = %v", output.Required)
	}
	answers := output.Properties["files"]
	intBound(t, "answers minItems", answers.MinItems, 1)
	intBound(t, "answers maxItems", answers.MaxItems, maxSheetFillFiles)
	entry := *answers.Items
	if !slices.Equal(entry.Required, []string{"id", "result"}) || !slices.Equal(sortedKeys(entry.Properties), []string{"cells", "id", "result"}) {
		t.Errorf("entry = %v, required %v", sortedKeys(entry.Properties), entry.Required)
	}
	if got := entry.Properties["result"].Enum; !slices.Equal(got, []string{ProjectFactsRead, ProjectFactsTooLarge, ProjectFactsUnreadable, ProjectFactsFailed}) {
		t.Errorf("results = %v", got)
	}
	cells := entry.Properties["cells"]
	if len(cells.Required) != 0 {
		t.Errorf("a cell is required: %v", cells.Required)
	}
	numberRange(t, "tempo_bpm", cells.Properties[SheetTempo], 0, maxProjectFactsTempo)
	numberRange(t, "length_seconds", cells.Properties[SheetLength], 0, maxProjectFactsLength)
	numberRange(t, "track_count", cells.Properties[SheetTrackCount], 0, maxProjectFactsTracks)
	names, markers := cells.Properties[SheetTrackNames], cells.Properties[SheetMarkers]
	for name, list := range map[string]schemaNode{SheetTrackNames: names, SheetMarkers: markers} {
		if !slices.Equal(list.Required, []string{"items", "left_out"}) || len(list.Properties) != 2 {
			t.Errorf("%s = %+v", name, list)
		}
		intBound(t, name+" maxItems", list.Properties["items"].MaxItems, maxProjectFactsNames)
		numberRange(t, name+" left_out", list.Properties["left_out"], 0, maxProjectFactsLeftOut)
	}
	intBound(t, "track name minLength", names.Properties["items"].Items.MinLength, 1)
	intBound(t, "track name maxLength", names.Properties["items"].Items.MaxLength, maxProjectFactsNameRunes)
	marker := *markers.Properties["items"].Items
	intBound(t, "marker text maxLength", marker.Properties["text"].MaxLength, maxProjectFactsNameRunes)
	numberRange(t, "marker at", marker.Properties["at"], 0, maxProjectFactsLength)
	numberRange(t, "marker end", marker.Properties["end"], 0, maxProjectFactsLength)
	if !slices.Equal(marker.Required, []string{"text", "at"}) {
		t.Errorf("marker required = %v", marker.Required)
	}

	// Every key a full answer carries is declared, and nothing else is.
	path, size := writeProjectFile(t, t.TempDir(), "Song.rpp", realShapeProject)
	full := fillSheetFromFile(SheetFillFile{ID: 0, Format: SheetFillFormat, Path: path, Size: size}, maxProjectFactsFileBytes, SheetFillColumns)
	encoded, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Cells map[string]json.RawMessage `json:"cells"`
	}
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatal(err)
	}
	if got, want := sortedKeys(raw.Cells), sortedKeys(cells.Properties); !slices.Equal(got, want) {
		t.Errorf("a full answer carries %v, the schema declares %v", got, want)
	}
	var regions struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw.Cells[SheetMarkers], &regions); err != nil {
		t.Fatal(err)
	}
	if got, want := sortedKeys(regions.Items[1]), sortedKeys(marker.Properties); !slices.Equal(got, want) {
		t.Errorf("a region carries %v, the schema declares %v", got, want)
	}
	sorted := slices.Clone(SheetFillColumns)
	sort.Strings(sorted)
	if !slices.Equal(sortedKeys(cells.Properties), sorted) {
		t.Errorf("cells = %v, columns = %v", sortedKeys(cells.Properties), sorted)
	}
}

// Nothing shipped still names the operation this replaces.
func TestNothingNamesTheRetiredFactsOperation(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, dir := range []string{"cmd", "internal", "skills", "blueprints", "ui", ".ori-plugin"} {
		if err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			data, err := os.ReadFile(path) // #nosec G304 -- repository files
			if err != nil {
				return err
			}
			for _, retired := range []string{"project.facts.read", `"project_facts"`, "project_facts_v1"} {
				if strings.Contains(string(data), retired) {
					t.Errorf("%s names %s", path, retired)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
