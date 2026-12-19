package spellbook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestPushesTo(t *testing.T) {
	t.Parallel()
	two := ClassifiedCombo{Relevant: true, BorderlineRelevant: true, ArguablyTwoCard: true, DefinitelyTwoCard: true}
	atSpeed := func(combo ClassifiedCombo, speed int) ClassifiedCombo {
		combo.Speed = speed
		return combo
	}
	for name, tt := range map[string]struct {
		combo ClassifiedCombo
		want  BracketTag
	}{
		"fast two-card win":       {atSpeed(two, 5), TagRuthless},
		"extra turns":             {ClassifiedCombo{ExtraTurn: true}, TagRuthless},
		"mass land denial":        {ClassifiedCombo{MassLandDenial: true}, TagRuthless},
		"controls everyone":       {ClassifiedCombo{ControlAllOpponents: true}, TagRuthless},
		"lock":                    {ClassifiedCombo{Lock: true}, TagSpicy},
		"fast, arguably two-card": {ClassifiedCombo{Speed: 4, Relevant: true, ArguablyTwoCard: true}, TagSpicy},
		"fast strong two-card": {
			ClassifiedCombo{Speed: 4, BorderlineRelevant: true, DefinitelyTwoCard: true}, TagSpicy,
		},
		"medium two-card win": {atSpeed(two, 3), TagPowerful},
		"medium, arguable": {
			ClassifiedCombo{Speed: 3, BorderlineRelevant: true, ArguablyTwoCard: true}, TagOddball,
		},
		"slow two-card win":   {atSpeed(two, 2), TagCore},
		"too slow":            {atSpeed(two, 1), TagExhibition},
		"many cards, no flag": {ClassifiedCombo{Speed: 5, Relevant: true}, TagExhibition},
	} {
		if got := tt.combo.pushesTo(); got != tt.want {
			t.Errorf("%s: pushesTo() = %s, want %s", name, got, tt.want)
		}
	}
}

func TestFormatEstimate(t *testing.T) {
	t.Parallel()
	win := deckCombo("win", "UB", 5, testConsultation, testOracle)
	estimate := &Estimate{
		BracketTag: TagBanned,
		Cards: []ClassifiedCard{
			{Card: NamedRef{Name: testOracle}, Quantity: 1, GameChanger: true},
			{Card: NamedRef{Name: testConsultation}, Quantity: 1, GameChanger: true},
			{Card: NamedRef{Name: "Mana Crypt"}, Quantity: 1, Banned: true},
			{Card: NamedRef{Name: "Armageddon"}, Quantity: 1, MassLandDenial: true},
			{Card: NamedRef{Name: "Time Warp"}, Quantity: 1, ExtraTurn: true},
			{Card: NamedRef{Name: testIsland}, Quantity: 5},
		},
		Combos: []ClassifiedCombo{
			{Combo: deckCombo("harmless", "U", 99, testIsland), Speed: 1},
			{Combo: deckCombo("lock", "U", 50, "Winter Orb"), Speed: 3, Lock: true, SkipTurns: true},
			{
				Combo:              win,
				Speed:              4,
				Relevant:           true,
				BorderlineRelevant: true,
				ArguablyTwoCard:    true,
				DefinitelyTwoCard:  true,
			},
		},
	}
	deck := mustDeck(t, []string{testCommander, testPartner}, []string{testOracle})

	text := FormatEstimate(estimate, deck, []string{testUnknown}, 1)
	for _, want := range []string{
		"# Bracket estimate for the Thrasios, Triton Hero + Tymna the Weaver deck",
		"**Official brackets:** none", "own tag:** Banned", "**Cards rated:** 10", "- " + testUnknown,
		"Banned or not legal in Commander (1):** Mana Crypt",
		"Game Changers (2):** Demonic Consultation; Thassa's Oracle\n  - lowest bracket 3;",
		"Mass land denial (1):** Armageddon\n  - only bracket 5",
		"Extra turns (1):** Time Warp\n  - lowest bracket 1;",
		"matter (2 of 3 in the deck)", "1. **[Demonic Consultation + Thassa's Oracle](https://commanderspellbook.com/combo/",
		"Official: lowest bracket 4, two-card combo",
		"Spellbook: Ruthless (fast, two cards besides any commander, ends the game)",
		"combo/win/", "1 more not shown", "not an official rating",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
	if text = FormatEstimate(
		estimate,
		deck,
		nil,
		5,
	); !strings.Contains(
		text,
		"medium speed, locks opponents out, skips turns",
	) {
		t.Errorf("output does not explain the lock:\n%s", text)
	}
}

func TestFormatEstimateWithoutReasons(t *testing.T) {
	t.Parallel()
	deck := mustDeck(t, []string{testCommander}, []string{testIsland})
	text := FormatEstimate(&Estimate{BracketTag: TagExhibition}, deck, nil, 5)
	if !strings.Contains(text, "1 (Exhibition)") || !strings.Contains(text, "None of the cards") ||
		!strings.Contains(text, "None.\n") || strings.Contains(text, "Ignored") {
		t.Errorf("want no cards, no combos and no warning:\n%s", text)
	}
}

func TestOfficialLimits(t *testing.T) {
	t.Parallel()
	for count, want := range map[int]int{0: 1, 1: 3, 3: 3, 4: 4, 6: 4, 7: 5} {
		if got := gameChangerBracket(count); got != want {
			t.Errorf("gameChangerBracket(%d) = %d, want %d", count, got, want)
		}
	}
	for count, want := range map[int]int{0: 1, 1: 4, 3: 4, 4: 5} {
		if got := fastManaBracket(count); got != want {
			t.Errorf("fastManaBracket(%d) = %d, want %d", count, got, want)
		}
	}
	for count, want := range map[int]int{0: 1, 1: 1, 2: 4} {
		if got := extraTurnBracket(count); got != want {
			t.Errorf("extraTurnBracket(%d) = %d, want %d", count, got, want)
		}
	}
	for count, want := range map[int]int{0: 1, 1: 5} {
		if got := massLandDenialBracket(count); got != want {
			t.Errorf("massLandDenialBracket(%d) = %d, want %d", count, got, want)
		}
	}
}

func TestOfficialComboBracket(t *testing.T) {
	t.Parallel()
	pair := deckCombo("pair", "U", 1, testOracle, testConsultation)
	withSlot := deckCombo("slot", "U", 1, testOracle, testConsultation)
	withSlot.Requires = []TemplateUse{{Template: NamedRef{Name: "Mana sink"}, Quantity: 1}}
	for name, tt := range map[string]struct {
		combo ClassifiedCombo
		want  int
	}{
		"two cards":             {ClassifiedCombo{Combo: pair, BorderlineRelevant: true}, 4},
		"two cards, no payoff":  {ClassifiedCombo{Combo: pair}, 1},
		"commander plus two":    {ClassifiedCombo{Combo: withSlot, BorderlineRelevant: true, DefinitelyTwoCard: true}, 1},
		"several extra turns":   {ClassifiedCombo{Combo: withSlot, ExtraTurn: true}, 4},
		"land denial outweighs": {ClassifiedCombo{Combo: pair, BorderlineRelevant: true, MassLandDenial: true}, 5},
	} {
		if got, _ := tt.combo.officialBracket(); got != tt.want {
			t.Errorf("%s: officialBracket() = %d, want %d", name, got, tt.want)
		}
	}
}

func TestFormatEstimateOfficialBracket(t *testing.T) {
	t.Parallel()
	const (
		highPower = "checked here:** 4 (High-Power)"
		unlimited = "checked here:** 5 (Unlimited)"
	)
	deck := mustDeck(t, []string{testCommander}, []string{testIsland})
	gameChangers := func(count int, names ...string) []ClassifiedCard {
		cards := []ClassifiedCard{{Card: NamedRef{Name: testRhystic}, Quantity: count - len(names), GameChanger: true}}
		for _, name := range names {
			cards = append(cards, ClassifiedCard{Card: NamedRef{Name: name}, Quantity: 1, GameChanger: true})
		}
		return cards
	}
	for name, tt := range map[string]struct {
		cards []ClassifiedCard
		want  string
	}{
		"mass land denial alone": {
			[]ClassifiedCard{{Quantity: 1, MassLandDenial: true}}, unlimited,
		},
		"three Game Changers": {gameChangers(3), "checked here:** 3 (Clash)"},
		"extra turns already demand 4": {
			[]ClassifiedCard{{Quantity: 1, GameChanger: true}, {Quantity: 2, ExtraTurn: true}},
			highPower,
		},
		"four Game Changers":  {gameChangers(4), highPower},
		"seven Game Changers": {gameChangers(7), unlimited},
		"one fast mana": {
			gameChangers(2, "Mana Vault"),
			highPower,
		},
		"three fast mana": {
			gameChangers(3, "Mana Vault", "Ancient Tomb", "Mox Diamond"),
			highPower,
		},
		"four fast mana": {
			gameChangers(4, "Mana Vault", "Ancient Tomb", "Mox Diamond", "Chrome Mox"),
			unlimited,
		},
	} {
		text := FormatEstimate(&Estimate{BracketTag: TagRuthless, Cards: tt.cards}, deck, nil, 5)
		if !strings.Contains(text, tt.want) || strings.Contains(text, "Not checked") {
			t.Errorf("%s: want %q and no warning:\n%s", name, tt.want, text)
		}
	}
	text := FormatEstimate(&Estimate{Cards: gameChangers(4, "Mox Opal", "Mana Vault")}, deck, nil, 5)
	if want := "- **Permanent fast mana among the Game Changers (2):** Mana Vault; Mox Opal\n" +
		"  - lowest bracket 4; none in 1-3, up to 3 in bracket 4\n"; !strings.Contains(text, want) {
		t.Errorf("output does not list the fast mana, want %q:\n%s", want, text)
	}
}

func TestIsPermanentFastMana(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"Mana Vault": true, "  gaea’s cradle ": true, "LION'S EYE DIAMOND": true, "Serra's Sanctum": true,
		testSolRing: false, "Mana Crypt": false, "Mox": false,
	} {
		if got := IsPermanentFastMana(name); got != want {
			t.Errorf("IsPermanentFastMana(%q) = %v, want %v", name, got, want)
		}
	}
	if cards := PermanentFastMana(); len(cards) != 12 || !slices.IsSorted(cards) {
		t.Errorf("PermanentFastMana() = %q, want the 12 cards of the announcement, sorted", cards)
	}
	for bracket, want := range map[int]int{1: 0, 3: 0, 4: 3, 5: -1} {
		if got := MaxPermanentFastMana(bracket); got != want {
			t.Errorf("MaxPermanentFastMana(%d) = %d, want %d", bracket, got, want)
		}
	}
}

func TestExcess(t *testing.T) {
	t.Parallel()
	card := func(name string, set func(*ClassifiedCard)) ClassifiedCard {
		classified := ClassifiedCard{Card: NamedRef{Name: name}, Quantity: 1}
		set(&classified)
		return classified
	}
	gameChanger := func(c *ClassifiedCard) { c.GameChanger = true }
	pair := ClassifiedCombo{Combo: deckCombo("pair", "U", 1, testOracle, testConsultation), BorderlineRelevant: true}
	estimate := &Estimate{
		Cards: []ClassifiedCard{
			card("Mana Crypt", func(c *ClassifiedCard) { c.Banned = true }),
			card(testRhystic, gameChanger), card("Cyclonic Rift", gameChanger),
			card("Smothering Tithe", gameChanger), card("Demonic Tutor", gameChanger),
			card("Armageddon", func(c *ClassifiedCard) { c.MassLandDenial = true }),
			card("Time Warp", func(c *ClassifiedCard) { c.ExtraTurn = true }),
			card("Temporal Manipulation", func(c *ClassifiedCard) { c.ExtraTurn = true }),
		},
		Combos: []ClassifiedCombo{pair},
	}
	const banned, landDenial = "1 of 1: Mana Crypt", "1 of 1: Armageddon"
	describe := func(excess []Excess) []string {
		var parts []string
		for _, e := range excess {
			parts = append(parts, fmt.Sprintf("%d of %d: %s", e.Remove, len(e.Cards), strings.Join(e.Cards, ", ")))
		}
		return parts
	}
	tests := map[int][]string{
		2: {
			banned, "4 of 4: Cyclonic Rift, Demonic Tutor, Rhystic Study, Smothering Tithe",
			landDenial, "1 of 2: Temporal Manipulation, Time Warp",
			"1 of 2: " + testOracle + ", " + testConsultation,
		},
		3: {
			banned, "1 of 4: Cyclonic Rift, Demonic Tutor, Rhystic Study, Smothering Tithe",
			landDenial, "1 of 2: Temporal Manipulation, Time Warp",
			"1 of 2: " + testOracle + ", " + testConsultation,
		},
		4: {banned, landDenial},
		5: {banned},
	}
	for target, want := range tests {
		if got := describe(estimate.Excess(target)); !slices.Equal(got, want) {
			t.Errorf("Excess(%d) = %q\nwant %q", target, got, want)
		}
	}
	if got := estimate.LowestBracket(); got != 5 {
		t.Errorf("LowestBracket() = %d, want 5", got)
	}
	if got := (&Estimate{}).Excess(1); len(got) != 0 {
		t.Errorf("an empty deck exceeds nothing, got %v", got)
	}
}

func TestExcessFastMana(t *testing.T) {
	t.Parallel()
	var estimate Estimate
	for _, name := range []string{testRhystic, "Mana Vault", "Ancient Tomb", "Mox Diamond", "Chrome Mox"} {
		estimate.Cards = append(
			estimate.Cards,
			ClassifiedCard{Card: NamedRef{Name: name}, Quantity: 1, GameChanger: true},
		)
	}
	// Not a Game Changer, so no limit applies.
	estimate.Cards = append(estimate.Cards, ClassifiedCard{Card: NamedRef{Name: testSolRing}, Quantity: 1})
	const (
		fastMana     = "Ancient Tomb, Chrome Mox, Mana Vault, Mox Diamond"
		gameChangers = fastMana + ", Rhystic Study"
	)
	describe := func(excess []Excess) []string {
		var parts []string
		for _, e := range excess {
			parts = append(parts, fmt.Sprintf("%s: cut %d of %s", e.Reason, e.Remove, strings.Join(e.Cards, ", ")))
		}
		return parts
	}
	for target, want := range map[int][]string{
		2: {"5 Game Changers, bracket 2 allows 0: cut 5 of " + gameChangers},
		3: {
			"5 Game Changers, bracket 3 allows 3: cut 2 of " + gameChangers,
			"permanent fast mana, bracket 3 allows none of these Game Changers: cut 4 of " + fastMana,
		},
		4: {"4 permanent fast mana Game Changers, bracket 4 allows 3: cut 1 of " + fastMana},
		5: nil,
	} {
		if got := describe(estimate.Excess(target)); !slices.Equal(got, want) {
			t.Errorf("Excess(%d) = %q\nwant %q", target, got, want)
		}
	}
	if got := estimate.LowestBracket(); got != 5 {
		t.Errorf("LowestBracket() = %d, want 5", got)
	}
}

func TestPieces(t *testing.T) {
	t.Parallel()
	combo := deckCombo("x", "U", 1, testOracle, testConsultation)
	combo.Uses[0].Quantity = 2
	combo.Requires = []TemplateUse{{Template: NamedRef{Name: "Persist creature"}, Quantity: 1}}
	if got := combo.Pieces(); got != 4 {
		t.Errorf("Pieces() = %d, want 4", got)
	}
}
