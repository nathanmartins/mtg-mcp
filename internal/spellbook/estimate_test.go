package spellbook

import (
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
		"**Estimate:** Banned (not legal in any bracket)", "**Cards rated:** 10", "- " + testUnknown,
		"Banned or not legal in Commander (1; no bracket allows them):** Mana Crypt",
		"Game Changers (2; 1 to 3 mean bracket 3+, more mean 4+):** Demonic Consultation; Thassa's Oracle",
		"Mass land denial (1; any means bracket 4+):** Armageddon",
		"Extra turns (1; one means bracket 2+, more mean 4+):** Time Warp",
		"raise the bracket (2 of 3 in the deck)",
		"1. **Demonic Consultation + Thassa's Oracle** → Ruthless (bracket 4+)",
		"Why: fast, two cards, ends the game", "combo/win/", "1 more not shown", "not an official rating",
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
	if strings.Count(text, "None.") != 2 || strings.Contains(text, "Ignored") {
		t.Errorf("want no cards, no combos and no warning:\n%s", text)
	}
}
