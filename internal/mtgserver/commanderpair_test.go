package mtgserver

import (
	"fmt"
	"net/http"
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
			ability, ok := pairingAbility(order[0], order[1])
			if ok != (tt.want != "") {
				t.Errorf("%s: pairingAbility(%s, %s) = %v, want %v",
					tt.name, order[0].Name, order[1].Name, ok, tt.want != "")
			}
			if ok && ability.kind != partnerWithName && ability.label() != tt.want {
				t.Errorf("%s: ability = %q, want %q", tt.name, ability.label(), tt.want)
			}
		}
		if ability, ok := pairingAbility(tt.first, tt.second); ok && ability.label() != tt.want {
			t.Errorf("%s: ability = %q, want %q", tt.name, ability.label(), tt.want)
		}
	}
}

func TestExplainInvalidPair(t *testing.T) {
	t.Parallel()
	plain := pairCard("Tymna", typeLegendaryHuman, textPartner)
	background := pairCard("Guild Artisan", typeBackground, "")
	const mixed = "Different partner abilities do not combine"
	tests := []struct {
		name          string
		first, second scryfall.Card
		want          []string
		unwanted      string
	}{
		{"different abilities", plain, partnerWith("Pir", "Toothy"), []string{
			"Tymna and Pir cannot be commanders together",
			"Tymna has Partner (needs another card with plain Partner)",
			"Pir has Partner with Toothy (needs Toothy, which must name this card in return)", mixed,
		}, ""},
		{"no ability", plain, pairCard("Atraxa", typeLegendaryHuman, "Flying"),
			[]string{"Atraxa has no partner ability"}, mixed},
		{"background without a chooser", plain, background,
			[]string{"Guild Artisan is a Background (needs a commander with Choose a Background)"}, mixed},
		{"chooser and companion", pairCard("Volo", typeLegendaryHuman, textBackground),
			pairCard("Rose", typeLegendaryHuman, textCompanion), []string{
				"Volo has Choose a Background (needs a legendary Background enchantment)",
				"Rose has Doctor's companion (needs a legendary Time Lord Doctor creature", mixed,
			}, ""},
		{"doctor and survivor", pairCard("The War Doctor", typeDoctor, ""),
			pairCard("Ellie", typeLegendaryHuman, variantText("Survivors")), []string{
				"The War Doctor is a Time Lord Doctor (needs a commander with Doctor's companion)",
				"Ellie has Partner—Survivors (needs another card with Partner—Survivors)",
			}, mixed},
		{"same card", plain, plain, []string{"Tymna is named twice"}, mixed},
	}
	for _, tt := range tests {
		text := explainInvalidPair(tt.first, tt.second)
		for _, want := range tt.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: missing %q\n%s", tt.name, want, text)
			}
		}
		if tt.unwanted != "" && strings.Contains(text, tt.unwanted) {
			t.Errorf("%s: unwanted %q\n%s", tt.name, tt.unwanted, text)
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
		got := combinedColorIdentity(scryfall.Card{ColorIdentity: tt.first}, scryfall.Card{ColorIdentity: tt.second})
		if !slices.Equal(got, tt.want) {
			t.Errorf("combinedColorIdentity(%v, %v) = %v, want %v", tt.first, tt.second, got, tt.want)
		}
	}
}

func validatePair(t *testing.T, fixture *deckCheckFixture, decklist string) string {
	t.Helper()
	res, err := fixture.server(t).handleValidateDeck(t.Context(), toolRequest(map[string]any{
		paramCommander: fixture.commander.Name, paramPartner: fixture.partner.Name, argDecklist: decklist,
	}))
	if err != nil {
		t.Fatalf("handleValidateDeck() error = %v", err)
	}
	return resultText(t, res)
}

func TestHandleValidateDeckWithTwoCommanders(t *testing.T) {
	t.Parallel()
	card := func(name, typeLine, oracle, legality string, identity ...string) *scryfallCardJSON {
		return fixtureCard(name, typeLine, oracle, identity, legality)
	}
	tymna := card(testTymna, typeLegendaryHuman, textPartner, testLegal, "B", "W")
	kraum := card("Kraum, Ludevic's Opus", typeLegendaryHuman, textPartner, testLegal, "R", "U")
	bannedPartner := card("Banned Partner", typeLegendaryHuman, textPartner, testBanned, "R")
	volo := card("Volo", typeLegendaryHuman, textBackground, testLegal, "U")
	artisan := card("Guild Artisan", typeBackground, "", testLegal, "R")
	piper := card("The Prismatic Piper", typeLegendaryHuman, "If The Prismatic Piper is your commander, "+
		"choose a color before the game begins.\n"+textPartner, testLegal)
	sorcery := card("Odd Sorcery", "Legendary Sorcery", textPartner, testLegal, "W")
	const (
		errorTag = "ERROR"
		passes   = "The deck passes every check"
		sizeErr  = "should be 98 cards plus two commanders"
	)

	tests := []struct {
		name               string
		commander, partner *scryfallCardJSON
		mountains          int
		want, unwanted     []string
	}{
		{"legal pair", tymna, kraum, 98, []string{
			"**Commanders:** Tymna the Weaver and Kraum, Ludevic's Opus", "**Color Identity:** W, U, B, R\n",
			"**Commander Pair:** ✅ Partner", "98 cards ✅", passes,
		}, []string{errorTag}},
		{"legal pair, swapped", kraum, tymna, 98, []string{"**Color Identity:** W, U, B, R\n", passes}, nil},
		{"commanders listed too", tymna, kraum, 100,
			[]string{"100 cards including both commanders, should be 98", passes}, nil},
		{"one card too many", tymna, kraum, 99, []string{sizeErr, "**Result:** ❌"}, []string{passes}},
		{"one card short", tymna, kraum, 97, []string{sizeErr}, []string{passes}},
		{
			"second commander banned",
			tymna,
			bannedPartner,
			98,
			[]string{
				"Your commander Banned Partner is banned",
				"Found 1 problem",
			},
			[]string{"Tymna the Weaver is banned"},
		},
		{"first commander banned", bannedPartner, tymna, 98,
			[]string{"Your commander Banned Partner is banned"}, nil},
		{"background second", volo, artisan, 98, []string{"✅ " + labelBackground, passes}, []string{errorTag}},
		{"background first", artisan, volo, 98, []string{"✅ " + labelBackground, passes}, []string{errorTag}},
		{"background with a partner commander", tymna, artisan, 98,
			[]string{"cannot be commanders together", "Found 1 problem"}, []string{passes, "cannot be a commander:"}},
		{"ineligible second commander", tymna, sorcery, 98,
			[]string{"Odd Sorcery cannot be a commander: it must be a legendary creature"}, []string{passes}},
		{"color outside both identities", tymna, volo, 98, []string{"Mountain Friend (R)"}, nil},
		{"chosen color", piper, kraum, 98, []string{"The Prismatic Piper also adds one color", passes}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fixture := &deckCheckFixture{
				commander: tt.commander,
				partner:   tt.partner,
				cards: map[string]*scryfallCardJSON{
					"mountain":        fixtureCard(testMountain, "Basic Land — Mountain", "", nil, testLegal),
					"mountain friend": fixtureCard("Mountain Friend", "Creature — Elf", "", []string{"R"}, testLegal),
				},
			}
			text := validatePair(t, fixture, fmt.Sprintf("1 Mountain Friend\n%d Mountain", tt.mountains-1))
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("output missing %q\n%s", want, text)
				}
			}
			for _, unwanted := range tt.unwanted {
				if strings.Contains(text, unwanted) {
					t.Errorf("output wrongly contains %q\n%s", unwanted, text)
				}
			}
		})
	}
}

func TestHandleValidateDeckRejectsBadPartnerArgument(t *testing.T) {
	t.Parallel()
	s := (&deckCheckFixture{commander: atraxa()}).server(t)
	for _, value := range []any{"", 7.0} {
		res, _ := s.handleValidateDeck(t.Context(), toolRequest(map[string]any{
			paramCommander: testAtraxa, paramPartner: value, argDecklist: testDecklistSolRing,
		}))
		if !res.IsError || !strings.Contains(resultText(t, res), paramPartner) {
			t.Errorf("partner %v: expected an error naming the parameter, got %q", value, resultText(t, res))
		}
	}
}

func TestHandleValidateDeckReportsUnknownPartner(t *testing.T) {
	t.Parallel()
	s := newPartnerNotFoundServer(t)
	res, _ := s.handleValidateDeck(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, paramPartner: testUnknownCard, argDecklist: testDecklistSolRing,
	}))
	if !res.IsError || !strings.Contains(resultText(t, res), "Second commander card not found") {
		t.Errorf("expected a second-commander error, got %q", resultText(t, res))
	}
}

// newPartnerNotFoundServer knows Atraxa and no other card.
func newPartnerNotFoundServer(t *testing.T) *Server {
	t.Helper()
	return newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fuzzy") == testAtraxa {
			writeJSON(t, w, atraxa())
			return
		}
		scryfallError(w, http.StatusNotFound)
	})
}
