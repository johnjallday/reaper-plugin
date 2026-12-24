package reaper

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTidyOrderCases(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "tidy_order_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Rows   []tidyOrderRow
		Groups []tidyOrderGroup
		Moves  []tidyOrderMove
		Order  []int
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("cases = %d, %v", len(cases), err)
	}
	for _, test := range cases {
		if got, _ := tidyOrder(test.Rows, test.Groups, test.Moves...); !slices.Equal(got, test.Order) {
			t.Errorf("%s: order = %v, want %v", test.Name, got, test.Order)
		}
	}
}

func TestTidyOrderNeverChangesAGroupOrAnUntickedSlot(t *testing.T) {
	random := rand.New(rand.NewSource(20261223)) // #nosec G404 -- repeatable test data
	for range 500 {
		rows := make([]tidyOrderRow, 1+random.Intn(40))
		open := 0
		for index := range rows {
			rows[index] = tidyOrderRow{Kind: random.Intn(8), Ticked: random.Intn(4) > 0}
			switch {
			case index == len(rows)-1:
				rows[index].Depth = -open
			case random.Intn(4) == 0:
				rows[index].Depth, open = 1, open+1
			case open > 0 && random.Intn(3) == 0:
				closing := 1 + random.Intn(open)
				rows[index].Depth, open = -closing, open-closing
			}
		}
		depths := make([]int, len(rows))
		for index, row := range rows {
			depths[index] = row.Depth
		}
		order, _ := tidyOrder(rows, nil)
		root, _ := tidyTrackTree(depths)
		parents := root.parents(len(depths))
		arrangement := tidyArrangement{before: parents, after: parents, order: order}
		if !arrangement.keepsGroupsWhole() {
			t.Fatalf("order %v changes a group of %v", order, rows)
		}
		for index, moved := range arrangement.moved() {
			if moved && (!rows[index].Ticked || rows[index].Kind == 0) {
				t.Fatalf("track %d left its slot: %v → %v", index, rows, order)
			}
		}
	}
}

func TestPlaceTidyTracks(t *testing.T) {
	conventions, err := ParseTidyConventions(DefaultTidyConventions())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		track TidyInspectedTrack
		kind  string
		says  string
	}{
		{"name before file", TidyInspectedTrack{Name: "Vox", Files: []string{"kick.wav"}}, "vocals", "the name says"},
		{"file before instrument", TidyInspectedTrack{Name: "Audio 3", Files: []string{"kick_in.wav"}, Instrument: "VSTi: Organ"}, "drums", `"kick_in.wav"`},
		{"number joined to the word", TidyInspectedTrack{Files: []string{"kick01.wav"}}, "drums", "kick"},
		{"files that agree", TidyInspectedTrack{Files: []string{"kick.wav", "take 4.wav", "snare.wav"}}, "drums", "kick.wav"},
		{"files that disagree", TidyInspectedTrack{Files: []string{"kick.wav", "vox.wav"}}, "", ""},
		{"instrument", TidyInspectedTrack{Instrument: "VSTi: ReaSynth (Cockos)"}, "keys", `"ReaSynth"`},
		{"drum bus", TidyInspectedTrack{Name: "DRUM BUS"}, "drums", ""},
		{"two kinds in one name", TidyInspectedTrack{Name: "Vox Guitar"}, "", ""},
		{"nothing", TidyInspectedTrack{Name: "Mystery"}, "", tidyUnplacedReason},
	}
	for _, test := range tests {
		got := placeTidyTracks([]TidyInspectedTrack{test.track}, conventions.Roles, nil)[0]
		kind := ""
		if got.kindOrder > 0 {
			kind = conventions.Roles[got.kindOrder-1].Name
		}
		if kind != test.kind || !strings.Contains(got.reason, test.says) {
			t.Errorf("%s: %q, %q", test.name, kind, got.reason)
		}
	}

	group := []TidyInspectedTrack{{Name: "Stack", FolderDepth: 1}, {Name: "Kick"}, {Name: "Snare", FolderDepth: -1}}
	if got := placeTidyTracks(group, conventions.Roles, nil)[0]; got.kindOrder != 1 {
		t.Errorf("a group of drums = %+v", got)
	}
	group[2].Name = "Vox"
	if got := placeTidyTracks(group, conventions.Roles, nil)[0]; got.kindOrder != 0 {
		t.Errorf("a mixed group = %+v", got)
	}
}

func TestProposeTidyNameOnlyForNamesAProgramGave(t *testing.T) {
	for _, name := range []string{"", " ", "Audio 3", "audio3", "Track 12", "3-Audio", "MIDI 1", "New Track", "Audio Track 2", "07"} {
		if !isDefaultTidyName(name) {
			t.Errorf("%q is a default name", name)
		}
	}
	for _, name := range []string{"Vox 2", "Audio FX", "Track of the year", "808", "909 2", "Midi keys", "A"} {
		if isDefaultTidyName(name) {
			t.Errorf("%q is the owner's name", name)
		}
	}
	for want, track := range map[string]TidyInspectedTrack{
		"Kick In":          {Files: []string{"kick_in.wav"}},
		"12 String Guitar": {Files: []string{"12-string guitar.wav"}},
		"Snare Top":        {Files: []string{"02-snare_top-glued-01.wav"}},
		"Vox":              {Files: []string{"05-vox-261223_1530.wav"}},
		"Bass DI":          {Files: []string{"Audio 3.wav", "Bass_DI.wav"}},
		"ReaSynth":         {Files: []string{"01-261223_1530.wav"}, Instrument: "VSTi: ReaSynth (Cockos)"},
		"Mini V3":          {Instrument: "VST3i: Mini V3 (Arturia) (2 out)"},
		"Clav Synth":       {Instrument: "AUi: Clav Synth (Maker)"},
		"":                 {Files: []string{"01.wav"}},
	} {
		if got := proposeTidyName(track); got != want {
			t.Errorf("name for %+v = %q, want %q", track, got, want)
		}
	}
	used := map[string]bool{"kick": true}
	if first, second := uniqueTidyName("Kick", used), uniqueTidyName("Kick", used); first != "Kick 2" || second != "Kick 3" {
		t.Errorf("numbered names = %q, %q", first, second)
	}
}
