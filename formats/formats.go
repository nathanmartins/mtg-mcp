// Package formats defines the Magic formats the tools know, and what each data source calls them.
package formats

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// brawl is the name of Brawl on Scryfall and Commander Spellbook, and of Standard Brawl on Moxfield.
const brawl = "brawl"

// Gladiator is the name of Gladiator, a format of 100-card singleton decks without a commander.
const Gladiator = "gladiator"

// PauperCommander is the name of Pauper Commander, whose commander need not be legendary.
const PauperCommander = "paupercommander"

// errUnsupported reports a format that is unknown, or that the requested data source lacks.
var errUnsupported = errors.New("unsupported format")

// Format is one way to play Magic. The zero value is no format; see OrCommander.
type Format struct {
	// Name is the canonical name: Scryfall's, in lower case. Every format here exists on Scryfall.
	Name string
	// Label is the name shown to people.
	Label string
	// HasCommander reports whether decks are built around a card in the command zone.
	HasCommander bool
	// HasRestricted reports whether Scryfall lists restricted cards for the format. With a
	// commander such a card may not be the commander; otherwise a deck may hold one copy of it.
	HasRestricted bool
	// Archidekt is Archidekt's deckFormat id, or "" if it has none.
	Archidekt string
	// Spellbook is the name in Commander Spellbook's "legal:" search, or "" if it has none.
	Spellbook string
	// Moxfield is Moxfield's name for the format in its decks, if it differs from Name.
	Moxfield string
}

// All returns every known format, the most common ones first.
func All() []Format {
	return []Format{
		{Name: "standard", Label: "Standard", Archidekt: "1", Spellbook: "standard"},
		{Name: "pioneer", Label: "Pioneer", Archidekt: "15", Spellbook: "pioneer"},
		{Name: "modern", Label: "Modern", Archidekt: "2", Spellbook: "modern"},
		{Name: "legacy", Label: "Legacy", Archidekt: "4", Spellbook: "legacy"},
		{Name: "vintage", Label: "Vintage", HasRestricted: true, Archidekt: "5", Spellbook: "vintage"},
		{Name: "pauper", Label: "Pauper", Archidekt: "6", Spellbook: "pauper"},
		Commander(),
		// Commander Spellbook knows Pauper Commander legality but cannot search by it.
		{
			Name:         PauperCommander,
			Label:        "Pauper Commander",
			HasCommander: true,
			Archidekt:    "17",
			Moxfield:     "pauperEdh",
		},
		{
			Name: "duel", Label: "Duel Commander", HasCommander: true, HasRestricted: true, Archidekt: "12",
			Moxfield: "duelCommander",
		},
		{Name: "predh", Label: "PreDH", HasCommander: true, Archidekt: "23", Spellbook: "predh"},
		{Name: "oathbreaker", Label: "Oathbreaker", HasCommander: true, Archidekt: "14", Spellbook: "oathbreaker"},
		{
			Name: "tlr", Label: "Tiny Leaders", HasCommander: true, HasRestricted: true, Archidekt: "27",
			Moxfield: "tinyLeaders",
		},
		// Moxfield's "brawl" is Standard Brawl; Scryfall's is the format once called Historic Brawl.
		{
			Name:         brawl,
			Label:        "Brawl",
			HasCommander: true,
			Archidekt:    "20",
			Spellbook:    brawl,
			Moxfield:     "historicBrawl",
		},
		{Name: "standardbrawl", Label: "Standard Brawl", HasCommander: true, Archidekt: "13", Moxfield: brawl},
		{Name: "historic", Label: "Historic", Archidekt: "16"},
		{Name: "timeless", Label: "Timeless", HasRestricted: true, Archidekt: "24"},
		{Name: "alchemy", Label: "Alchemy", Archidekt: "18", Spellbook: "alchemy"},
		{Name: Gladiator, Label: "Gladiator", Archidekt: "21"},
		{Name: "premodern", Label: "Premodern", Archidekt: "22", Spellbook: "premodern"},
		{Name: "oldschool", Label: "Old School", HasRestricted: true, Moxfield: "oldSchool"},
		{Name: "penny", Label: "Penny Dreadful", Archidekt: "10", Moxfield: "pennyDreadful"},
		{Name: "future", Label: "Future Standard", Archidekt: "9", Moxfield: "futureStandard"},
	}
}

// Commander returns the Commander format, the default of every tool.
func Commander() Format {
	return Format{
		Name: "commander", Label: "Commander", HasCommander: true, Archidekt: "3", Spellbook: "commander",
	}
}

// OrCommander returns f, or Commander if f is the zero value.
func (f Format) OrCommander() Format {
	if f == (Format{}) {
		return Commander()
	}
	return f
}

// OnScryfall reports whether Scryfall knows the format.
func OnScryfall(f Format) bool { return f.Name != "" }

// HasSixtyCardDecks reports whether decks of the format follow the rules of constructed decks: at
// least 60 cards and up to four copies of a card. These are the formats without a commander, except
// Gladiator; formats with a commander have their own deck rules.
func HasSixtyCardDecks(f Format) bool { return OnScryfall(f) && !f.HasCommander && f.Name != Gladiator }

// OnArchidekt reports whether Archidekt can search decks of the format.
func OnArchidekt(f Format) bool { return f.Archidekt != "" }

// OnSpellbook reports whether Commander Spellbook can search combos legal in the format.
func OnSpellbook(f Format) bool { return f.Spellbook != "" }

// OnMoxfield reports whether Moxfield can search decks of the format.
func OnMoxfield(f Format) bool { return f.MoxfieldName() != "" }

// MoxfieldName returns Moxfield's name for the format in its deck search and decks.
func (f Format) MoxfieldName() string { return cmp.Or(f.Moxfield, f.Name) }

// FromArchidekt returns the format with Archidekt's deckFormat id, if it is one of All.
func FromArchidekt(id int) (Format, bool) {
	return lookup(func(f Format) bool { return f.Archidekt != "" && f.Archidekt == strconv.Itoa(id) })
}

// FromMoxfield returns the format Moxfield calls name in its decks, if it is one of All.
func FromMoxfield(name string) (Format, bool) {
	return lookup(func(f Format) bool { return f.MoxfieldName() == name })
}

func lookup(match func(Format) bool) (Format, bool) {
	for _, format := range All() {
		if match(format) {
			return format, true
		}
	}
	return Format{}, false
}

// Find returns the format called name, ignoring case, if the data source described by supported
// has it. The error of any other name lists the accepted ones.
func Find(name string, supported func(Format) bool) (Format, error) {
	for _, format := range All() {
		if supported(format) && strings.EqualFold(format.Name, strings.TrimSpace(name)) {
			return format, nil
		}
	}
	return Format{}, fmt.Errorf("%w %q (accepted: %s)", errUnsupported, name, Names(supported))
}

// Names lists the names of the supported formats for error messages and tool docs.
func Names(supported func(Format) bool) string {
	var names []string
	for _, format := range All() {
		if supported(format) {
			names = append(names, format.Name)
		}
	}
	return strings.Join(names, ", ")
}
