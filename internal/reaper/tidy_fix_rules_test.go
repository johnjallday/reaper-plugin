package reaper

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tidySampleSession is a session of every kind, for looking at what a rule does to
// tracks that it is not about.
func tidySampleSession() []TidyInspectedTrack {
	names := []string{"Kick", "Snare", "OH L", "Sub Bass", "Bass DI", "Gtr L", "Guitar Bus", "Piano", "Synth Pad", "Vox", "BGV 1", "Drum Bus", "Reverb",
		"Rough Mix", "Mystery", "Audio 9", "Snare Verb", "Vocal FX", "Synth Bass", "Organ 80"}
	tracks := make([]TidyInspectedTrack, len(names))
	for index, name := range names {
		tracks[index].Name = name
	}
	return append(tracks, TidyInspectedTrack{Name: "Audio 10", Files: []string{"tom_low.wav"}}, TidyInspectedTrack{Name: "Track 5", Instrument: "VSTi: Rhodes Piano"})
}

func tidyKindsOf(state TidyInspectedState, conventions TidyConventions) []string {
	kinds := make([]string, len(state.Tracks))
	for index, placed := range placeTidyTracks(state.Tracks, conventions.Roles, nil) {
		if placed.kindOrder > 0 {
			kinds[index] = conventions.Roles[placed.kindOrder-1].Name
		}
	}
	return kinds
}

// The four ways a track can miss the kind that the owner means. The saved word has to
// place it on this song and on any other.
func TestTidyFixSavedAsARulePlacesTheTrack(t *testing.T) {
	for name, test := range map[string]struct {
		track          TidyInspectedTrack
		kind, proposed string
		from           string
		other          string
	}{
		"no word placed it":                {TidyInspectedTrack{Name: "808"}, "bass", "808", "", "808 Glide"},
		"two kinds tied":                   {TidyInspectedTrack{Name: "Synth Bass"}, "bass", "Synth Bass", "", "Synth Bass 2"},
		"a word of the standard":           {TidyInspectedTrack{Name: "Organ"}, "bass", "Organ", "Keys", "Organ DI"},
		"a bus gave way":                   {TidyInspectedTrack{Name: "Snare Verb"}, "bus_fx", "Snare Verb", "", "Snare Verb Long"},
		"its audio file":                   {TidyInspectedTrack{Name: "Audio 3", Files: []string{"clap_tight.wav"}}, "drums", "Clap Tight", "", "Clap Tight"},
		"its audio file, another kind":     {TidyInspectedTrack{Name: "Audio 3", Files: []string{"kick_sub.wav"}}, "bass", "Kick Sub", "", "Kick Sub"},
		"its instrument":                   {TidyInspectedTrack{Name: "Track 4", Instrument: "VSTi: Serum (Xfer Records)"}, "bass", "Serum", "", "Serum 2"},
		"a number stuck to a word":         {TidyInspectedTrack{Name: "Zap12"}, "drums", "Zap12", "", "Zap12 b"},
		"three kinds in one name":          {TidyInspectedTrack{Name: "Vox Guitar Delay"}, "bus_fx", "Vox Guitar Delay", "", "Vox Guitar Delay 2"},
		"a longer word of the same kind's": {TidyInspectedTrack{Name: "Lead Vox Keys"}, "keys", "Lead Vox Keys", "", "Lead Vox Keys"},
	} {
		t.Run(name, func(t *testing.T) {
			song := newTidyFixSong(t, append([]TidyInspectedTrack{test.track}, tidySampleSession()...)...)
			before, err := tidyRulesFor(song.host)
			if err != nil {
				t.Fatal(err)
			}
			song.kind(test.track.Name, test.kind)
			row := song.view().Rows
			var fixed TidyRowView
			for _, candidate := range row {
				if candidate.Place == 1 {
					fixed = candidate
				}
			}
			if fixed.RuleWord != test.proposed || fixed.RuleFrom != test.from {
				t.Fatalf("proposed %q from %q, want %q from %q", fixed.RuleWord, fixed.RuleFrom, test.proposed, test.from)
			}
			saved := song.saveRule(TidyRuleFromFixInput{Place: 1, Word: fixed.RuleWord}, TidyRulesSaved)
			if strings.Contains(saved.Summary, "no longer a word of "+test.from) != (test.from != "") {
				t.Fatalf("summary = %q", saved.Summary)
			}

			// The proposal stays open, and the track is in place without the fix.
			view := song.view()
			if !view.HasOpenProposal || !view.Fixable || song.record().Fixes != nil {
				t.Fatalf("view = %+v, fixes %+v", view, song.record().Fixes)
			}
			after, err := tidyRulesFor(song.host)
			if err != nil {
				t.Fatal(err)
			}
			alone := test.track
			sample, other := tidyGroupState(tidySampleSession()...), tidyGroupState(alone, TidyInspectedTrack{Name: test.other})
			if got := tidyKindsOf(other, after.conventions); !slices.Equal(got, []string{test.kind, test.kind}) {
				t.Fatalf("on another song = %v", got)
			}
			// No other track changes kind unless it has the word.
			was, is := tidyKindsOf(sample, before.conventions), tidyKindsOf(sample, after.conventions)
			for index, track := range sample.Tracks {
				if was[index] != is[index] && !tidyWordsIn(track.Name, fixed.RuleWord) {
					t.Errorf("%q went from %q to %q", track.Name, was[index], is[index])
				}
			}
			rules := readTidyRules(t, song.service, song.host)
			kind := rules.Rules.kind(test.kind)
			if !containsTidyWord(kind.Words, fixed.RuleWord) || containsTidyWord(rules.Standard.kind(test.kind).Words, fixed.RuleWord) {
				t.Fatalf("words = %v", kind.Words)
			}
		})
	}
}

func tidyWordsIn(name, word string) bool {
	return strings.Contains(" "+normalizeTidyWords(name)+" ", " "+normalizeTidyWords(word)+" ")
}

func TestTidyRuleIsRefusedWhenItWouldNotHold(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Snare Verb"}, TidyInspectedTrack{Name: "808"}, TidyInspectedTrack{Name: "Kick"})
	word := func(place int, word, outcome, summary string) {
		t.Helper()
		before, _ := os.ReadFile(filepath.Join(song.host.PluginDataRoot, tidyRulesFileName))
		revision := song.record().Revision
		if got := song.saveRule(TidyRuleFromFixInput{Place: place, Word: word}, outcome); !strings.Contains(got.Summary, summary) {
			t.Fatalf("summary = %q, want %q", got.Summary, summary)
		}
		after, _ := os.ReadFile(filepath.Join(song.host.PluginDataRoot, tidyRulesFileName))
		if string(before) != string(after) || song.record().Revision != revision {
			t.Fatal("a refused save changed something")
		}
	}
	word(1, "Snare Verb", TidyFixInvalid, "not changed on this proposal")
	song.kind("Snare Verb", "bus_fx")
	song.kind("808", "bass")
	word(1, "verb", TidyFixInvalid, "“Snare Verb” would.")
	word(1, "", TidyFixInvalid, "Type the word")
	word(1, "  ", TidyFixInvalid, "Type the word")
	word(1, "!!", TidyFixInvalid, "not a word")
	word(1, strings.Repeat("snare ", 30), TidyFixInvalid, "not a word")
	word(1, "Hall", TidyFixInvalid, "would still not put")
	word(9, "808", TidyFixInvalid, "not changed on this proposal")

	rules := readTidyRules(t, song.service, song.host)
	drums := rules.Rules.kind("drums")
	drums.Words = append(drums.Words, "808")
	saveTidyRules(t, song.service, song.host, rules, TidyRulesSaved)
	result, err := song.service.SaveTidyFixAsRule(song.host, TidyRuleFromFixInput{ProposalID: song.id, Revision: 2, Place: 2, Word: "808"})
	if err != nil || result.Outcome != TidyRulesChangedElsewhere || result.Summary != tidyRulesChangedRefusal || song.record().Fixes == nil {
		t.Fatalf("result = %+v, %v", result, err)
	}

	// The same word under the owner's own rule, on a proposal that follows it.
	song = surveyTidySong(t, song.service, song.host, "song-b", tidyGroupState(TidyInspectedTrack{Name: "808"}))
	song.kind("808", "bass")
	word(1, "808", TidyFixInvalid, "already your rule for Drums")

	rules = readTidyRules(t, song.service, song.host)
	bass := rules.Rules.kind("bass")
	for index := len(bass.Words); index < maxTidyKindWords; index++ {
		bass.Words = append(bass.Words, fmt.Sprintf("word %d", index))
	}
	rules.Rules.kind("drums").Words = slices.DeleteFunc(rules.Rules.kind("drums").Words, func(word string) bool { return word == "808" })
	saveTidyRules(t, song.service, song.host, rules, TidyRulesSaved)
	song = surveyTidySong(t, song.service, song.host, "song-c", tidyGroupState(TidyInspectedTrack{Name: "808"}))
	song.kind("808", "bass")
	word(1, "808", TidyFixInvalid, "has 64 words")
}

func TestTidyRuleIsNotSavedOverAFileThatCannotBeUsed(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "808"})
	song.kind("808", "bass")
	path := filepath.Join(song.host.PluginDataRoot, tidyRulesFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := song.saveRule(TidyRuleFromFixInput{Place: 1, Word: "808"}, TidyRulesUnreadable); got.Summary != tidyRulesUnreadableRefusal {
		t.Fatalf("summary = %q", got.Summary)
	}
	if data, _ := os.ReadFile(path); string(data) != "not json" {
		t.Fatalf("file = %q", data)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil { // #nosec G302 -- a folder that cannot be written, on purpose
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o700) }) // #nosec G302 -- the test's own folder
	song.saveRule(TidyRuleFromFixInput{Place: 1, Word: "808"}, TidyRulesNotWritten)
	if row := song.row("808"); !slices.Equal(row.Fixed, []string{TidyFixedKind}) {
		t.Fatalf("the fix is gone: %+v", row)
	}
}

func TestTidyColorSavedAsARule(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "Vox"})
	other := tidyRulesHost(t, "b.rpp")
	other.PluginDataRoot = song.host.PluginDataRoot
	second := surveyTidySong(t, song.service, other, "song-b", tidyGroupState(TidyInspectedTrack{Name: "Kick"}))

	song.saveRule(TidyRuleFromFixInput{Kind: "drums"}, TidyFixInvalid)
	song.fix(TidyFixInput{Fix: TidyFixColor, Kind: "drums", Color: &tidyGreen}, TidyFixed)
	stale := readTidyRules(t, song.service, song.host)
	song.saveRule(TidyRuleFromFixInput{Kind: "drums"}, TidyRulesSaved)
	if row := song.row("Kick"); *row.NewColor != tidyGreen || len(row.Fixed) != 0 {
		t.Fatalf("Kick = %+v", row)
	}
	// A page of rules that was open keeps nothing from before, and other songs ask
	// for a fresh survey.
	saveTidyRules(t, song.service, song.host, stale, TidyRulesChangedElsewhere)
	if view := second.view(); view.State != TidyStateOutdated || view.OutdatedBy != TidyOutdatedByRules {
		t.Fatalf("the other song = %+v", view)
	}
	// Pressed twice: there is nothing left to save.
	song.saveRule(TidyRuleFromFixInput{Kind: "drums"}, TidyFixInvalid)

	// The standard's color again removes the rule.
	standard := readTidyRules(t, song.service, song.host).Standard.kind("drums").Color
	song.fix(TidyFixInput{Fix: TidyFixColor, Kind: "drums", Color: &standard}, TidyFixed)
	if got := song.saveRule(TidyRuleFromFixInput{Kind: "drums"}, TidyRulesSaved); !strings.Contains(got.Summary, "standard's color again") {
		t.Fatalf("summary = %q", got.Summary)
	}
	data, err := os.ReadFile(filepath.Join(song.host.PluginDataRoot, tidyRulesFileName))
	if err != nil || strings.Contains(string(data), "drums") {
		t.Fatalf("rules = %s, %v", data, err)
	}
}

func TestTidyRuleSaysWhenTheNewNameLosesTheWord(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "808"}, TidyInspectedTrack{Name: "909"})
	song.kind("808", "bass")
	song.fix(TidyFixInput{Fix: TidyFixName, Place: 1, Name: "Low End"}, TidyFixed)
	if got := song.saveRule(TidyRuleFromFixInput{Place: 1, Word: "808"}, TidyRulesSaved); !strings.Contains(got.Summary, "“Low End” does not have the word") {
		t.Fatalf("summary = %s", got.Summary)
	}
	song.kind("909", "drums")
	song.fix(TidyFixInput{Fix: TidyFixName, Place: 2, Name: "909 Main"}, TidyFixed)
	if got := song.saveRule(TidyRuleFromFixInput{Place: 2, Word: "909"}, TidyRulesSaved); strings.Contains(got.Summary, "new name") {
		t.Fatalf("summary = %s", got.Summary)
	}
}

// The other fixes stay when one of them becomes a rule, and the rule stays when the
// proposal goes.
func TestTidyRuleKeepsTheOtherFixes(t *testing.T) {
	song := newTidyFixSong(t, TidyInspectedTrack{Name: "Kick"}, TidyInspectedTrack{Name: "808"}, TidyInspectedTrack{Name: "Audio 3"}, TidyInspectedTrack{Name: "Snare Verb"})
	song.kind("808", "bass")
	song.kind("Snare Verb", "bus_fx")
	song.fix(TidyFixInput{Fix: TidyFixName, Place: 3, Name: "Room mic"}, TidyFixed)
	song.fix(TidyFixInput{Fix: TidyFixMove, Place: 1, By: 1}, TidyFixed)
	before := song.order()
	song.saveRule(TidyRuleFromFixInput{Place: 2, Word: "808"}, TidyRulesSaved)
	if got := song.order(); got != before || len(song.row("808").Fixed) != 0 || song.row("808").KindID != "bass" ||
		!slices.Equal(song.row("Snare Verb").Fixed, []string{TidyFixedKind}) || song.row("Audio 3").NewName != "Room mic" ||
		!slices.Equal(song.row("Kick").Fixed, []string{TidyFixedPlace}) {
		t.Fatalf("order = %s, was %s, rows = %+v", got, before, song.view().Rows)
	}
	if _, err := song.service.DismissTidyProposal(song.host, TidyProposalActionInput{ProposalID: song.id}); err != nil {
		t.Fatal(err)
	}
	if rules := readTidyRules(t, song.service, song.host); !containsTidyWord(rules.Rules.kind("bass").Words, "808") {
		t.Fatal("the rule went with the proposal")
	}
	studio, err := song.service.ReadStudioRules(HostContext{WorkspaceID: "studio", PluginDataRoot: song.host.PluginDataRoot})
	if err != nil || !containsTidyWord(studio.Rules.kind("bass").Words, "808") {
		t.Fatalf("REAPER Studio reads %+v, %v", studio.Rules, err)
	}
}

// The acceptance demo's core, through the real runner, inspector and applier.
func TestTidyLuaAppliesFixesAndFollowsTheSavedRule(t *testing.T) {
	lua := startTidyLua(t)
	for _, name := range []string{"808", "Synth Bass", "Snare Verb", "Kick", "Audio 3"} {
		lua.do(`add{name=%q}`, name)
	}
	survey, view := lua.survey()
	if survey.UnplacedCount != 3 || view.Rows[1].Selectable || view.Rows[2].Selectable {
		t.Fatalf("survey = %+v, rows = %+v", survey, view.Rows)
	}
	song := tidyFixSong{t: t, service: lua.service, host: lua.host, id: survey.ProposalID}
	song.kind("808", "bass")
	song.saveRule(TidyRuleFromFixInput{Place: 1, Word: "808"}, TidyRulesSaved)
	song.kind("Snare Verb", "bus_fx")
	song.fix(TidyFixInput{Fix: TidyFixName, Place: 5, Name: "Room mic"}, TidyFixed)
	song.fix(TidyFixInput{Fix: TidyFixMove, Place: 4, By: 1}, TidyFixed)
	song.fix(TidyFixInput{Fix: TidyFixColor, Kind: "drums", Color: &tidyGreen}, TidyFixed)

	want := song.order()
	view = song.view()
	count := 0
	for _, row := range view.Rows {
		if row.Selectable {
			count++
		}
	}
	result, err := lua.service.RunTidyApplySelection(t.Context(), lua.host, TidyApplySelectionInput{
		ProposalID: survey.ProposalID, ProposalRevision: view.Revision, SelectedRows: fmt.Sprintf("1-%d", count), SelectedCount: count,
	})
	if err != nil || result.Outcome != TidyReportOutcomeApplied || result.AppliedCount != count {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if want != "Synth Bass, Kick, 808, Snare Verb, Audio 3" {
		t.Fatalf("proposed order = %s", want)
	}
	lua.wantTracks("Synth Bass, Kick*, 808*, Snare Verb*, Room mic")
	if label := lua.do("undo()"); label != "Ori: tidy project" {
		t.Fatalf("undo label = %q", label)
	}
	lua.wantTracks("808, Synth Bass, Snare Verb, Kick, Audio 3")

	// Another song starts from the saved rule and from nothing else.
	lua.do("clear()")
	lua.do(`add{name="Snare Verb"}`)
	lua.do(`add{name="808 Glide"}`)
	_, view = lua.survey()
	if view.Rows[0].KindID != "drums" || view.Rows[1].KindID != "bass" || len(view.Rows[0].Fixed)+len(view.Rows[1].Fixed) != 0 {
		t.Fatalf("rows = %+v", view.Rows)
	}
}
