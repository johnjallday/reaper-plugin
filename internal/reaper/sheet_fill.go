package reaper

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"unicode/utf8"
)

// sheet.fill fills the columns of a Home's sheet from project files the host
// names, read-only. It is called by the host itself, never offered to an agent;
// it needs no running application and never touches Web Remote. It opens each
// named file and nothing else, writes nothing and logs no path and no name.

const (
	SheetFillSchemaVersion = 1
	SheetFillFormat        = "reaper"

	maxSheetFillFiles       = 8
	maxSheetFillFileID      = 7
	maxSheetFillFormatChars = 64
	maxSheetFillPathChars   = 4096
	maxSheetFillOutputBytes = 262144
)

// The columns this plugin fills. Their types and limits are the Home's; this
// plugin's own bounds are no wider.
const (
	SheetTempo       = "tempo_bpm"
	SheetTempoVaries = "tempo_varies"
	SheetLength      = "length_seconds"
	SheetTrackCount  = "track_count"
	SheetTrackNames  = "track_names"
	SheetMarkers     = "markers"
)

// SheetFillColumns are those columns in the order the manifest lists them.
var SheetFillColumns = []string{SheetTempo, SheetTempoVaries, SheetLength, SheetTrackCount, SheetTrackNames, SheetMarkers}

// SheetFillInput is the request: the columns to fill and up to eight files, each
// by absolute path and the size the host's listing saw. Track names and markers
// are read only when a column that holds them is asked for.
type SheetFillInput struct {
	SchemaVersion int             `json:"schema_version"`
	Columns       []string        `json:"columns"`
	MaxFileBytes  int64           `json:"max_file_bytes"`
	Files         []SheetFillFile `json:"files"`
}

type SheetFillFile struct {
	ID     int    `json:"id"`
	Format string `json:"format"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
}

// SheetFillResult has exactly one entry per input id, in input order.
type SheetFillResult struct {
	SchemaVersion int              `json:"schema_version"`
	Files         []SheetFillEntry `json:"files"`
}

// SheetFillEntry carries only id and result unless the file was read; its cells
// then hold the requested columns that have a value.
type SheetFillEntry struct {
	ID     int         `json:"id"`
	Result string      `json:"result"`
	Cells  *SheetCells `json:"cells,omitempty"`
}

// SheetCells are one file's values by column. A tempo the project does not give
// is left out; a requested list is always there, even empty.
type SheetCells struct {
	TempoBPM      *float64         `json:"tempo_bpm,omitempty"`
	TempoVaries   *bool            `json:"tempo_varies,omitempty"`
	LengthSeconds *float64         `json:"length_seconds,omitempty"`
	TrackCount    *int             `json:"track_count,omitempty"`
	TrackNames    *SheetTexts      `json:"track_names,omitempty"`
	Markers       *SheetTimedTexts `json:"markers,omitempty"`
}

type SheetTexts struct {
	Items   []string `json:"items"`
	LeftOut int      `json:"left_out"`
}

type SheetTimedTexts struct {
	Items   []SheetTimedText `json:"items"`
	LeftOut int              `json:"left_out"`
}

// SheetTimedText is a marker, or a region when End is set. Text is empty for an
// unnamed one.
type SheetTimedText struct {
	Text string  `json:"text"`
	At   float64 `json:"at"`
	End  float64 `json:"end,omitempty"`
}

var errSheetFillRequest = errors.New("sheet fill request is invalid")

// SheetFill answers sheet.fill. It does not use the service's client, runner or
// any other state, so it works on a nil *Service.
func (s *Service) SheetFill(ctx context.Context, input SheetFillInput) (SheetFillResult, error) {
	if err := validateSheetFillInput(input); err != nil {
		return SheetFillResult{}, err
	}
	result := SheetFillResult{SchemaVersion: SheetFillSchemaVersion, Files: make([]SheetFillEntry, 0, len(input.Files))}
	for _, file := range input.Files {
		if ctx.Err() != nil {
			result.Files = append(result.Files, SheetFillEntry{ID: file.ID, Result: ProjectFactsFailed})
			continue
		}
		result.Files = append(result.Files, fillSheetFromFile(file, input.MaxFileBytes, input.Columns))
	}
	return result, nil
}

func validateSheetFillInput(input SheetFillInput) error {
	if input.SchemaVersion != SheetFillSchemaVersion || input.MaxFileBytes < 1 || input.MaxFileBytes > maxProjectFactsFileBytes ||
		len(input.Columns) < 1 || len(input.Columns) > len(SheetFillColumns) || len(input.Files) < 1 || len(input.Files) > maxSheetFillFiles {
		return errSheetFillRequest
	}
	for i, column := range input.Columns {
		if !slices.Contains(SheetFillColumns, column) || slices.Contains(input.Columns[:i], column) {
			return errSheetFillRequest
		}
	}
	var seen [maxSheetFillFileID + 1]bool
	for _, file := range input.Files {
		if file.ID < 0 || file.ID > maxSheetFillFileID || seen[file.ID] ||
			utf8.RuneCountInString(file.Format) > maxSheetFillFormatChars ||
			utf8.RuneCountInString(file.Path) > maxSheetFillPathChars || file.Size < 0 {
			return errSheetFillRequest
		}
		seen[file.ID] = true
	}
	return nil
}

func fillSheetFromFile(spec SheetFillFile, maxBytes int64, columns []string) SheetFillEntry {
	failed := SheetFillEntry{ID: spec.ID, Result: ProjectFactsFailed}
	if spec.Format != SheetFillFormat || !filepath.IsAbs(spec.Path) {
		return failed
	}
	file, err := openProjectFile(spec.Path)
	if err != nil {
		return failed
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != spec.Size {
		return failed
	}
	names := slices.Contains(columns, SheetTrackNames) || slices.Contains(columns, SheetMarkers)
	outcome, facts, collected := ReadProjectFacts(file, maxBytes, names)
	if outcome != ProjectFactsRead {
		return SheetFillEntry{ID: spec.ID, Result: outcome}
	}
	return SheetFillEntry{ID: spec.ID, Result: ProjectFactsRead, Cells: sheetCells(columns, facts, collected)}
}

// sheetCells are the requested columns of what was read, and no other.
func sheetCells(columns []string, facts ProjectFacts, names *ProjectNames) *SheetCells {
	cells := &SheetCells{}
	for _, column := range columns {
		switch column {
		case SheetTempo:
			if facts.TempoBPM > 0 {
				cells.TempoBPM = &facts.TempoBPM
			}
		case SheetTempoVaries:
			if facts.TempoBPM > 0 {
				cells.TempoVaries = &facts.TempoVaries
			}
		case SheetLength:
			cells.LengthSeconds = &facts.LengthSeconds
		case SheetTrackCount:
			cells.TrackCount = &facts.TrackCount
		case SheetTrackNames:
			cells.TrackNames = &SheetTexts{Items: []string{}}
			if names != nil {
				cells.TrackNames.Items = append(cells.TrackNames.Items, names.Tracks...)
				cells.TrackNames.LeftOut = names.TracksLeftOut
			}
		case SheetMarkers:
			cells.Markers = &SheetTimedTexts{Items: []SheetTimedText{}}
			if names != nil {
				for _, marker := range names.Markers {
					cells.Markers.Items = append(cells.Markers.Items, SheetTimedText{Text: marker.Name, At: marker.At, End: marker.End})
				}
				cells.Markers.LeftOut = names.MarkersLeftOut
			}
		}
	}
	return cells
}
