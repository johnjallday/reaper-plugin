package reaper

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The name styles a type of project can have. Each one changes only the case of
// letters: a name that a person wrote is never rewritten.
const (
	TidyNamesKeep  = "keep"
	TidyNamesTitle = "title"
	TidyNamesUpper = "upper"
)

// The standard's two types of project. The owner can rename and remove them.
const (
	tidyTypeProduction = "production"
	tidyTypeMixing     = "mixing"
)

const (
	tidyKindBuses     = "bus_fx"
	tidyKindReference = "reference"

	maxTidyKinds         = 24
	maxTidyTypes         = 12
	maxTidyKindWords     = 64
	maxTidyRuleNameRunes = 40
	// maxTidyRuleSetBytes keeps the rules, the standard and the envelope inside
	// the 64 KiB that Ori carries in one message.
	maxTidyRuleSetBytes = 24 << 10
)

var (
	tidyAddedKindID = regexp.MustCompile(`^kind-[a-z0-9]{4,32}$`)
	tidyAddedTypeID = regexp.MustCompile(`^type-[a-z0-9]{4,32}$`)

	errTidyRuleSet = errors.New("tidy session rules are invalid")
)

// TidyRuleSet is every rule in force, as the page shows and edits it: the kinds
// with what is the same in every session, and the types of project. Kinds are in
// the standard's order, see naturalTidyOrder.
type TidyRuleSet struct {
	Kinds []TidyKindRule `json:"kinds"`
	Types []TidyTypeRule `json:"types"`
}

type TidyKindRule struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Color TidyRGB  `json:"color"`
	Words []string `json:"words"`
}

// TidyTypeRule is one type of project. Order names every kind once, and Groups
// the kinds whose group row arrives ticked.
type TidyTypeRule struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Order     []string `json:"order"`
	NameStyle string   `json:"name_style"`
	Groups    []string `json:"groups"`
}

// tidyRulesFile is what the owner set, and nothing else. The standard fills in
// the rest each time it is read, so a later standard reaches every rule that was
// left alone, down to the single word.
type tidyRulesFile struct {
	SchemaVersion int                `json:"schema_version"`
	Kinds         []tidyKindOverride `json:"kinds"`
	Types         []tidyTypeOverride `json:"types"`
}

// tidyKindOverride changes one kind of the standard, or with Added is a whole
// kind. One that names a kind the standard no longer has does nothing.
type tidyKindOverride struct {
	ID           string   `json:"id"`
	Added        bool     `json:"added,omitempty"`
	Removed      bool     `json:"removed,omitempty"`
	Name         string   `json:"name,omitempty"`
	Color        *TidyRGB `json:"color,omitempty"`
	WordsAdded   []string `json:"words_added,omitempty"`
	WordsRemoved []string `json:"words_removed,omitempty"`
}

type tidyTypeOverride struct {
	ID        string   `json:"id"`
	Added     bool     `json:"added,omitempty"`
	Removed   bool     `json:"removed,omitempty"`
	Name      string   `json:"name,omitempty"`
	Order     []string `json:"order,omitempty"`
	NameStyle string   `json:"name_style,omitempty"`
	GroupsOn  []string `json:"groups_on,omitempty"`
	GroupsOff []string `json:"groups_off,omitempty"`
}

var tidyKindLabels = map[string]string{
	"drums": "Drums", "bass": "Bass", "guitars": "Guitars", "keys": "Keys",
	"vocals": "Vocals", tidyKindBuses: "Buses and effects", tidyKindReference: "Reference",
}

// tidyKindCanGroup reports whether a kind can get a group. Buses and references
// never do.
func tidyKindCanGroup(id string) bool {
	return validTidyID(id) && id != tidyKindBuses && id != tidyKindReference
}

// embeddedTidyConventions is the standard: tidy_defaults.md, which a test holds
// equal to the conventions file that the Reaper Song blueprint still ships.
func embeddedTidyConventions() (TidyConventions, error) {
	conventions, err := ParseTidyConventions(defaultTidyConventions)
	if err != nil {
		return TidyConventions{}, errors.New("embedded tidy conventions are invalid")
	}
	return conventions, nil
}

// standardTidyRules is the standard as a rule set. Both types follow it as it is;
// they differ once the owner says how.
func standardTidyRules(conventions TidyConventions) TidyRuleSet {
	set := TidyRuleSet{Kinds: []TidyKindRule{}}
	order := []string{}
	for _, role := range conventions.Roles {
		set.Kinds = append(set.Kinds, TidyKindRule{ID: role.Name, Name: role.Label, Color: role.Color, Words: slices.Clone(role.Keywords)})
		order = append(order, role.Name)
	}
	for _, standard := range [][2]string{{tidyTypeProduction, "Production"}, {tidyTypeMixing, "Mixing"}} {
		set.Types = append(set.Types, TidyTypeRule{ID: standard[0], Name: standard[1], Order: slices.Clone(order), NameStyle: TidyNamesKeep, Groups: []string{}})
	}
	return set
}

func (s TidyRuleSet) kind(id string) *TidyKindRule {
	if index := slices.IndexFunc(s.Kinds, func(kind TidyKindRule) bool { return kind.ID == id }); index >= 0 {
		return &s.Kinds[index]
	}
	return nil
}

func (s TidyRuleSet) typeRule(id string) *TidyTypeRule {
	if index := slices.IndexFunc(s.Types, func(rule TidyTypeRule) bool { return rule.ID == id }); index >= 0 {
		return &s.Types[index]
	}
	return nil
}

func (s TidyRuleSet) kindIDs() []string {
	ids := make([]string, len(s.Kinds))
	for index, kind := range s.Kinds {
		ids[index] = kind.ID
	}
	return ids
}

// naturalTidyOrder is the order that nobody set: the standard's kinds in the
// standard's order, and the added ones ahead of buses and references.
// ui/project-tidy/rules.js does the same; both are held to
// testdata/tidy_kind_order_cases.json.
func naturalTidyOrder(standard, kinds []string) []string {
	known := []string{}
	for _, id := range standard {
		if slices.Contains(kinds, id) {
			known = append(known, id)
		}
	}
	added := []string{}
	for _, id := range kinds {
		if !slices.Contains(standard, id) {
			added = append(added, id)
		}
	}
	slot := slices.IndexFunc(known, func(id string) bool { return !tidyKindCanGroup(id) })
	if slot < 0 {
		slot = len(known)
	}
	return slices.Insert(known, slot, added...)
}

// completeTidyOrder makes an order name every kind once: it drops what is no
// kind, and puts a kind it does not name ahead of the first one that follows it
// in the natural order. The page does the same, see naturalTidyOrder.
func completeTidyOrder(order, natural []string) []string {
	complete := []string{}
	for _, id := range order {
		if slices.Contains(natural, id) && !slices.Contains(complete, id) {
			complete = append(complete, id)
		}
	}
	for index := len(natural) - 1; index >= 0; index-- {
		if slices.Contains(complete, natural[index]) {
			continue
		}
		slot := len(complete)
		for _, following := range natural[index+1:] {
			if at := slices.Index(complete, following); at >= 0 {
				slot = at
				break
			}
		}
		complete = slices.Insert(complete, slot, natural[index])
	}
	return complete
}

// resolve fills in the standard wherever the file says nothing. A word belongs to
// one kind: the owner's choice wins over the standard's.
func (f tidyRulesFile) resolve(standard TidyRuleSet) TidyRuleSet {
	kinds := make(map[string]tidyKindOverride, len(f.Kinds))
	claimed := make(map[string]bool)
	for _, kind := range f.Kinds {
		kinds[kind.ID] = kind
	}
	ownWords := make(map[string][]string)
	for _, kind := range f.Kinds {
		if kind.Removed || !kind.Added && standard.kind(kind.ID) == nil {
			continue
		}
		for _, word := range kind.WordsAdded {
			if key := normalizeTidyWords(word); !claimed[key] {
				claimed[key] = true
				ownWords[kind.ID] = append(ownWords[kind.ID], word)
			}
		}
	}

	byID := make(map[string]TidyKindRule)
	ids := []string{}
	for _, kind := range standard.Kinds {
		override := kinds[kind.ID]
		if override.Removed {
			continue
		}
		words := []string{}
		for _, word := range kind.Words {
			if !claimed[normalizeTidyWords(word)] && !containsTidyWord(override.WordsRemoved, word) {
				words = append(words, word)
			}
		}
		kind.Words = append(words, ownWords[kind.ID]...)
		if override.Name != "" {
			kind.Name = override.Name
		}
		if override.Color != nil {
			kind.Color = *override.Color
		}
		byID[kind.ID] = kind
		ids = append(ids, kind.ID)
	}
	for _, kind := range f.Kinds {
		if kind.Added {
			byID[kind.ID] = TidyKindRule{ID: kind.ID, Name: kind.Name, Color: *kind.Color, Words: append([]string{}, ownWords[kind.ID]...)}
			ids = append(ids, kind.ID)
		}
	}
	natural := naturalTidyOrder(standard.kindIDs(), ids)
	set := TidyRuleSet{Kinds: []TidyKindRule{}, Types: []TidyTypeRule{}}
	for _, id := range natural {
		set.Kinds = append(set.Kinds, byID[id])
	}

	types := make(map[string]tidyTypeOverride, len(f.Types))
	for _, rule := range f.Types {
		types[rule.ID] = rule
	}
	apply := func(rule TidyTypeRule, override tidyTypeOverride) TidyTypeRule {
		if override.Name != "" {
			rule.Name = override.Name
		}
		if override.NameStyle != "" {
			rule.NameStyle = override.NameStyle
		}
		rule.Order = natural
		if len(override.Order) > 0 {
			rule.Order = completeTidyOrder(override.Order, natural)
		}
		groups := []string{}
		for _, id := range natural {
			ticked := slices.Contains(rule.Groups, id) && !slices.Contains(override.GroupsOff, id)
			if tidyKindCanGroup(id) && (ticked || slices.Contains(override.GroupsOn, id)) {
				groups = append(groups, id)
			}
		}
		rule.Order, rule.Groups = slices.Clone(rule.Order), groups
		return rule
	}
	for _, rule := range standard.Types {
		if !types[rule.ID].Removed {
			set.Types = append(set.Types, apply(rule, types[rule.ID]))
		}
	}
	for _, rule := range f.Types {
		if rule.Added {
			set.Types = append(set.Types, apply(TidyTypeRule{ID: rule.ID, NameStyle: TidyNamesKeep}, rule))
		}
	}
	return set
}

// tidyRulesFileFrom keeps what differs from the standard. It is the only place
// that decides what the owner set.
func tidyRulesFileFrom(set, standard TidyRuleSet) tidyRulesFile {
	file := tidyRulesFile{SchemaVersion: TidyRulesSchemaVersion, Kinds: []tidyKindOverride{}, Types: []tidyTypeOverride{}}
	for _, kind := range standard.Kinds {
		own := set.kind(kind.ID)
		if own == nil {
			file.Kinds = append(file.Kinds, tidyKindOverride{ID: kind.ID, Removed: true})
			continue
		}
		override := tidyKindOverride{ID: kind.ID, WordsAdded: tidyWordsWithout(own.Words, kind.Words), WordsRemoved: tidyWordsWithout(kind.Words, own.Words)}
		if own.Name != kind.Name {
			override.Name = own.Name
		}
		if own.Color != kind.Color {
			color := own.Color
			override.Color = &color
		}
		if override.Name != "" || override.Color != nil || len(override.WordsAdded)+len(override.WordsRemoved) > 0 {
			file.Kinds = append(file.Kinds, override)
		}
	}
	for _, kind := range set.Kinds {
		if standard.kind(kind.ID) == nil {
			color := kind.Color
			file.Kinds = append(file.Kinds, tidyKindOverride{ID: kind.ID, Added: true, Name: kind.Name, Color: &color, WordsAdded: kind.Words})
		}
	}

	natural := naturalTidyOrder(standard.kindIDs(), set.kindIDs())
	compare := func(override *tidyTypeOverride, own, base TidyTypeRule) bool {
		if own.Name != base.Name {
			override.Name = own.Name
		}
		if own.NameStyle != base.NameStyle {
			override.NameStyle = own.NameStyle
		}
		if order := completeTidyOrder(own.Order, natural); !slices.Equal(order, natural) {
			override.Order = order
		}
		for _, id := range natural {
			own, base := slices.Contains(own.Groups, id), slices.Contains(base.Groups, id)
			if own && !base {
				override.GroupsOn = append(override.GroupsOn, id)
			} else if base && !own {
				override.GroupsOff = append(override.GroupsOff, id)
			}
		}
		return override.Name != "" || override.NameStyle != "" || len(override.Order)+len(override.GroupsOn)+len(override.GroupsOff) > 0
	}
	for _, rule := range standard.Types {
		override := tidyTypeOverride{ID: rule.ID}
		if own := set.typeRule(rule.ID); own == nil {
			file.Types = append(file.Types, tidyTypeOverride{ID: rule.ID, Removed: true})
		} else if compare(&override, *own, rule) {
			file.Types = append(file.Types, override)
		}
	}
	for _, rule := range set.Types {
		if standard.typeRule(rule.ID) == nil {
			override := tidyTypeOverride{ID: rule.ID, Added: true}
			compare(&override, rule, TidyTypeRule{NameStyle: TidyNamesKeep})
			file.Types = append(file.Types, override)
		}
	}
	return file
}

func containsTidyWord(words []string, word string) bool {
	return slices.ContainsFunc(words, func(other string) bool { return normalizeTidyWords(other) == normalizeTidyWords(word) })
}

func tidyWordsWithout(words, others []string) []string {
	var rest []string
	for _, word := range words {
		if !containsTidyWord(others, word) {
			rest = append(rest, word)
		}
	}
	return rest
}

// cleaned trims what a person typed, so that a space is never a rule.
func (s TidyRuleSet) cleaned() TidyRuleSet {
	clean := TidyRuleSet{Kinds: slices.Clone(s.Kinds), Types: slices.Clone(s.Types)}
	for index, kind := range clean.Kinds {
		clean.Kinds[index].Name = strings.TrimSpace(kind.Name)
		words := make([]string, len(kind.Words))
		for position, word := range kind.Words {
			words[position] = strings.TrimSpace(word)
		}
		clean.Kinds[index].Words = words
	}
	for index, rule := range clean.Types {
		clean.Types[index].Name = strings.TrimSpace(rule.Name)
	}
	return clean
}

// checkShape refuses what the page can never send. What a person can get wrong is
// in problem.
func (s TidyRuleSet) checkShape(standard TidyRuleSet) error {
	if len(s.Kinds) > maxTidyKinds || len(s.Types) > maxTidyTypes || tidyEncodedSize(s) > maxTidyRuleSetBytes {
		return errTidyRuleSet
	}
	seen := make(map[string]bool)
	for _, kind := range s.Kinds {
		if seen[kind.ID] || standard.kind(kind.ID) == nil && !tidyAddedKindID.MatchString(kind.ID) || !kind.Color.valid() || len(kind.Words) > maxTidyKindWords {
			return errTidyRuleSet
		}
		seen[kind.ID] = true
	}
	kinds := s.kindIDs()
	seen = make(map[string]bool)
	for _, rule := range s.Types {
		if seen[rule.ID] || standard.typeRule(rule.ID) == nil && !tidyAddedTypeID.MatchString(rule.ID) || !validTidyNameStyle(rule.NameStyle) ||
			!isTidyKindList(rule.Order, kinds) || !isTidyKindList(rule.Groups, kinds) ||
			slices.ContainsFunc(rule.Groups, func(id string) bool { return !tidyKindCanGroup(id) }) {
			return errTidyRuleSet
		}
		seen[rule.ID] = true
	}
	return nil
}

func isTidyKindList(ids, kinds []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] || !slices.Contains(kinds, id) {
			return false
		}
		seen[id] = true
	}
	return true
}

func validTidyNameStyle(style string) bool {
	return style == TidyNamesKeep || style == TidyNamesTitle || style == TidyNamesUpper
}

// problem says in words for the page why the rules cannot be saved, or "".
func (s TidyRuleSet) problem() string {
	names, words := make(map[string]bool), make(map[string]string)
	for _, kind := range s.Kinds {
		if problem := tidyNameProblem("kind", kind.Name, names); problem != "" {
			return problem
		}
		for _, word := range kind.Words {
			key := normalizeTidyWords(word)
			if key == "" || invalidTidyRuleText(word) {
				return fmt.Sprintf("“%s” under %s is not a word that Tidy can look for.", clipTidyRuleText(word), kind.Name)
			}
			if other, taken := words[key]; taken {
				return fmt.Sprintf("“%s” is under both %s and %s. A word belongs to one kind.", word, other, kind.Name)
			}
			words[key] = kind.Name
		}
	}
	names = make(map[string]bool)
	for _, rule := range s.Types {
		if problem := tidyNameProblem("type", rule.Name, names); problem != "" {
			return problem
		}
	}
	return ""
}

func tidyNameProblem(what, name string, taken map[string]bool) string {
	switch key := strings.ToLower(name); {
	case name == "":
		return "A " + what + " has no name. Give it one, or remove it."
	case invalidTidyRuleText(name):
		return fmt.Sprintf("The name “%s” is too long, or has a character that a name cannot have.", clipTidyRuleText(name))
	case taken[key]:
		return fmt.Sprintf("Two %ss are named “%s”.", what, name)
	default:
		taken[key] = true
		return ""
	}
}

func invalidTidyRuleText(value string) bool {
	return !utf8.ValidString(value) || value == "" || strings.TrimSpace(value) != value ||
		utf8.RuneCountInString(value) > maxTidyRuleNameRunes || strings.ContainsFunc(value, unicode.IsControl)
}

func clipTidyRuleText(value string) string {
	if runes := []rune(value); len(runes) > maxTidyRuleNameRunes {
		return string(runes[:maxTidyRuleNameRunes]) + "…"
	}
	return value
}

// validate holds a stored file to what tidyRulesFileFrom writes.
func (f tidyRulesFile) validate(standard TidyRuleSet) error {
	if f.SchemaVersion != TidyRulesSchemaVersion || len(f.Kinds) > maxTidyKinds+len(standard.Kinds) || len(f.Types) > maxTidyTypes+len(standard.Types) {
		return errTidyRuleSet
	}
	seen := make(map[string]bool)
	for _, kind := range f.Kinds {
		if seen[kind.ID] || !validTidyID(kind.ID) || kind.Added != tidyAddedKindID.MatchString(kind.ID) || kind.Added && kind.Removed ||
			kind.Added && (kind.Name == "" || kind.Color == nil) || kind.Name != "" && invalidTidyRuleText(kind.Name) ||
			!validOptionalTidyRGB(kind.Color) || len(kind.WordsAdded) > maxTidyKindWords ||
			slices.ContainsFunc(kind.WordsAdded, func(word string) bool { return invalidTidyRuleText(word) || normalizeTidyWords(word) == "" }) {
			return errTidyRuleSet
		}
		seen[kind.ID] = true
	}
	seen = make(map[string]bool)
	for _, rule := range f.Types {
		if seen[rule.ID] || !validTidyID(rule.ID) || rule.Added != tidyAddedTypeID.MatchString(rule.ID) || rule.Added && rule.Removed ||
			rule.Added && rule.Name == "" || rule.Name != "" && invalidTidyRuleText(rule.Name) ||
			rule.NameStyle != "" && !validTidyNameStyle(rule.NameStyle) {
			return errTidyRuleSet
		}
		seen[rule.ID] = true
	}
	return nil
}

// conventionsFor is what a survey follows: the kinds in the order of the type, its
// name style and the groups it ticks. With no type it is the natural order, names
// left alone and no group ticked.
func (s TidyRuleSet) conventionsFor(typeID string, standard TidyConventions) TidyConventions {
	conventions := standard
	conventions.Roles, conventions.NameStyle, conventions.TickedGroups = []TidyTrackRoleConvention{}, TidyNamesKeep, map[string]bool{}
	order := s.kindIDs()
	if rule := s.typeRule(typeID); rule != nil {
		order, conventions.NameStyle = completeTidyOrder(rule.Order, order), rule.NameStyle
		for _, id := range rule.Groups {
			conventions.TickedGroups[id] = true
		}
	}
	for _, id := range order {
		kind := s.kind(id)
		conventions.Roles = append(conventions.Roles, TidyTrackRoleConvention{Name: kind.ID, Label: kind.Name, Color: kind.Color, Keywords: kind.Words})
	}
	return conventions
}

// styleTidyName changes the case of a name. Title Case raises the first letter of
// each word and lowers nothing, so "DI" and "ReaSynth" stay as they are.
func styleTidyName(name, style string) string {
	styled := name
	switch style {
	case TidyNamesUpper:
		styled = strings.ToUpper(name)
	case TidyNamesTitle:
		previous := ' '
		styled = strings.Map(func(r rune) rune {
			first := !unicode.IsLetter(previous) && !unicode.IsDigit(previous) && !unicode.IsMark(previous) && previous != '\'' && previous != '’'
			previous = r
			if first {
				return unicode.ToUpper(r)
			}
			return r
		}, name)
	}
	if len(styled) > maxTidyNameBytes {
		return name
	}
	return styled
}
