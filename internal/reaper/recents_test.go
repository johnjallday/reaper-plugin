package reaper

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	recentsTestNonce = "000102030405060708090a0b0c0d0e0f"
	recentsA         = "/Fixture/A/Song.rpp"
	recentsB         = "/Fixture/B/Song.rpp"
)

func recentsKey(t *testing.T, path string) string {
	t.Helper()
	nonce, err := hex.DecodeString(recentsTestNonce)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, nonce)
	_, _ = mac.Write([]byte(path))
	return hex.EncodeToString(mac.Sum(nil))
}

func recentsCall(t *testing.T, nonce string, keys ...string) map[string]any {
	t.Helper()
	return map[string]any{
		"protocol_version": 1, "operation_id": "project.recents.read",
		"context": map[string]any{"workspace_id": "", "workspace_root": "", "project_entry": "", "plugin_data_root": "", "scopes": []string{}},
		"input":   map[string]any{"nonce": nonce, "candidate_keys": keys},
	}
}

func recentsArguments(t *testing.T, call any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// recentsConfig writes a configuration the way REAPER 7.83 was seen to: the
// count in [reaper], the numbered slots in [Recent].
func recentsConfig(count string, slots ...string) string {
	var config strings.Builder
	config.WriteString("[reaper]\nhasrecentsec=1\n")
	if count != "" {
		config.WriteString("numrecent=" + count + "\n")
	}
	config.WriteString("\n[Recent]\n")
	for index, path := range slots {
		fmt.Fprintf(&config, "recent%02d=%s\n", index+1, path)
	}
	return config.String()
}

type recentsProbeStub struct {
	data  string
	ok    bool
	reads int
}

func (s *recentsProbeStub) ReadRecentsConfig(context.Context) ([]byte, bool) {
	s.reads++
	return []byte(s.data), s.ok
}

func readRecents(t *testing.T, probe *recentsProbeStub, keys ...string) ProjectRecentsResult {
	t.Helper()
	service := NewService(&Manager{}, ProbeSet{Recents: probe}, nil)
	result, err := service.ProjectRecents(context.Background(), recentsArguments(t, recentsCall(t, recentsTestNonce, keys...)))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestProjectRecentsKeyIsTheAgreedVector(t *testing.T) {
	const want = "93b3ad7723b4bfca26d0326ee06025b81526617acd9895ff1118c5f337e84514"
	if got := recentsKey(t, recentsB); got != want {
		t.Fatalf("test helper key = %s", got)
	}
	result := readRecents(t, &recentsProbeStub{data: recentsConfig("2", recentsA, recentsB), ok: true}, want)
	if !result.Complete || !slices.Equal(result.Indices, []int{0}) {
		t.Fatalf("the agreed key did not match its path: %+v", result)
	}
}

// The menu readings of the person-operated runs of 2026-11-29 on REAPER 7.83,
// with the count and the slots that were on disk at that moment.
func TestProjectRecentsAnswersWhatTheMenuShowed(t *testing.T) {
	a, b := recentsKey(t, recentsA), recentsKey(t, recentsB)
	for _, test := range []struct {
		name  string
		count string
		slots []string
		menu  []int // candidate 0 is A, 1 is B
	}{
		{"two opened, A last", "2", []string{recentsB, recentsA}, []int{0, 1}},
		{"cleared, leftovers on disk", "0", []string{recentsB, recentsA}, []int{}},
		{"B opened after the clear, A is a leftover", "1", []string{recentsB, recentsA}, []int{1}},
		{"restarted, both listed again", "2", []string{recentsA, recentsB}, []int{1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := readRecents(t, &recentsProbeStub{data: recentsConfig(test.count, test.slots...), ok: true}, a, b)
			if !result.Complete || result.Indices == nil || !slices.Equal(result.Indices, test.menu) {
				t.Fatalf("result = %+v, want %v", result, test.menu)
			}
		})
	}
}

func TestProjectRecentsOrdersByNumberNotByLine(t *testing.T) {
	config := "[Recent]\nrecent03=/c\nrecent01=/a\nrecent02=/b\n\n[reaper]\nnumrecent=3\n"
	result := readRecents(t, &recentsProbeStub{data: config, ok: true}, recentsKey(t, "/a"), recentsKey(t, "/b"), recentsKey(t, "/c"))
	if !result.Complete || !slices.Equal(result.Indices, []int{2, 1, 0}) {
		t.Fatalf("result = %+v", result)
	}
	// More than nine slots sort as numbers.
	slots := make([]string, 12)
	keys := make([]string, 12)
	want := make([]int, 12)
	for index := range slots {
		slots[index] = fmt.Sprintf("/p/%d.rpp", index)
		keys[index] = recentsKey(t, slots[index])
		want[index] = 11 - index
	}
	result = readRecents(t, &recentsProbeStub{data: recentsConfig("12", slots...), ok: true}, keys...)
	if !slices.Equal(result.Indices, want) {
		t.Fatalf("indices = %v, want %v", result.Indices, want)
	}
}

func TestProjectRecentsSkipsUnrelatedAndRepeatedEntries(t *testing.T) {
	a, b := recentsKey(t, recentsA), recentsKey(t, recentsB)
	config := recentsConfig("5", recentsA, "/Elsewhere/Song.rpp", recentsB, recentsA, "/Fixture/C/Song.rpp")
	result := readRecents(t, &recentsProbeStub{data: config, ok: true}, b, a)
	if !result.Complete || !slices.Equal(result.Indices, []int{1, 0}) {
		t.Fatalf("result = %+v", result)
	}
	result = readRecents(t, &recentsProbeStub{data: config, ok: true}, recentsKey(t, "/Fixture/D/Song.rpp"))
	if !result.Complete || result.Indices == nil || len(result.Indices) != 0 {
		t.Fatalf("no match = %+v", result)
	}
	// Case, Unicode form, aliases and dots are never folded.
	for _, other := range []string{"/fixture/a/song.rpp", "/Fixture/A/../A/Song.rpp", "/private/Fixture/A/Song.rpp", recentsA + "/"} {
		if result = readRecents(t, &recentsProbeStub{data: config, ok: true}, recentsKey(t, other)); len(result.Indices) != 0 {
			t.Fatalf("%q matched", other)
		}
	}
}

// An accented name opened through REAPER's dialog was recorded decomposed. The
// host sends both spellings; the reader compares the recorded bytes only.
func TestProjectRecentsComparesRecordedBytesNotUnicodeForms(t *testing.T) {
	const composed, decomposed = "/Fixture/caf\u00e9.rpp", "/Fixture/cafe\u0301.rpp"
	probe := &recentsProbeStub{data: recentsConfig("1", decomposed), ok: true}
	if result := readRecents(t, probe, recentsKey(t, composed)); !result.Complete || len(result.Indices) != 0 {
		t.Fatalf("composed only = %+v", result)
	}
	if result := readRecents(t, probe, recentsKey(t, composed), recentsKey(t, decomposed)); !slices.Equal(result.Indices, []int{1}) {
		t.Fatalf("both spellings = %+v", result)
	}
}

func TestProjectRecentsIsIncompleteForAnyOtherConfiguration(t *testing.T) {
	long := "/" + strings.Repeat("x", maxRecentsEntryBytes)
	many := func(count string, total int) string {
		var config strings.Builder
		config.WriteString("[reaper]\nnumrecent=" + count + "\n[Recent]\n")
		for index := range total {
			fmt.Fprintf(&config, "recent%02d=/p\n", index%99+1)
		}
		return config.String()
	}
	for name, config := range map[string]string{
		"empty file":                       "",
		"never used: neither key":          "[reaper]\nx=1\n",
		"count missing":                    recentsConfig("", recentsA),
		"count empty":                      "[reaper]\nnumrecent=\n[Recent]\nrecent01=" + recentsA + "\n",
		"count negative":                   recentsConfig("-1", recentsA),
		"count signed":                     recentsConfig("+1", recentsA),
		"count padded":                     recentsConfig("01", recentsA),
		"count with a blank":               recentsConfig("1 ", recentsA),
		"count hexadecimal":                recentsConfig("0x1", recentsA),
		"count over 99":                    recentsConfig("100", recentsA),
		"count not ASCII digits":           recentsConfig("\u0661", recentsA),
		"count key with a blank":           "[reaper]\nnumrecent =1\n[Recent]\nrecent01=" + recentsA + "\n",
		"count key indented":               "[reaper]\n numrecent=1\n[Recent]\nrecent01=" + recentsA + "\n",
		"count repeated":                   "[reaper]\nnumrecent=1\nnumrecent=1\n[Recent]\nrecent01=" + recentsA + "\n",
		"count repeated in other case":     "[reaper]\nnumrecent=0\nNumRecent=1\n[Recent]\nrecent01=" + recentsA + "\n",
		"count repeated with a blank":      "[reaper]\nnumrecent=0\nnumrecent =1\n[Recent]\nrecent01=" + recentsA + "\n",
		"count in another section":         "[other]\nnumrecent=1\n[Recent]\nrecent01=" + recentsA + "\n",
		"count before any section":         "numrecent=1\n[Recent]\nrecent01=" + recentsA + "\n",
		"two reaper sections":              "[reaper]\nnumrecent=0\n[reaper]\nx=1\n",
		"two reaper sections, other case":  "[reaper]\nnumrecent=0\n[REAPER]\nx=1\n",
		"no list for a count":              "[reaper]\nnumrecent=1\n",
		"two lists":                        recentsConfig("1", recentsA) + "[Recent]\nrecent01=" + recentsB + "\n",
		"two lists, other case":            recentsConfig("1", recentsA) + "[recent]\n",
		"gap at the start":                 "[reaper]\nnumrecent=2\n[Recent]\nrecent02=" + recentsA + "\nrecent03=" + recentsB + "\n",
		"gap inside":                       "[reaper]\nnumrecent=3\n[Recent]\nrecent01=" + recentsA + "\nrecent03=" + recentsB + "\n",
		"count above the slots":            recentsConfig("3", recentsA, recentsB),
		"active slot repeated":             recentsConfig("1", recentsA) + "recent01=" + recentsB + "\n",
		"active slot repeated, other case": recentsConfig("1", recentsA) + "Recent01=" + recentsB + "\n",
		"one-digit number":                 "[reaper]\nnumrecent=1\n[Recent]\nrecent1=" + recentsA + "\n",
		"three-digit number":               recentsConfig("1", recentsA) + "recent100=" + recentsB + "\n",
		"number zero":                      recentsConfig("1", recentsA) + "recent00=" + recentsB + "\n",
		"not a number":                     recentsConfig("1", recentsA) + "recentxx=" + recentsB + "\n",
		"another key in the list":          recentsConfig("1", recentsA) + "order=1\n",
		"a line without a value":           recentsConfig("1", recentsA) + "stray\n",
		"a slot key with a blank":          "[reaper]\nnumrecent=1\n[Recent]\nrecent01 =" + recentsA + "\n",
		"an indented slot key":             "[reaper]\nnumrecent=1\n[Recent]\n recent01=" + recentsA + "\n",
		"an indented header":               "[reaper]\nnumrecent=1\n [Recent]\nrecent01=" + recentsA + "\n",
		"text after a header":              "[reaper]\nnumrecent=1\n[Recent]x\nrecent01=" + recentsA + "\n",
		"an unclosed header":               "[reaper]\nnumrecent=0\n[Recent\n",
		"a NUL byte":                       recentsConfig("1", recentsA) + "[x]\ny=\x00\n",
		"a byte order mark":                "\ufeff[reaper]\nnumrecent=0\n",
		"an entry over its bound":          recentsConfig("1", long),
		"a leftover over its bound":        recentsConfig("0", long),
		"too many entries":                 many("1", maxRecentsEntries+1),
		"too many lines":                   recentsConfig("0") + strings.Repeat("\n", maxRecentsConfigLines),
		"too many bytes":                   recentsConfig("0") + "[x]\ny=" + strings.Repeat("z", maxRecentsConfigBytes),
	} {
		t.Run(name, func(t *testing.T) {
			result := readRecents(t, &recentsProbeStub{data: config, ok: true}, recentsKey(t, recentsA), recentsKey(t, recentsB))
			if result.Complete || result.Indices == nil || len(result.Indices) != 0 {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

func TestProjectRecentsAcceptsWhatTheRulesAllow(t *testing.T) {
	entryAtBound := "/" + strings.Repeat("x", maxRecentsEntryBytes-1)
	ninetyNine := make([]string, 99)
	for index := range ninetyNine {
		ninetyNine[index] = fmt.Sprintf("/p/%d", index)
	}
	ninetyNine[0] = recentsA
	for name, test := range map[string]struct {
		config string
		want   []int
	}{
		"zero without a list":                 {"[reaper]\nnumrecent=0\n", []int{}},
		"zero does not read a malformed list": {"[reaper]\nnumrecent=0\n[Recent]\nstray\nrecent1=" + recentsA + "\n[Recent]\n", []int{}},
		"list before the count":               {"[Recent]\nrecent01=" + recentsA + "\n[reaper]\nnumrecent=1\n", []int{0}},
		"CRLF lines":                          {strings.ReplaceAll(recentsConfig("1", recentsA), "\n", "\r\n"), []int{0}},
		"no newline at the end":               {strings.TrimSuffix(recentsConfig("1", recentsA), "\n"), []int{0}},
		"other sections with odd bytes":       {recentsConfig("1", recentsA) + "[x]\ny=\xff\xfe\x01\n", []int{0}},
		"an equals sign in a path":            {recentsConfig("1", "/a=b.rpp"), []int{}},
		"a leftover slot repeated":            {recentsConfig("1", recentsA, recentsB) + "recent02=" + recentsB + "\n", []int{0}},
		"an entry at its bound":               {recentsConfig("2", recentsA, entryAtBound), []int{0}},
		"the longest list":                    {recentsConfig("99", ninetyNine...), []int{0}},
	} {
		t.Run(name, func(t *testing.T) {
			result := readRecents(t, &recentsProbeStub{data: test.config, ok: true}, recentsKey(t, recentsA))
			if !result.Complete || !slices.Equal(result.Indices, test.want) {
				t.Fatalf("result = %+v, want %v", result, test.want)
			}
		})
	}
}

// A value that is not an exact absolute path is skipped, never repaired, and
// does not make the rest of the list unreadable.
func TestProjectRecentsSkipsValuesThatAreNotExactPaths(t *testing.T) {
	for _, value := range []string{
		"", "Song.rpp", "./Song.rpp", "~/Song.rpp", `C:\Song.rpp`, "file:///Song.rpp",
		" " + recentsB, recentsB + " ", "\t" + recentsB, recentsB + "\t", `"` + recentsB + `"`, "'" + recentsB + "'",
		"/Fixture/\x01.rpp", "/Fixture/\x7f.rpp", "/Fixture/\u0085.rpp", "/Fixture/\xff.rpp",
	} {
		keys := []string{recentsKey(t, recentsA), recentsKey(t, recentsB)}
		if value != "" {
			if key := recentsKey(t, value); !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		}
		result := readRecents(t, &recentsProbeStub{data: recentsConfig("2", recentsA, value), ok: true}, keys...)
		if !result.Complete || !slices.Equal(result.Indices, []int{0}) {
			t.Errorf("%q: result = %+v", value, result)
		}
	}
}

func TestProjectRecentsWithoutAReadableConfigurationIsIncomplete(t *testing.T) {
	if result := readRecents(t, &recentsProbeStub{data: recentsConfig("1", recentsA)}, recentsKey(t, recentsA)); result.Complete || result.Indices == nil || len(result.Indices) != 0 {
		t.Fatalf("unreadable = %+v", result)
	}
	arguments := recentsArguments(t, recentsCall(t, recentsTestNonce, recentsKey(t, recentsA)))
	for name, service := range map[string]*Service{"no service": nil, "no probe": NewService(&Manager{}, ProbeSet{}, nil)} {
		result, err := service.ProjectRecents(context.Background(), arguments)
		if err != nil || result.Complete || result.Indices == nil || len(result.Indices) != 0 {
			t.Fatalf("%s = %+v, %v", name, result, err)
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	service := NewService(&Manager{}, ProbeSet{Recents: &recentsProbeStub{data: recentsConfig("1", recentsA), ok: true}}, nil)
	if result, err := service.ProjectRecents(cancelled, arguments); err != nil || result.Complete {
		t.Fatalf("cancelled = %+v, %v", result, err)
	}
	encoded, err := json.Marshal(incompleteRecents())
	if err != nil || string(encoded) != `{"complete":false,"indices":[]}` {
		t.Fatalf("incomplete = %s, %v", encoded, err)
	}
}

// Every invalid call gets the same text, reads nothing, and quotes nothing.
func TestProjectRecentsRefusesEveryOtherCallWithOneText(t *testing.T) {
	a := recentsKey(t, recentsA)
	tooMany := make([]string, maxRecentsKeys+1)
	for index := range tooMany {
		tooMany[index] = fmt.Sprintf("%064x", index)
	}
	change := func(edit func(call, host, input map[string]any)) string {
		call := recentsCall(t, recentsTestNonce, a)
		host, _ := call["context"].(map[string]any)
		input, _ := call["input"].(map[string]any)
		edit(call, host, input)
		return string(recentsArguments(t, call))
	}
	calls := map[string]string{
		"nothing":               "",
		"null":                  "null",
		"a list":                "[]",
		"broken JSON":           `{"protocol_version":1`,
		"text after the call":   change(func(_, _, _ map[string]any) {}) + "{}",
		"another protocol":      change(func(call, _, _ map[string]any) { call["protocol_version"] = 2 }),
		"protocol as text":      change(func(call, _, _ map[string]any) { call["protocol_version"] = "1" }),
		"another operation":     change(func(call, _, _ map[string]any) { call["operation_id"] = "profile.read" }),
		"no operation":          change(func(call, _, _ map[string]any) { delete(call, "operation_id") }),
		"no context":            change(func(call, _, _ map[string]any) { delete(call, "context") }),
		"null context":          change(func(call, _, _ map[string]any) { call["context"] = nil }),
		"another argument":      change(func(call, _, _ map[string]any) { call["agent"] = "x" }),
		"a workspace":           change(func(_, host, _ map[string]any) { host["workspace_id"] = "secret-value" }),
		"a blank workspace":     change(func(_, host, _ map[string]any) { host["workspace_id"] = " " }),
		"a workspace root":      change(func(_, host, _ map[string]any) { host["workspace_root"] = "/secret-value" }),
		"a project":             change(func(_, host, _ map[string]any) { host["project_entry"] = "/secret-value.rpp" }),
		"a data root":           change(func(_, host, _ map[string]any) { host["plugin_data_root"] = "/secret-value" }),
		"a scope":               change(func(_, host, _ map[string]any) { host["scopes"] = []string{"secret-value"} }),
		"scopes as text":        change(func(_, host, _ map[string]any) { host["scopes"] = "secret-value" }),
		"another context field": change(func(_, host, _ map[string]any) { host["agent_id"] = "" }),
		"a null workspace":      change(func(_, host, _ map[string]any) { host["workspace_id"] = nil }),
		"no nonce":              change(func(_, _, input map[string]any) { delete(input, "nonce") }),
		"a short nonce":         change(func(_, _, input map[string]any) { input["nonce"] = recentsTestNonce[2:] }),
		"a long nonce":          change(func(_, _, input map[string]any) { input["nonce"] = recentsTestNonce + "00" }),
		"an upper-case nonce":   change(func(_, _, input map[string]any) { input["nonce"] = strings.ToUpper(recentsTestNonce) }),
		"a nonce not in hex":    change(func(_, _, input map[string]any) { input["nonce"] = strings.Repeat("g", 32) }),
		"a null nonce":          change(func(_, _, input map[string]any) { input["nonce"] = nil }),
		"no keys":               change(func(_, _, input map[string]any) { input["candidate_keys"] = []string{} }),
		"null keys":             change(func(_, _, input map[string]any) { input["candidate_keys"] = nil }),
		"keys as text":          change(func(_, _, input map[string]any) { input["candidate_keys"] = a }),
		"too many keys":         change(func(_, _, input map[string]any) { input["candidate_keys"] = tooMany }),
		"a key twice":           change(func(_, _, input map[string]any) { input["candidate_keys"] = []string{a, a} }),
		"a short key":           change(func(_, _, input map[string]any) { input["candidate_keys"] = []string{a[2:]} }),
		"an upper-case key":     change(func(_, _, input map[string]any) { input["candidate_keys"] = []string{strings.ToUpper(a)} }),
		"a key not in hex":      change(func(_, _, input map[string]any) { input["candidate_keys"] = []string{strings.Repeat("z", 64)} }),
		"a null key":            change(func(_, _, input map[string]any) { input["candidate_keys"] = []any{nil} }),
		"a path as a key":       change(func(_, _, input map[string]any) { input["candidate_keys"] = []string{"/secret-value.rpp"} }),
		"another input":         change(func(_, _, input map[string]any) { input["paths"] = []string{"/secret-value.rpp"} }),
		"an input name in case": strings.Replace(change(func(_, _, _ map[string]any) {}), `"nonce"`, `"Nonce"`, 1),
		"an input twice": strings.Replace(change(func(_, _, _ map[string]any) {}), `"nonce":`,
			`"nonce":"`+recentsTestNonce+`","nonce":`, 1),
	}
	for name, arguments := range calls {
		t.Run(name, func(t *testing.T) {
			probe := &recentsProbeStub{data: recentsConfig("1", recentsA), ok: true}
			service := NewService(&Manager{}, ProbeSet{Recents: probe}, nil)
			result, err := service.ProjectRecents(context.Background(), json.RawMessage(arguments))
			if err != ErrProjectRecentsRequest || result.Complete || len(result.Indices) != 0 { //nolint:errorlint // the one fixed error, not a wrapped one
				t.Fatalf("result = %+v, %v", result, err)
			}
			if probe.reads != 0 {
				t.Fatal("an invalid call read the configuration")
			}
			if text := err.Error(); text != "project recents request is invalid" {
				t.Fatalf("text = %q", text)
			}
		})
	}
	// The valid call, its least form, and the largest one.
	for name, arguments := range map[string]string{
		"valid":          change(func(_, _, _ map[string]any) {}),
		"empty context":  change(func(call, _, _ map[string]any) { call["context"] = map[string]any{} }),
		"null scopes":    change(func(_, host, _ map[string]any) { host["scopes"] = nil }),
		"256 keys":       change(func(_, _, input map[string]any) { input["candidate_keys"] = tooMany[:maxRecentsKeys] }),
		"all-zero nonce": change(func(_, _, input map[string]any) { input["nonce"] = strings.Repeat("0", 32) }),
	} {
		if _, err := DecodeProjectRecentsCall(json.RawMessage(arguments)); err != nil {
			t.Errorf("%s was refused", name)
		}
	}
}

func TestProjectRecentsLargestAnswerFitsTheDeclaredOutput(t *testing.T) {
	slots, keys := make([]string, 0, 99), make([]string, 0, maxRecentsKeys)
	for index := range maxRecentsKeys {
		path := fmt.Sprintf("/p/%d.rpp", index)
		keys = append(keys, recentsKey(t, path))
		if index >= maxRecentsKeys-99 {
			slots = append(slots, path)
		}
	}
	result := readRecents(t, &recentsProbeStub{data: recentsConfig("99", slots...), ok: true}, keys...)
	if !result.Complete || len(result.Indices) != 99 || result.Indices[0] != 255 || result.Indices[98] != 157 {
		t.Fatalf("result = %+v", result)
	}
	encoded, err := json.Marshal(result)
	// The service sends the answer twice: as structured content and as text.
	if err != nil || 2*len(encoded) > maxRecentsOutputBytes {
		t.Fatalf("answer is %d bytes, %v", len(encoded), err)
	}
}

func FuzzParseRecents(f *testing.F) {
	f.Add([]byte(recentsConfig("2", recentsA, recentsB)))
	f.Add([]byte(recentsConfig("0", recentsA)))
	f.Add([]byte("[reaper]\r\nnumrecent=1\r\n[Recent]\r\nrecent01=/a\r\n"))
	f.Add([]byte("[Recent]\nrecent01=/a\n[reaper]\nnumrecent=99"))
	f.Fuzz(func(t *testing.T, data []byte) {
		paths, ok := parseRecents(data)
		if !ok && paths != nil || len(paths) > maxRecentsCount {
			t.Fatalf("%d paths, %v", len(paths), ok)
		}
		for _, path := range paths {
			if !exactRecentPath(path) || len(path) > maxRecentsEntryBytes {
				t.Fatalf("returned a value that is not an exact path: %q", path)
			}
		}
	})
}
