package formats

import (
	"strings"
	"testing"
)

const testPauper = "pauper"

func TestFind(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		name      string
		supported func(Format) bool
		want      string
		wantErr   []string
	}{
		"canonical":        {testPauper, OnScryfall, "Pauper", nil},
		"case and spaces":  {" PauperCommander ", OnArchidekt, "Pauper Commander", nil},
		"unknown":          {"pdh", OnScryfall, "", []string{`"pdh"`, "commander", testPauper, "oldschool"}},
		"empty":            {"", OnScryfall, "", []string{"unsupported format"}},
		"not on Archidekt": {"oldschool", OnArchidekt, "", []string{`"oldschool"`, "paupercommander"}},
		"not on Spellbook": {"paupercommander", OnSpellbook, "", []string{`"paupercommander"`, testPauper}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			format, err := Find(tt.name, tt.supported)
			if format.Label != tt.want || (err != nil) != (tt.wantErr != nil) {
				t.Fatalf("Find() = %+v, error %v", format, err)
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q lacks %q", err, want)
				}
			}
		})
	}
}

// TestNames pins the formats each source supports, as checked against the live sources.
func TestNames(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		supported func(Format) bool
		want      string
	}{
		"Scryfall": {OnScryfall, "standard, pioneer, modern, legacy, vintage, pauper, commander, paupercommander, " +
			"duel, predh, oathbreaker, tlr, brawl, standardbrawl, historic, timeless, alchemy, gladiator, " +
			"premodern, oldschool, penny, future"},
		"Archidekt": {OnArchidekt, "standard, pioneer, modern, legacy, vintage, pauper, commander, paupercommander, " +
			"duel, predh, oathbreaker, tlr, brawl, standardbrawl, historic, timeless, alchemy, gladiator, " +
			"premodern, penny, future"},
		"Spellbook": {OnSpellbook, "standard, pioneer, modern, legacy, vintage, pauper, commander, predh, " +
			"oathbreaker, brawl, alchemy, premodern"},
	} {
		if got := Names(tt.supported); got != tt.want {
			t.Errorf("%s supports %q, want %q", name, got, tt.want)
		}
	}
}

func TestArchidektIDsAreUnique(t *testing.T) {
	t.Parallel()
	names := make(map[string]string)
	for _, format := range All() {
		if other, taken := names[format.Archidekt]; taken && format.Archidekt != "" {
			t.Errorf("%s and %s share Archidekt id %s", format.Name, other, format.Archidekt)
		}
		names[format.Archidekt] = format.Name
	}
}

func TestOrCommander(t *testing.T) {
	t.Parallel()
	if got := (Format{}).OrCommander(); got != Commander() {
		t.Errorf("zero value became %+v", got)
	}
	pauper, err := Find(testPauper, OnScryfall)
	if err != nil || pauper.OrCommander() != pauper {
		t.Errorf("Pauper became %+v (error %v)", pauper.OrCommander(), err)
	}
}
