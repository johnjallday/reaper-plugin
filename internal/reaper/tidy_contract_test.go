package reaper

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"unicode/utf8"
)

type tidyJSONSchema struct {
	Type                 string
	Properties           map[string]tidyJSONSchema
	Required             []string
	Items                *tidyJSONSchema
	Enum                 []string
	MaxLength            *int
	MaxItems             *int
	Minimum              *float64
	Maximum              *float64
	AdditionalProperties *bool
}

func (s tidyJSONSchema) check(path string, value any) error {
	switch typed := value.(type) {
	case map[string]any:
		if s.Type != "object" || s.AdditionalProperties == nil || *s.AdditionalProperties {
			return fmt.Errorf("%s: not a closed object in the manifest", path)
		}
		for _, name := range s.Required {
			if _, ok := typed[name]; !ok {
				return fmt.Errorf("%s.%s is missing", path, name)
			}
		}
		for name, child := range typed {
			schema, ok := s.Properties[name]
			if !ok {
				return fmt.Errorf("%s.%s is not in the manifest", path, name)
			}
			if err := schema.check(path+"."+name, child); err != nil {
				return err
			}
		}
	case []any:
		if s.Type != "array" || s.MaxItems == nil || len(typed) > *s.MaxItems {
			return fmt.Errorf("%s: %d entries", path, len(typed))
		}
		for _, child := range typed {
			if err := s.Items.check(path+"[]", child); err != nil {
				return err
			}
		}
	case string:
		if s.Type != "string" || s.MaxLength == nil || utf8.RuneCountInString(typed) > *s.MaxLength ||
			len(s.Enum) > 0 && !slices.Contains(s.Enum, typed) {
			return fmt.Errorf("%s: %q", path, typed)
		}
	case float64:
		if s.Type != "integer" || s.Minimum == nil || s.Maximum == nil || typed < *s.Minimum || typed > *s.Maximum {
			return fmt.Errorf("%s: %v", path, typed)
		}
	case bool:
		if s.Type != "boolean" {
			return fmt.Errorf("%s: %v", path, typed)
		}
	default:
		return fmt.Errorf("%s: %v", path, value)
	}
	return nil
}

// checkTidyOutput holds an answer to its output schema in the manifest, as Ori
// does before it passes the answer on.
func checkTidyOutput(t *testing.T, operationID string, output any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".ori-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Services []struct {
			Operations []struct {
				ID     string
				Output json.RawMessage `json:"output_schema"`
			}
		}
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(encoded, &value); err != nil {
		t.Fatal(err)
	}
	for _, operation := range manifest.Services[0].Operations {
		if operation.ID == operationID {
			var schema tidyJSONSchema
			if err := json.Unmarshal(operation.Output, &schema); err != nil {
				t.Fatal(err)
			}
			if err := schema.check(operationID, value); err != nil {
				t.Error(err)
			}
			return
		}
	}
	t.Fatalf("the manifest has no %s", operationID)
}

// Ori looks for travel words anywhere in a ticket, inside longer words too, and
// asks behind the pop-up whether to hire a travel agent. "preflight" did that,
// so the survey never started.
func TestTicketTextHoldsNoTravelWords(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".ori-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	texts := regexp.MustCompile(`"(?:title|instructions)": "[^\n]*`).FindAllString(string(raw), -1)
	if len(texts) == 0 {
		t.Fatal("no ticket text found")
	}
	travel := regexp.MustCompile(`(?i)travel|trip|itinerary|hotel|flight|vacation|museum|restaurant|nightlife|accommodation|lodging`)
	for _, text := range texts {
		if word := travel.FindString(text); word != "" {
			t.Errorf("%q in %.80s", word, text)
		}
	}
}

func TestTidyLimitsMatchTheLuaScripts(t *testing.T) {
	shared := map[string]int{
		"SCHEMA_VERSION": TidySchemaVersion, "MAX_PLAN_BYTES": maxTidyPlanBytes, "MAX_RESULT_BYTES": maxTidyResultBytes,
		"MAX_OUTPUT_BYTES": maxTidyStateBytes, "MAX_ITEMS": maxTidyPlanItems, "MAX_TRACKS": maxTidyTracks,
		"MAX_FOLDER_DEPTH": maxTidyFolderDepth, "MAX_CHANNELS": maxTidyChannels, "MAX_MARKERS": maxTidyMarkers, "MAX_ID_BYTES": maxTidyIDBytes,
		"MAX_NAME_BYTES": maxTidyNameBytes, "MAX_PATH_BYTES": maxTidyPathBytes, "MAX_REASON_BYTES": maxTidyReasonBytes,
		"MAX_RESULT_TEXT_BYTES": maxTidyResultTextBytes, "MAX_SOURCE_NAME_BYTES": maxTidySourceNameBytes,
		"MAX_TRACK_FILES": maxTidyTrackFiles, "MAX_OBJECT_COUNT": maxTidyObjectCount, "MAX_MARKER_ID": maxTidyMarkerID,
		"MAX_CHANGE_COUNT": maxTidyChangeCount, "MAX_POSITION_SECONDS": maxTidyPositionSeconds,
	}
	ownToLua := []string{"MAX_ITEMS_READ", "MAX_JSON_DEPTH", "MAX_JSON_TOKENS"}
	limit := regexp.MustCompile(`(?m)^local ((?:MAX|SCHEMA)_[A-Z_]+) = ([0-9]+)((?: \* 1024)*)$`)
	seen := map[string]bool{}
	for _, script := range []string{canonicalTidyInspectorLua, canonicalTidyApplierLua} {
		for _, match := range limit.FindAllStringSubmatch(script, -1) {
			value, err := strconv.Atoi(match[2])
			if err != nil {
				t.Fatal(err)
			}
			for range len(match[3]) / len(" * 1024") {
				value *= 1024
			}
			want, known := shared[match[1]]
			if !known && !slices.Contains(ownToLua, match[1]) || known && want != value {
				t.Errorf("%s = %d in Lua, %d in Go", match[1], value, want)
			}
			seen[match[1]] = true
		}
	}
	for name := range shared {
		if !seen[name] {
			t.Errorf("no Lua script has %s", name)
		}
	}
}
