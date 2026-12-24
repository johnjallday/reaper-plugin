package reaper

import (
	"slices"
	"strings"
)

// tidyStages are the stages that Ori can say a song is at, with the word as the
// Base shows it and the standard type that goes with it.
var tidyStages = map[string]struct{ label, standardType string }{
	"idea":      {"Idea", tidyTypeProduction},
	"writing":   {"Writing", tidyTypeProduction},
	"recording": {"Recording", tidyTypeProduction},
	"editing":   {"Editing", tidyTypeProduction},
	"mixing":    {"Mixing", tidyTypeMixing},
	"mastering": {"Mastering", tidyTypeMixing},
}

// TidyTypeSuggestion marks one of the types in the question. Nothing is chosen by
// it: the type is kept only when the owner presses it.
type TidyTypeSuggestion struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// suggestedType is the type that goes with the stage the owner gave the song in the
// Base: one with the stage's own name, or else the standard type for that stage,
// under whatever name it has now. There is none while a type is chosen, and none for
// a stage that is not known or whose standard type was removed.
func (r tidyRulesInForce) suggestedType(stage string) *TidyTypeSuggestion {
	at, known := tidyStages[stage]
	if !r.needsType || !known {
		return nil
	}
	var suggested *TidyTypeRule
	if named := slices.IndexFunc(r.Rules.Types, func(rule TidyTypeRule) bool { return strings.EqualFold(rule.Name, stage) }); named >= 0 {
		suggested = &r.Rules.Types[named]
	} else {
		suggested = r.Rules.typeRule(at.standardType)
	}
	if suggested == nil {
		return nil
	}
	return &TidyTypeSuggestion{
		ID:     suggested.ID,
		Reason: suggested.Name + " is suggested because this song's stage in the Base is " + at.label + ".",
	}
}
