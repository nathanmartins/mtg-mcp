package deckanalysis

import (
	"slices"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/brackets"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

func TestPips(t *testing.T) {
	t.Parallel()
	format := func(counts map[scryfall.Color]int) string {
		var out strings.Builder
		for _, color := range cardrules.WUBRG() {
			if counts[color] > 0 {
				out.WriteString(strings.Repeat(string(color), counts[color]))
			}
		}
		return out.String()
	}
	for cost, want := range map[string]string{
		"{2}{U}{U}":     "UU",
		"{X}{G}{G}{G}":  "GGG",
		"{W/U}{B/P}{C}": "",
		"{1}{B}{W}":     "WB",
	} {
		if got := format(pips(scryfall.Card{ManaCost: cost})); got != want {
			t.Errorf("pips(%s) = %s, want %s", cost, got, want)
		}
	}
	faces := scryfall.Card{ManaCost: "{R} // {G}", CardFaces: []scryfall.CardFace{{ManaCost: "{R}"}, {ManaCost: "{G}"}}}
	if got := format(pips(faces)); got != "R" {
		t.Errorf("a double-faced card counts its front face only, got %s", got)
	}
}

func TestLandColorsAndTapState(t *testing.T) {
	t.Parallel()
	identity := []scryfall.Color{scryfall.ColorBlue, scryfall.ColorBlack}
	tests := []struct {
		text     string
		produced []scryfall.Color
		colors   string
		state    tapState
	}{
		{"{T}: Add {U}.", []scryfall.Color{scryfall.ColorBlue}, "U", entersUntapped},
		{
			"This land enters tapped.", []scryfall.Color{scryfall.ColorBlue, scryfall.ColorBlack}, "UB",
			entersTappedAlways,
		},
		{"Islandwalk", nil, "", entersUntapped},
		{"Search your library for an Island or Swamp card, put it onto the battlefield.", nil, "UB", entersUntapped},
		{"Search your library for a basic land card, put it onto the battlefield tapped.", nil, "UB",
			entersTappedAlways},
		{"Search your library for a basic land card, put it onto the battlefield tapped. Then if you control four " +
			"or more lands, untap that land.", nil, "UB", entersTappedSometimes},
		{"{T}: Add {U}. {2}, {T}: Search your library for a basic land card, put it onto the battlefield tapped.",
			[]scryfall.Color{scryfall.ColorBlue}, "U", entersUntapped},
		{"This land enters tapped. When it enters, search your library for a basic land card.", nil, "UB",
			entersTappedAlways},
		{"As this land enters, you may pay 2 life. If you don't, it enters tapped.", nil, "", entersTappedSometimes},
		{"This land enters tapped unless you control an Island.", nil, "", entersTappedSometimes},
		{"Glacial Fortress enters the battlefield tapped unless you control a Plains or an Island.", nil, "",
			entersTappedSometimes},
	}
	for _, tt := range tests {
		card := scryfall.Card{OracleText: tt.text, ProducedMana: tt.produced}
		colors := landColors(card, identity)
		slices.Sort(colors)
		var letters strings.Builder
		for _, color := range []scryfall.Color{scryfall.ColorBlue, scryfall.ColorBlack} {
			if slices.Contains(colors, color) {
				letters.WriteString(string(color))
			}
		}
		if letters.String() != tt.colors || len(colors) != len(tt.colors) {
			t.Errorf("landColors(%q) = %v, want %s", tt.text, colors, tt.colors)
		}
		if got := landTapState(card); got != tt.state {
			t.Errorf("landTapState(%q) = %d, want %d", tt.text, got, tt.state)
		}
	}
}

func TestRoleTargets(t *testing.T) {
	t.Parallel()
	blue := []scryfall.Color{scryfall.ColorBlue}
	green := []scryfall.Color{scryfall.ColorGreen}
	var counterspells, wipes deckRole
	for _, role := range deckRoles() {
		switch role.name {
		case roleCounters:
			counterspells = role
		case roleWipes:
			wipes = role
		}
	}
	for _, tt := range []struct {
		role     deckRole
		bracket  int
		identity []scryfall.Color
		want     int
	}{
		{counterspells, 4, blue, 4},
		{counterspells, 4, green, 0}, // no target without blue
		{counterspells, 1, blue, 0},
		{wipes, 3, green, 3},
		{wipes, 5, green, 0},
	} {
		if got := tt.role.target(tt.bracket, tt.identity); got != tt.want {
			t.Errorf("%s target in bracket %d for %v = %d, want %d",
				tt.role.name, tt.bracket, tt.identity, got, tt.want)
		}
	}
	for bracket := brackets.Min; bracket <= brackets.Max; bracket++ {
		if low, high := landRange(bracket); low >= high || maxTappedLands(bracket) < 0 {
			t.Errorf("bracket %d: land range %d-%d, tapped lands %d", bracket, low, high, maxTappedLands(bracket))
		}
	}
}

// TestCardsWithALandFace checks that a modal double-faced card with a land back is neither hard to
// cast nor a cut candidate: it can always be played as a land.
func TestCardsWithALandFace(t *testing.T) {
	t.Parallel()
	tags, err := cardtags.Parse(strings.NewReader(analysisTagData()))
	if err != nil {
		t.Fatal(err)
	}
	const sorcery = "Sorcery"
	blue := []scryfall.Color{scryfall.ColorBlue}
	island := scryfall.Card{Name: testIsland, TypeLine: "Basic Land — Island", ProducedMana: blue}
	spell := func(name string, faces ...scryfall.CardFace) scryfall.Card {
		return scryfall.Card{Name: name, TypeLine: sorcery, ManaCost: "{U}{U}{U}", CMC: 3, CardFaces: faces}
	}
	modal := spell("Front // Back",
		scryfall.CardFace{Name: "Front", TypeLine: sorcery, ManaCost: "{U}{U}{U}"},
		scryfall.CardFace{Name: "Back", TypeLine: "Land"})
	modal.Layout = scryfall.LayoutModalDFC
	transforming := spell("Quest // Reward", modal.CardFaces...)
	transforming.Layout = scryfall.LayoutTransform
	analysis := &Analysis{
		identity: blue, target: 3, tags: tags, edhrecSet: true,
		cards: []deckCard{
			{card: island, copies: 10, land: true}, {card: modal, copies: 1}, {card: spell("Plain Spell"), copies: 1},
			{card: transforming, copies: 1},
		},
	}
	wastes := scryfall.Card{Name: "Wastes", TypeLine: "Basic Land", ProducedMana: []scryfall.Color{"C"}}
	analysis.cards = append(analysis.cards, deckCard{card: wastes, copies: 25, land: true},
		deckCard{card: scryfall.Card{Name: "Filler", CMC: 2}, copies: 61})
	stats := analysis.manaStats()
	if len(stats.hardCasts) != 2 || stats.hardCasts[0].name != "Plain Spell" ||
		stats.hardCasts[1].name != transforming.Name {
		t.Errorf("hard casts = %+v, want all but the modal card", stats.hardCasts)
	}
	for _, cut := range analysis.cutCandidates() {
		if strings.HasPrefix(cut, "Front") {
			t.Errorf("cut candidates include the modal card: %v", analysis.cutCandidates())
		}
	}
}

// TestSuggesterTwoCardCombos checks that a popular card is not suggested where it would complete a
// combo of two cards that the bracket rules out.
func TestSuggesterTwoCardCombos(t *testing.T) {
	t.Parallel()
	missing := func(name string, pieces int) spellbook.DeckCombo {
		return spellbook.DeckCombo{
			Uses: []spellbook.CardUse{{Quantity: pieces}}, Missing: name,
		}
	}
	var popular []popularCard
	for _, name := range []string{anReversal, anPiece} {
		popular = append(popular, popularCard{name: name, card: &scryfall.Card{
			Name: name, Legalities: scryfall.Legalities{Commander: scryfall.LegalityLegal},
		}})
	}
	for target, want := range map[int]int{3: 1, 4: 2} {
		analysis := &Analysis{popular: popular, target: target, combos: &spellbook.DeckCombos{
			MissingOne: []spellbook.DeckCombo{missing(anReversal, 2), missing(anPiece, 3)},
		}}
		picked := analysis.newSuggester().pick(len(popular), func(scryfall.Card) bool { return true })
		if len(picked) != want || picked[len(picked)-1].name != anPiece {
			t.Errorf("bracket %d: picked %v, want %d cards", target, picked, want)
		}
	}
}

// TestSuggesterFastMana checks that suggestions keep to the target's limits on Game Changers and on
// the permanent fast mana among them.
func TestSuggesterFastMana(t *testing.T) {
	t.Parallel()
	card := func(name string, gameChanger bool) scryfall.Card {
		return scryfall.Card{
			Name: name, GameChanger: &gameChanger,
			Legalities: scryfall.Legalities{Commander: scryfall.LegalityLegal},
		}
	}
	deck := []deckCard{{card: card("Mana Vault", true), copies: 1}, {card: card("Ancient Tomb", true), copies: 1}}
	var popular []popularCard
	for _, c := range []scryfall.Card{
		card("Mox Diamond", true), card("Chrome Mox", true), card(anRhystic, true), card(testSolRing, false),
	} {
		popular = append(popular, popularCard{name: c.Name, inclusion: 1, card: &c})
	}
	// A commander that is a Game Changer uses up a slot as well.
	withCommander := &Analysis{
		cards: deck, commanders: []scryfall.Card{card("Tergrid", true)}, popular: popular, target: 3,
	}
	for _, picked := range withCommander.newSuggester().pick(1, func(scryfall.Card) bool { return true }) {
		if picked.name != testSolRing {
			t.Errorf("picked %s beside a Game Changer commander, want %s", picked.name, testSolRing)
		}
	}
	for target, want := range map[int][]string{
		2: {testSolRing},
		3: {anRhystic, testSolRing},
		4: {"Mox Diamond", anRhystic, testSolRing},
		5: {"Mox Diamond", "Chrome Mox", anRhystic, testSolRing},
	} {
		analysis := &Analysis{cards: deck, popular: popular, target: target}
		var got []string
		for _, picked := range analysis.newSuggester().pick(len(popular), func(scryfall.Card) bool { return true }) {
			got = append(got, picked.name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("bracket %d: picked %q, want %q", target, got, want)
		}
	}
}
