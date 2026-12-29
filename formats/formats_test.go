package formats

import (
	"strings"
	"testing"
)

const (
	testPauper          = "pauper"
	testPauperCommander = "paupercommander"
)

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
		"not on Spellbook": {testPauperCommander, OnSpellbook, "", []string{`"paupercommander"`, testPauper}},
		"on Moxfield":      {"standardbrawl", OnMoxfield, "Standard Brawl", nil},
		"Moxfield's name":  {"pauperEdh", OnMoxfield, "", []string{`"pauperEdh"`, testPauperCommander}},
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
		"Moxfield": {OnMoxfield, "standard, pioneer, modern, legacy, vintage, pauper, commander, paupercommander, " +
			"duel, predh, oathbreaker, tlr, brawl, standardbrawl, historic, timeless, alchemy, gladiator, " +
			"premodern, oldschool, penny, future"},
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

func TestFromDeckSites(t *testing.T) {
	t.Parallel()
	if got, ok := FromArchidekt(6); !ok || got.Name != testPauper {
		t.Errorf("Archidekt 6 = %+v, %v; want pauper", got, ok)
	}
	if got, ok := FromMoxfield("pauperEdh"); !ok || got.Name != testPauperCommander {
		t.Errorf("Moxfield pauperEdh = %+v, %v; want paupercommander", got, ok)
	}
	if got, ok := FromMoxfield("brawl"); !ok || got.Name != "standardbrawl" {
		t.Errorf("Moxfield brawl = %+v, %v; want standardbrawl", got, ok)
	}
	for _, unknown := range []string{"", "custom", "Pauper"} {
		if got, ok := FromMoxfield(unknown); ok {
			t.Errorf("Moxfield %q = %+v, want no format", unknown, got)
		}
	}
	if got, ok := FromArchidekt(7); ok { // Custom
		t.Errorf("Archidekt 7 = %+v, want no format", got)
	}
}

func TestMoxfieldNamesAreUnique(t *testing.T) {
	t.Parallel()
	names := make(map[string]string)
	for _, format := range All() {
		moxfield := format.MoxfieldName()
		if other, taken := names[moxfield]; taken {
			t.Errorf("%s and %s share Moxfield name %s", format.Name, other, moxfield)
		}
		names[moxfield] = format.Name
	}
}

// TestMoxfieldName pins Moxfield's names, as checked against its deck search, which answers HTTP 400 to
// any other. Brawl is swapped: Moxfield's "brawl" holds 60-card decks.
func TestMoxfieldName(t *testing.T) {
	t.Parallel()
	names := make([]string, 0, len(All()))
	for _, format := range All() {
		names = append(names, format.MoxfieldName())
	}
	want := "standard, pioneer, modern, legacy, vintage, pauper, commander, pauperEdh, duelCommander, predh, " +
		"oathbreaker, tinyLeaders, historicBrawl, brawl, historic, timeless, alchemy, gladiator, premodern, " +
		"oldSchool, pennyDreadful, futureStandard"
	if got := strings.Join(names, ", "); got != want {
		t.Errorf("Moxfield names %q, want %q", got, want)
	}
}

func TestHasSixtyCardDecks(t *testing.T) {
	t.Parallel()
	for _, format := range All() {
		want := !format.HasCommander && format.Name != Gladiator
		if got := HasSixtyCardDecks(format); got != want {
			t.Errorf("HasSixtyCardDecks(%s) = %t, want %t", format.Name, got, want)
		}
	}
}
