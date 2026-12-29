package cardrules

import (
	"slices"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
)

const (
	typeLegendaryHuman = "Legendary Creature — Human"
	typeBackground     = "Legendary Enchantment — Background"
	typeDoctor         = "Legendary Creature — Time Lord Doctor"

	labelBackground = "Choose a Background"
	labelCompanion  = "Doctor's companion"

	textPartner    = "Partner (You can have two commanders if both have partner.)"
	textBackground = "Choose a Background (You can have a Background as a second commander.)"
	textCompanion  = "Doctor's companion (You can have two commanders if the other is the Doctor.)"
)

// pairCard builds a commander as Scryfall returns it. Scryfall lists the keyword "Partner" on every
// partner variant, so every card here carries it: the checks must not rely on keywords.
func pairCard(name, typeLine, oracle string) scryfall.Card {
	return scryfall.Card{Name: name, TypeLine: typeLine, OracleText: oracle, Keywords: []string{"Partner"}}
}

func partnerWith(name, other string) scryfall.Card {
	return pairCard(name, typeLegendaryHuman, "Flying\nPartner with "+other+
		" (When this creature enters, target player may put "+other+" into their hand from their library, then shuffle.)")
}

func variantText(text string) string {
	return "Partner—" + text + " (You can have two commanders if both have this ability.)"
}

func TestPairingAbility(t *testing.T) {
	t.Parallel()
	plain := pairCard("Tymna", typeLegendaryHuman, "Lifelink\n"+textPartner)
	plainBare := pairCard("Jeska", "Legendary Planeswalker — Jeska", "Jeska can be your commander.\nPartner")
	pir, toothy := partnerWith("Pir", "Toothy, Imaginary Friend"), partnerWith("Toothy, Imaginary Friend", "Pir")
	sam := partnerWith("Sam", "Frodo")
	oneSided := partnerWith("One-Sided", "Pir")
	forever := pairCard("Bjorna", typeLegendaryHuman, variantText("Friends forever"))
	foreverOld := pairCard("Cecily", typeLegendaryHuman, "Friends forever (You can have two commanders.)")
	survivor := pairCard("Ellie", typeLegendaryHuman, variantText("Survivors"))
	survivorToo := pairCard("Joel", typeLegendaryHuman, variantText("Survivors"))
	chooser := pairCard("Volo", typeLegendaryHuman, textBackground)
	chooserToo := pairCard("Alora", typeLegendaryHuman, textBackground)
	background := pairCard("Guild Artisan", typeBackground, "Commander creatures you own have flying.")
	backgroundToo := pairCard("Far Traveler", typeBackground, "")
	faceless := pairCard("Faceless One", "Legendary Enchantment Creature — Background", textBackground)
	doctor := pairCard("The Tenth Doctor", typeDoctor, "Allons-y!")
	doctorToo := pairCard("The War Doctor", typeDoctor, "")
	companion := pairCard("Rose", typeLegendaryHuman, textCompanion)
	companionCurly := pairCard("Ace", typeLegendaryHuman, strings.ReplaceAll(textCompanion, "'", "’"))
	amy := partnerWith("Amy Pond", "Rory Williams")
	amy.OracleText += "\n" + textCompanion
	rory := partnerWith("Rory Williams", "Amy Pond")
	none := pairCard("Atraxa", typeLegendaryHuman, "Flying")
	mentions := pairCard(
		"Mentions",
		typeLegendaryHuman,
		"Each creature you control gets +1/+1 if it has partner.\nWhenever you cast a spell with doctor's companion, draw a card.",
	)
	doubleFaced := scryfall.Card{Name: "Front // Back", CardFaces: []scryfall.CardFace{
		{Name: "Front", TypeLine: typeLegendaryHuman, OracleText: new("Partner with Other")},
		{Name: "Back", TypeLine: "Legendary Land"},
	}}

	tests := []struct {
		name          string
		first, second scryfall.Card
		want          string // the ability's label, or "" when the pair is illegal
	}{
		{"partner + partner", plain, plainBare, "Partner"},
		{"partner with each other", pir, toothy, "Partner with Toothy, Imaginary Friend"},
		{"partner with a double-faced card", doubleFaced, partnerWith("Other", "Front"), "Partner with Other"},
		{"friends forever", forever, pairCard("Elmar", typeLegendaryHuman, variantText("Friends forever")),
			"Partner—Friends forever"},
		{"friends forever, old wording", forever, foreverOld, "Partner—Friends forever"},
		{"survivors", survivor, survivorToo, "Partner—Survivors"},
		{"character select", pairCard("Leonardo", typeLegendaryHuman, variantText("Character select")),
			pairCard("April", typeLegendaryHuman, "Partner—Character select"), "Partner—Character select"},
		{"father & son", pairCard("Kratos", typeLegendaryHuman, variantText("Father & son")),
			pairCard("Atreus", typeLegendaryHuman, variantText("Father & son")), "Partner—Father & son"},
		{"choose a background", chooser, background, labelBackground},
		{"Faceless One as the Background", chooser, faceless, labelBackground},
		{"Faceless One choosing a Background", faceless, background, labelBackground},
		{"doctor's companion", companion, doctor, labelCompanion},
		{"doctor's companion, curly apostrophe", companionCurly, doctor, labelCompanion},
		{"two abilities, using partner with", amy, rory, "Partner with Rory Williams"},
		{"two abilities, using doctor's companion", amy, doctor, labelCompanion},

		{"partner + partner with", plain, pir, ""},
		{"partner with someone else", sam, pir, ""},
		{"partner with, named back by nobody", oneSided, pir, ""},
		{"partner + friends forever", plain, forever, ""},
		{"partner + doctor's companion", plain, companion, ""},
		{"different partner variants", forever, survivor, ""},
		{"partner + no ability", plain, none, ""},
		{"no ability at all", none, mentions, ""},
		{"partner + a card that mentions partner", plain, mentions, ""},
		{"doctor + a card that mentions doctor's companion", doctor, mentions, ""},
		{"two choosers", chooser, chooserToo, ""},
		{"two backgrounds", background, backgroundToo, ""},
		{"partner + background", plain, background, ""},
		{"chooser + nonlegendary background", chooser, pairCard("Fake", "Enchantment — Background", ""), ""},
		{"two companions", companion, companionCurly, ""},
		{"two doctors", doctor, doctorToo, ""},
		{"companion + doctor with another type", companion,
			pairCard("Hybrid", "Legendary Creature — Human Time Lord Doctor", ""), ""},
		{"companion + time lord who is no doctor", companion,
			pairCard("Missy", "Legendary Creature — Time Lord Rogue", ""), ""},
		{"companion + nonlegendary doctor", companion, pairCard("Clone", "Creature — Time Lord Doctor", ""), ""},
		{"the same card twice", plain, plain, ""},
		{"the same background chooser twice", faceless, faceless, ""},
	}
	for _, tt := range tests {
		// The order of the two cards never matters for legality, only for which side's
		// "Partner with" gets named.
		for _, order := range [][2]scryfall.Card{{tt.first, tt.second}, {tt.second, tt.first}} {
			ability, ok := PairingAbility(order[0], order[1])
			if ok != (tt.want != "") {
				t.Errorf("%s: PairingAbility(%s, %s) = %v, want %v",
					tt.name, order[0].Name, order[1].Name, ok, tt.want != "")
			}
			if ok && ability.kind != partnerWithName && ability.Label() != tt.want {
				t.Errorf("%s: ability = %q, want %q", tt.name, ability.Label(), tt.want)
			}
		}
		if ability, ok := PairingAbility(tt.first, tt.second); ok && ability.Label() != tt.want {
			t.Errorf("%s: ability = %q, want %q", tt.name, ability.Label(), tt.want)
		}
	}
}

func TestCombinedColorIdentity(t *testing.T) {
	t.Parallel()
	tests := []struct{ first, second, want []scryfall.Color }{
		{[]scryfall.Color{"B", "W"}, []scryfall.Color{"R", "U"}, []scryfall.Color{"W", "U", "B", "R"}},
		{[]scryfall.Color{"G"}, []scryfall.Color{"G", "U"}, []scryfall.Color{"U", "G"}},
		{nil, []scryfall.Color{"R"}, []scryfall.Color{"R"}},
		{nil, nil, nil},
	}
	for _, tt := range tests {
		got := CombinedColorIdentity(scryfall.Card{ColorIdentity: tt.first}, scryfall.Card{ColorIdentity: tt.second})
		if !slices.Equal(got, tt.want) {
			t.Errorf("CombinedColorIdentity(%v, %v) = %v, want %v", tt.first, tt.second, got, tt.want)
		}
	}
}
