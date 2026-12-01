package reaper

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProjectFile(t *testing.T, dir, name, content string) (string, int64) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, int64(len(content))
}

var detailColumns = []string{SheetTempo, SheetTempoVaries, SheetLength, SheetTrackCount}

func sheetFillRequest(columns []string, files ...SheetFillFile) SheetFillInput {
	return SheetFillInput{SchemaVersion: 1, Columns: columns, MaxFileBytes: maxProjectFactsFileBytes, Files: files}
}

// The operation uses no client, runner, profile or Web Remote: it answers on a
// nil service, with nothing configured.
func fillFiles(t *testing.T, input SheetFillInput) SheetFillResult {
	t.Helper()
	result, err := (*Service)(nil).SheetFill(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func encodedFill(t *testing.T, input SheetFillInput) string {
	t.Helper()
	encoded, err := json.Marshal(fillFiles(t, input))
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestSheetFillAnswersOneEntryPerID(t *testing.T) {
	dir := t.TempDir()
	song, size := writeProjectFile(t, dir, "Song.rpp", realShapeProject)
	notProject, notSize := writeProjectFile(t, dir, "notes.rpp", "hello\n")
	got := encodedFill(t, sheetFillRequest(SheetFillColumns,
		SheetFillFile{ID: 3, Format: "reaper", Path: song, Size: size},
		SheetFillFile{ID: 0, Format: "reaper", Path: notProject, Size: notSize},
		SheetFillFile{ID: 7, Format: "reaper", Path: filepath.Join(dir, "missing.rpp"), Size: 0},
	))
	want := `{"schema_version":1,"files":[` +
		`{"id":3,"result":"read","cells":{"tempo_bpm":120,"tempo_varies":false,"length_seconds":215.5,"track_count":2,` +
		`"track_names":{"items":["Kick","Snare Top"],"left_out":0},` +
		`"markers":{"items":[{"text":"Verse","at":10},{"text":"Chorus A","at":40,"end":72.25}],"left_out":0}}},` +
		`{"id":0,"result":"unreadable"},{"id":7,"result":"failed"}]}`
	if got != want {
		t.Fatalf("encoded =\n %s\nwant\n %s", got, want)
	}
}

func TestSheetFillFailsWhatItMustNotRead(t *testing.T) {
	dir := t.TempDir()
	song, size := writeProjectFile(t, dir, "Song.rpp", realShapeProject)
	link := filepath.Join(dir, "Link.rpp")
	if err := os.Symlink(song, link); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "Folder.rpp")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "Pipe.rpp")
	makeFIFO(t, fifo)
	relative, err := filepath.Rel(mustGetwd(t), song)
	if err != nil {
		t.Fatal(err)
	}
	cases := []SheetFillFile{
		{ID: 0, Format: "reaper", Path: link, Size: size},
		{ID: 1, Format: "reaper", Path: folder, Size: 0},
		{ID: 2, Format: "reaper", Path: song, Size: size + 1},
		{ID: 3, Format: "reaper", Path: relative, Size: size},
		{ID: 4, Format: "ableton", Path: song, Size: size},
		{ID: 5, Format: "reaper", Path: fifo, Size: 0},
		{ID: 6, Format: "reaper", Path: "", Size: size},
		{ID: 7, Format: "reaper", Path: song, Size: size},
	}
	result := fillFiles(t, sheetFillRequest(SheetFillColumns, cases...))
	for i, entry := range result.Files {
		want := ProjectFactsFailed
		if i == 7 {
			want = ProjectFactsRead
		}
		if entry.ID != i || entry.Result != want {
			t.Errorf("case %d (%s) = %+v, want %s", i, cases[i].Path, entry, want)
		}
		if want == ProjectFactsFailed {
			encoded, _ := json.Marshal(entry)
			if string(encoded) != fmt.Sprintf(`{"id":%d,"result":"failed"}`, i) {
				t.Errorf("a failed entry carries more than id and result: %s", encoded)
			}
		}
	}
	// The read wrote nothing next to the song.
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 4 {
		t.Fatalf("directory now holds %d entries, %v", len(entries), err)
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

// Only the requested columns come back, and no name unless a column that holds
// names was asked for.
func TestSheetFillReturnsTheRequestedColumnsOnly(t *testing.T) {
	dir := t.TempDir()
	song, size := writeProjectFile(t, dir, "Song.rpp", realShapeProject)
	file := SheetFillFile{ID: 0, Format: "reaper", Path: song, Size: size}
	for _, test := range []struct {
		columns []string
		cells   string
	}{
		{detailColumns, `{"tempo_bpm":120,"tempo_varies":false,"length_seconds":215.5,"track_count":2}`},
		{[]string{SheetTrackCount}, `{"track_count":2}`},
		{[]string{SheetTempoVaries}, `{"tempo_varies":false}`},
		{[]string{SheetTrackNames}, `{"track_names":{"items":["Kick","Snare Top"],"left_out":0}}`},
		{[]string{SheetMarkers, SheetTempo}, `{"tempo_bpm":120,"markers":{"items":[{"text":"Verse","at":10},{"text":"Chorus A","at":40,"end":72.25}],"left_out":0}}`},
	} {
		want := `{"schema_version":1,"files":[{"id":0,"result":"read","cells":` + test.cells + `}]}`
		if got := encodedFill(t, sheetFillRequest(test.columns, file)); got != want {
			t.Errorf("%v =\n %s\nwant\n %s", test.columns, got, want)
		}
	}
	details := encodedFill(t, sheetFillRequest(detailColumns, file))
	for _, name := range []string{"Kick", "Snare", "Verse", "Chorus"} {
		if strings.Contains(details, name) {
			t.Fatalf("a details-only answer named %q", name)
		}
	}
	// A project with no tempo has no tempo cells; a requested list is always
	// there, even empty.
	bare, bareSize := writeProjectFile(t, dir, "Bare.rpp", "<REAPER_PROJECT 0.1 \"7.28\" 1\n>\n")
	want := `{"schema_version":1,"files":[{"id":0,"result":"read","cells":{"length_seconds":0,"track_count":0,` +
		`"track_names":{"items":[],"left_out":0},"markers":{"items":[],"left_out":0}}}]}`
	if got := encodedFill(t, sheetFillRequest(SheetFillColumns, SheetFillFile{ID: 0, Format: "reaper", Path: bare, Size: bareSize})); got != want {
		t.Fatalf("bare =\n %s\nwant\n %s", got, want)
	}
	// Too large and unreadable answers carry only id and result too.
	small := SheetFillInput{SchemaVersion: 1, Columns: SheetFillColumns, MaxFileBytes: 16, Files: []SheetFillFile{file}}
	if got := encodedFill(t, small); got != `{"schema_version":1,"files":[{"id":0,"result":"too_large"}]}` {
		t.Fatalf("too large = %s", got)
	}
	// A canceled call fails its files.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := (*Service)(nil).SheetFill(ctx, sheetFillRequest(SheetFillColumns, file))
	if err != nil || result.Files[0].Result != ProjectFactsFailed || result.Files[0].Cells != nil {
		t.Fatalf("canceled = %+v, %v", result, err)
	}
}

// worstCaseProject reaches every cap with the longest encoding each field can
// take: 128 track names and 128 regions whose names spend the whole byte cap
// on escaped characters, the largest times and left-out counts.
func worstCaseProject() string {
	var b strings.Builder
	b.WriteString("<REAPER_PROJECT\nTEMPO 123.45\n")
	name := strings.Repeat("&", maxProjectFactsNameCost/maxProjectFactsNames/6) // cost 96 each
	for i := range maxProjectFactsNames + 200 {
		fmt.Fprintf(&b, "<TRACK\nNAME %s\n<ITEM\nPOSITION 359000.123\nLENGTH 999.876\n>\n>\n", name)
		fmt.Fprintf(&b, "MARKER %d 358%03d.123 %s 1\nMARKER %d 359%03d.987 \"\" 1\n", i, i%1000, name, i, i%1000)
	}
	b.WriteString(">\n")
	return b.String()
}

// sheetFillBytesPerFile is the output Ori allows a filler per file of a call; a
// plugin that needs more would be given fewer files.
const sheetFillBytesPerFile = 32768

func TestSheetFillEightFilesAtEveryCapFitTheOutputLimit(t *testing.T) {
	dir := t.TempDir()
	content := worstCaseProject()
	files := make([]SheetFillFile, 0, maxSheetFillFiles)
	for id := range maxSheetFillFiles {
		path, size := writeProjectFile(t, dir, fmt.Sprintf("Song %d.rpp", id), content)
		files = append(files, SheetFillFile{ID: id, Format: "reaper", Path: path, Size: size})
	}
	result := fillFiles(t, sheetFillRequest(SheetFillColumns, files...))
	for _, entry := range result.Files {
		if entry.Result != ProjectFactsRead || len(entry.Cells.TrackNames.Items) != maxProjectFactsNames || len(entry.Cells.Markers.Items) != maxProjectFactsNames ||
			entry.Cells.TrackNames.LeftOut != 200 || entry.Cells.Markers.LeftOut != 200 || entry.Cells.Markers.Items[0].End == 0 {
			t.Fatalf("entry %d did not reach the caps: %s", entry.ID, entry.Result)
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	one, err := json.Marshal(result.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("eight files at every cap encode to %d of %d bytes, one to %d of %d", len(encoded), maxSheetFillOutputBytes, len(one), sheetFillBytesPerFile)
	// The largest left-out counts add at most a few digits per file.
	if headroom := maxSheetFillOutputBytes - len(encoded); headroom < maxSheetFillFiles*2*4 || len(one)+2*4 > sheetFillBytesPerFile {
		t.Fatalf("only %d bytes of headroom, %d bytes a file", headroom, len(one))
	}
}

func TestSheetFillRefusesAnInvalidRequest(t *testing.T) {
	file := SheetFillFile{ID: 0, Format: "reaper", Path: "/a.rpp", Size: 1}
	one := []SheetFillFile{file}
	tempo := []string{SheetTempo}
	nine := make([]SheetFillFile, 9)
	for i := range nine {
		nine[i] = SheetFillFile{ID: i % 8, Format: "reaper", Path: "/a.rpp"}
	}
	for name, input := range map[string]SheetFillInput{
		"schema version":  {SchemaVersion: 2, Columns: tempo, MaxFileBytes: 1, Files: one},
		"no columns":      {SchemaVersion: 1, MaxFileBytes: 1, Files: one},
		"unknown column":  {SchemaVersion: 1, Columns: []string{"key"}, MaxFileBytes: 1, Files: one},
		"column twice":    {SchemaVersion: 1, Columns: []string{SheetTempo, SheetTempo}, MaxFileBytes: 1, Files: one},
		"seven columns":   {SchemaVersion: 1, Columns: append(append([]string{}, SheetFillColumns...), SheetTempo), MaxFileBytes: 1, Files: one},
		"no max":          {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 0, Files: one},
		"max too large":   {SchemaVersion: 1, Columns: tempo, MaxFileBytes: maxProjectFactsFileBytes + 1, Files: one},
		"no files":        {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1},
		"nine files":      {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: nine},
		"duplicate id":    {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: []SheetFillFile{file, file}},
		"id out of range": {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: []SheetFillFile{{ID: 8, Format: "reaper", Path: "/a"}}},
		"negative id":     {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: []SheetFillFile{{ID: -1, Format: "reaper", Path: "/a"}}},
		"long format":     {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: []SheetFillFile{{Format: strings.Repeat("r", 65), Path: "/a"}}},
		"long path":       {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: []SheetFillFile{{Format: "reaper", Path: "/" + strings.Repeat("a", 4096)}}},
		"negative size":   {SchemaVersion: 1, Columns: tempo, MaxFileBytes: 1, Files: []SheetFillFile{{Format: "reaper", Path: "/a", Size: -1}}},
	} {
		if _, err := (*Service)(nil).SheetFill(context.Background(), input); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The bounds themselves are accepted.
	edge := SheetFillInput{SchemaVersion: 1, Columns: SheetFillColumns, MaxFileBytes: maxProjectFactsFileBytes, Files: []SheetFillFile{
		{ID: 7, Format: strings.Repeat("r", 64), Path: "/" + strings.Repeat("é", 4095), Size: 0},
	}}
	if result, err := (*Service)(nil).SheetFill(context.Background(), edge); err != nil || result.Files[0].Result != ProjectFactsFailed {
		t.Fatalf("edge request = %+v, %v", result, err)
	}
}
