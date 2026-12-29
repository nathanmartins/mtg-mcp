package cardrules

import (
	"testing"

	"github.com/BlueMonday/go-scryfall"
)

func TestCommanderEligible(t *testing.T) {
	t.Parallel()
	power := "4"
	tests := []struct {
		name string
		card scryfall.Card
		want bool
	}{
		{"legendary creature", scryfall.Card{TypeLine: "Legendary Creature — Elf"}, true},
		{"legendary vehicle", scryfall.Card{TypeLine: "Legendary Artifact — Vehicle"}, true},
		{"spacecraft with power", scryfall.Card{TypeLine: "Legendary Artifact — Spacecraft", Power: &power}, true},
		{"spacecraft without power", scryfall.Card{TypeLine: "Legendary Artifact — Spacecraft"}, false},
		{"legendary sorcery", scryfall.Card{TypeLine: "Legendary Sorcery"}, false},
		{"legendary land", scryfall.Card{TypeLine: "Legendary Land"}, false},
		{"nonlegendary creature", scryfall.Card{TypeLine: "Creature — Elf"}, false},
		{"planeswalker that says so", scryfall.Card{
			TypeLine: "Legendary Planeswalker — Teferi", OracleText: "Teferi can be your commander.",
		}, true},
		{
			"double-faced, judged by front face",
			scryfall.Card{
				TypeLine: "Legendary Creature — Human // Legendary Planeswalker — Nissa",
				CardFaces: []scryfall.CardFace{
					{TypeLine: "Legendary Creature — Elf"},
					{TypeLine: "Legendary Planeswalker"},
				},
			},
			true,
		},
	}
	for _, tt := range tests {
		if got := CommanderEligible(tt.card); got != tt.want {
			t.Errorf("%s: CommanderEligible() = %v, want %v", tt.name, got, tt.want)
		}
	}
}
