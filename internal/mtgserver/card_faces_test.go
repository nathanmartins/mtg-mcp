package mtgserver

import (
	"strings"
	"testing"

	scryfall "github.com/BlueMonday/go-scryfall"
)

func mdfcCard() scryfall.Card {
	return scryfall.Card{
		Name:     "Shatterskull Smashing // Shatterskull, the Hammer Pass",
		TypeLine: "Sorcery // Land",
		CardFaces: []scryfall.CardFace{
			{
				Name:     "Shatterskull Smashing",
				ManaCost: "{X}{R}{R}",
				TypeLine: "Sorcery",
				OracleText: new("Shatterskull Smashing deals X damage divided as you choose among up to two " +
					"target creatures and/or planeswalkers."),
			},
			{
				Name:     "Shatterskull, the Hammer Pass",
				TypeLine: testLand,
				OracleText: new("As Shatterskull, the Hammer Pass enters, you may pay 3 life. " +
					"If you don't, it enters tapped.\n{T}: Add {R}."),
			},
		},
	}
}

func TestWriteFacesCompactPrintsEveryFace(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	writeFacesCompact(&out, mdfcCard())
	got := out.String()

	for _, want := range []string{
		"Face: Shatterskull Smashing {X}{R}{R} (Sorcery)",
		"deals X damage divided",
		"Face: Shatterskull, the Hammer Pass  (Land)",
		"you may pay 3 life",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("compact output missing %q\n%s", want, got)
		}
	}
}

func TestWriteFacesDetailedPrintsEveryFace(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	writeFacesDetailed(&out, mdfcCard())
	got := out.String()

	for _, want := range []string{"**Faces:**", "### Shatterskull Smashing {X}{R}{R}", "**Type:** Land", "you may pay 3 life"} {
		if !strings.Contains(got, want) {
			t.Errorf("detailed output missing %q\n%s", want, got)
		}
	}
}

func TestWriteFacesSkipsSingleFacedCards(t *testing.T) {
	t.Parallel()

	card := scryfall.Card{Name: "Sol Ring", OracleText: "{T}: Add {C}{C}."}

	var out strings.Builder
	writeFacesCompact(&out, card)
	writeFacesDetailed(&out, card)

	if out.Len() != 0 {
		t.Errorf("expected no face output for a single-faced card, got %q", out.String())
	}
}
