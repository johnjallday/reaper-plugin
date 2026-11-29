package reaper

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// project.recents.read compares locations the host already knows with the
// recent-projects list REAPER last wrote to its own configuration. The host
// sends one keyed digest per exact path spelling; the answer is which of those
// digests are in the list, newest recorded position first. No path crosses the
// wire in either direction, nothing a recorded path names is looked at, and
// nothing is logged. It is called by the host itself, never offered to an
// agent, and needs no running application.
//
// The rules about the file were observed on REAPER 7.83: `numrecent` in
// [reaper] is the length of the list, the list is `recent01` to that number in
// [Recent], the highest number is the newest, and slots above the count are
// leftovers the person may have cleared. Anything else is not guessed at.

const (
	ProjectRecentsOperation = "project.recents.read"

	maxRecentsKeys        = 256
	maxRecentsOutputBytes = 4096
	recentsNonceBytes     = 16

	maxRecentsConfigBytes = 2 << 20
	maxRecentsConfigLines = 8192
	maxRecentsEntries     = 256
	maxRecentsEntryBytes  = 4096
	// maxRecentsCount is the longest list two-digit slot numbers can hold.
	maxRecentsCount = 99
)

// ProjectRecentsCallSchema is the argument schema the service advertises for
// the operation: the protocol envelope around the input the manifest declares.
// DecodeProjectRecentsCall enforces it, and more, without quoting a value.
const ProjectRecentsCallSchema = `{"type":"object","additionalProperties":false,"required":["protocol_version","operation_id","context","input"],"properties":{"protocol_version":{"type":"integer"},"operation_id":{"type":"string"},"context":{"type":"object"},"input":{"type":"object","additionalProperties":false,"required":["nonce","candidate_keys"],"properties":{"nonce":{"type":"string","minLength":32,"maxLength":32},"candidate_keys":{"type":"array","minItems":1,"maxItems":256,"items":{"type":"string","minLength":64,"maxLength":64}}}}}}`

// ErrProjectRecentsRequest is the one answer to a call that is not valid. It
// never says what was wrong, so no value of the call can appear in it.
var ErrProjectRecentsRequest = errors.New("project recents request is invalid")

// RecentsProbe reads REAPER's configuration from the fixed platform location,
// whole and unchanged while it was read, or reports that it could not.
type RecentsProbe interface {
	ReadRecentsConfig(context.Context) ([]byte, bool)
}

// ProjectRecentsInput is a validated request.
type ProjectRecentsInput struct {
	nonce [recentsNonceBytes]byte
	keys  map[[sha256.Size]byte]int
}

// ProjectRecentsResult is the answer. Complete with no indices means that no
// compared location is in the list, not that the list is empty; a result that
// is not complete never carries an index.
type ProjectRecentsResult struct {
	Complete bool  `json:"complete"`
	Indices  []int `json:"indices"`
}

func incompleteRecents() ProjectRecentsResult {
	return ProjectRecentsResult{Indices: []int{}}
}

// ProjectRecents answers project.recents.read for the raw call arguments.
func (s *Service) ProjectRecents(ctx context.Context, arguments json.RawMessage) (ProjectRecentsResult, error) {
	input, err := DecodeProjectRecentsCall(arguments)
	if err != nil {
		return ProjectRecentsResult{}, err
	}
	if s == nil || s.probes.Recents == nil {
		return incompleteRecents(), nil
	}
	data, ok := s.probes.Recents.ReadRecentsConfig(ctx)
	if !ok || ctx.Err() != nil {
		return incompleteRecents(), nil
	}
	paths, ok := parseRecents(data)
	if !ok {
		return incompleteRecents(), nil
	}
	return ProjectRecentsResult{Complete: true, Indices: matchRecents(input, paths)}, nil
}

// DecodeProjectRecentsCall accepts exactly the declared envelope and input.
// The context must be empty in every field: the operation is machine-level,
// and a call made on behalf of a workspace, a project or an agent carries
// something there. That is a second guard, not authentication.
func DecodeProjectRecentsCall(arguments json.RawMessage) (ProjectRecentsInput, error) {
	var (
		invalid         = ProjectRecentsInput{}
		protocolVersion int
		operationID     string
		nonce           string
		keys            []string
		scopes          []string
	)
	call, ok := exactObject(arguments, []string{"protocol_version", "operation_id", "context", "input"}, nil)
	if !ok || json.Unmarshal(call["protocol_version"], &protocolVersion) != nil || protocolVersion != ServiceProtocolVersion ||
		json.Unmarshal(call["operation_id"], &operationID) != nil || operationID != ProjectRecentsOperation {
		return invalid, ErrProjectRecentsRequest
	}
	host, ok := exactObject(call["context"], nil, []string{"workspace_id", "workspace_root", "project_entry", "plugin_data_root", "scopes"})
	if !ok {
		return invalid, ErrProjectRecentsRequest
	}
	for name, raw := range host {
		if name == "scopes" {
			if json.Unmarshal(raw, &scopes) != nil || len(scopes) != 0 {
				return invalid, ErrProjectRecentsRequest
			}
			continue
		}
		if !bytes.Equal(raw, []byte(`""`)) {
			return invalid, ErrProjectRecentsRequest
		}
	}
	input, ok := exactObject(call["input"], []string{"nonce", "candidate_keys"}, nil)
	if !ok || json.Unmarshal(input["nonce"], &nonce) != nil || json.Unmarshal(input["candidate_keys"], &keys) != nil ||
		len(keys) < 1 || len(keys) > maxRecentsKeys {
		return invalid, ErrProjectRecentsRequest
	}
	result := ProjectRecentsInput{keys: make(map[[sha256.Size]byte]int, len(keys))}
	if !decodeLowerHex(result.nonce[:], nonce) {
		return invalid, ErrProjectRecentsRequest
	}
	for index, encoded := range keys {
		var key [sha256.Size]byte
		if !decodeLowerHex(key[:], encoded) {
			return invalid, ErrProjectRecentsRequest
		}
		if _, repeated := result.keys[key]; repeated {
			return invalid, ErrProjectRecentsRequest
		}
		result.keys[key] = index
	}
	return result, nil
}

// exactObject decodes one JSON object whose names are exactly the required
// ones plus any of the optional ones, each at most once.
func exactObject(raw json.RawMessage, required, optional []string) (map[string]json.RawMessage, bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, false
	}
	object := make(map[string]json.RawMessage, len(required)+len(optional))
	for decoder.More() {
		token, err := decoder.Token()
		name, isName := token.(string)
		if err != nil || !isName || !containsName(required, name) && !containsName(optional, name) {
			return nil, false
		}
		if _, repeated := object[name]; repeated {
			return nil, false
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return nil, false
		}
		object[name] = value
	}
	if _, err := decoder.Token(); err != nil || decoder.More() {
		return nil, false
	}
	for _, name := range required {
		if _, present := object[name]; !present {
			return nil, false
		}
	}
	return object, true
}

func containsName(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

// decodeLowerHex fills target from exactly twice as many lowercase hex digits.
func decodeLowerHex(target []byte, encoded string) bool {
	if len(encoded) != hex.EncodedLen(len(target)) || strings.ToLower(encoded) != encoded {
		return false
	}
	_, err := hex.Decode(target, []byte(encoded))
	return err == nil
}

// matchRecents returns the index of every candidate in the list, in list
// order, each once. The recorded bytes are compared exactly as they are.
func matchRecents(input ProjectRecentsInput, paths [][]byte) []int {
	indices := make([]int, 0, min(len(paths), len(input.keys)))
	seen := make(map[int]struct{}, len(input.keys))
	for _, path := range paths {
		mac := hmac.New(sha256.New, input.nonce[:])
		_, _ = mac.Write(path)
		index, known := input.keys[[sha256.Size]byte(mac.Sum(nil))]
		if !known {
			continue
		}
		if _, repeated := seen[index]; repeated {
			continue
		}
		seen[index] = struct{}{}
		indices = append(indices, index)
	}
	return indices
}

// parseRecents returns the recorded paths of the list, newest first, without
// the entries that are not an exact absolute path. It reports false for a
// configuration that is over a bound, malformed or open to more than one
// reading; it repairs nothing. Slots above the count are never returned.
func parseRecents(data []byte) ([][]byte, bool) {
	if len(data) > maxRecentsConfigBytes || bytes.IndexByte(data, 0) >= 0 {
		return nil, false
	}
	const (
		sectionOther = iota
		sectionReaper
		sectionRecent
	)
	var (
		section        = sectionOther
		lines          int
		reaperSections int
		recentSections int
		countKeys      int
		count          int
		countValid     bool
		entries        int
		malformed      bool // inside [Recent]; a count of zero does not read it
		slots          [maxRecentsCount + 1][]byte
		slotKeys       [maxRecentsCount + 1]int
	)
	for rest := data; len(rest) > 0; {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte{'\n'})
		if lines++; lines > maxRecentsConfigLines {
			return nil, false
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		text := bytes.Trim(line, " \t")
		if len(text) == 0 {
			continue
		}
		if text[0] == '[' {
			// A header REAPER would read differently than it looks is refused.
			if len(text) != len(line) || bytes.IndexByte(text, ']') != len(text)-1 {
				return nil, false
			}
			switch strings.ToLower(string(text[1 : len(text)-1])) {
			case "reaper":
				section = sectionReaper
				reaperSections++
			case "recent":
				section = sectionRecent
				recentSections++
			default:
				section = sectionOther
			}
			continue
		}
		switch section {
		case sectionReaper:
			key, value, found := bytes.Cut(line, []byte{'='})
			if !found || !strings.EqualFold(string(bytes.Trim(key, " \t")), "numrecent") {
				continue
			}
			countKeys++
			count, countValid = recentsCount(value)
			countValid = countValid && len(key) == len("numrecent")
		case sectionRecent:
			if entries++; entries > maxRecentsEntries {
				return nil, false
			}
			key, value, found := bytes.Cut(line, []byte{'='})
			if len(value) > maxRecentsEntryBytes || !found && len(line) > maxRecentsEntryBytes {
				return nil, false
			}
			slot, numbered := recentsSlot(key)
			if !found || !numbered {
				malformed = true
				continue
			}
			slots[slot] = value
			slotKeys[slot]++
		}
	}
	if reaperSections != 1 || countKeys != 1 || !countValid {
		return nil, false
	}
	if count == 0 {
		return nil, true
	}
	if recentSections != 1 || malformed {
		return nil, false
	}
	paths := make([][]byte, 0, count)
	for slot := count; slot >= 1; slot-- {
		if slotKeys[slot] != 1 {
			return nil, false
		}
		if exactRecentPath(slots[slot]) {
			paths = append(paths, slots[slot])
		}
	}
	return paths, true
}

// recentsCount reads 0 to 99 written the one way a count is written.
func recentsCount(value []byte) (int, bool) {
	if len(value) < 1 || len(value) > 2 || len(value) == 2 && value[0] == '0' {
		return 0, false
	}
	count := 0
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return 0, false
		}
		count = count*10 + int(digit-'0')
	}
	return count, true
}

// recentsSlot reads the two-digit number of a `recentNN` key, 01 to 99.
func recentsSlot(key []byte) (int, bool) {
	const prefix = "recent"
	if len(key) != len(prefix)+2 || !strings.EqualFold(string(key[:len(prefix)]), prefix) {
		return 0, false
	}
	tens, ones := key[len(prefix)], key[len(prefix)+1]
	if tens < '0' || tens > '9' || ones < '0' || ones > '9' {
		return 0, false
	}
	slot := int(tens-'0')*10 + int(ones-'0')
	return slot, slot >= 1
}

// exactRecentPath reports whether a recorded value is an absolute path as it
// stands. Outer blanks, which REAPER's own reader drops, make it ambiguous.
func exactRecentPath(value []byte) bool {
	if len(value) == 0 || value[0] != '/' || value[len(value)-1] == ' ' || value[len(value)-1] == '\t' || !utf8.Valid(value) {
		return false
	}
	return bytes.IndexFunc(value, unicode.IsControl) < 0
}
