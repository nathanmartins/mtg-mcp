package cardrules

import (
	"testing"

	"github.com/BlueMonday/go-scryfall"
)

func TestAllowedCopies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		card scryfall.Card
		want int
	}{
		{"ordinary card", scryfall.Card{TypeLine: "Artifact"}, 1},
		{"basic land", scryfall.Card{TypeLine: "Basic Land — Forest"}, UnlimitedCopies},
		{"snow basic", scryfall.Card{TypeLine: "Basic Snow Land — Island"}, UnlimitedCopies},
		{"any number", scryfall.Card{OracleText: "A deck can have any number of cards named Relentless Rats."},
			UnlimitedCopies},
		{"up to seven", scryfall.Card{OracleText: "A deck can have up to seven cards named Seven Dwarves."}, 7},
		{"up to nine", scryfall.Card{OracleText: "A deck can have up to nine cards named Nazgûl."}, 9},
	}
	for _, tt := range tests {
		if got := AllowedCopies(tt.card, 1); got != tt.want {
			t.Errorf("%s: AllowedCopies() = %d, want %d", tt.name, got, tt.want)
		}
	}
}
