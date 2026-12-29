package deckanalysis

import (
	"strings"
	"testing"
)

const (
	testSolRing = "Sol Ring"
	testIsland  = "Island"

	anCounterspell = "Counterspell"
	anPonder       = "Ponder"
	anRhystic      = "Rhystic Study"
	anRemora       = "Mystic Remora"
	anPongify      = "Pongify"
	anSignet       = "Arcane Signet"
	anReversal     = "Dramatic Reversal"
	anPiece        = "Third Piece"
)

func assertContainsAll(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("text missing %q\n%s", w, text)
		}
	}
}

// analysisTagData tags the fixture cards: draw below card advantage, and cantrips below it.
func analysisTagData() string {
	line := func(id, slug, parents string, cards ...string) string {
		var taggings []string
		for _, card := range cards {
			taggings = append(taggings, `{"oracle_id":"oracle-`+card+`"}`)
		}
		return `{"id":"` + id + `","slug":"` + slug + `","label":"` + slug + `","parent_ids":[` + parents +
			`],"aliases":[],"taggings":[` + strings.Join(taggings, ",") + "]}\n"
	}
	return line("1", "ramp", "", testSolRing, anSignet) +
		line("2", "card-advantage", "") +
		line("3", "draw", `"2"`, anRhystic, anRemora) +
		line("4", "cantrip", `"3"`, anPonder) +
		line("5", "counterspell", "", anCounterspell) +
		line("6", "spot-removal", "", anPongify)
}
