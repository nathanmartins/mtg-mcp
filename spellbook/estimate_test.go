package spellbook

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const (
	ruleContextual = "contextual_two_card_combo"
	ruleTwoCards   = "two_card_combo"
	testNewRule    = "brand_new_rule"
	testCrypt      = "Mana Crypt"
	pairID         = "1-2"
	winID          = "3-4"
)

// reasoned builds an estimate with the verdicts that follow from its reasons, as the API sends them.
func reasoned(reasons ...BracketReason) *Estimate {
	estimate := &Estimate{Reasons: reasons}
	for bracket := bracketExhibition; bracket <= bracketUnlimited; bracket++ {
		estimate.Verdicts = append(estimate.Verdicts, BracketVerdict{bracket, estimate.verdict(bracket, everyReason)})
	}
	return estimate
}

// upTo lists the brackets from 1 to bracket.
func upTo(bracket int) []int { return []int{1, 2, 3, 4, 5}[:bracket] }

func cardReason(rule string, notAllowed []int, cards ...string) BracketReason {
	return BracketReason{Rule: rule, NotAllowed: notAllowed, Cards: cards}
}

func comboReason(rule string, notAllowed []int, ids ...string) BracketReason {
	return BracketReason{Rule: rule, NotAllowed: notAllowed, Variants: ids}
}

// judged is a reason that leaves brackets 1 to 3 to a judgement call.
func judged(ids ...string) BracketReason {
	return BracketReason{Rule: ruleContextual, JudgementCall: upTo(3), Variants: ids}
}

func estimateFrom(t *testing.T, body string) (*Estimate, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return (&Client{BaseURL: server.URL}).EstimateBracket(t.Context(), Deck{})
}

// TestEstimateBracketRejectsOtherFormats guards against the change of December 30, 2026: the new
// response decoded without an error and made every deck a bracket 1 deck.
func TestEstimateBracketRejectsOtherFormats(t *testing.T) {
	t.Parallel()
	const allowed = `{"bracket":2,"verdict":"allowed"},{"bracket":3,"verdict":"allowed"},` +
		`{"bracket":4,"verdict":"allowed"},{"bracket":5,"verdict":"allowed"}`
	for name, body := range map[string]string{
		"old response":    `{"bracketTag":"R","cards":[],"combos":[]}`,
		"missing bracket": `{"bracket":2,"verdicts":[` + allowed + `],"reasons":[]}`,
		"bracket twice":   `{"bracket":1,"verdicts":[{"bracket":2,"verdict":"allowed"},` + allowed + `],"reasons":[]}`,
		"unknown verdict": `{"bracket":1,"verdicts":[{"bracket":1,"verdict":"maybe"},` + allowed + `],"reasons":[]}`,
		"renamed reasons": `{"bracket":2,"verdicts":[{"bracket":1,"verdict":"not_allowed"},` + allowed +
			`],"causes":[{"rule":"x","notAllowed":[1]}]}`,
	} {
		if _, err := estimateFrom(t, body); !errors.Is(err, ErrUnexpectedFormat) {
			t.Errorf("%s: error = %v, want ErrUnexpectedFormat", name, err)
		}
	}
	estimate, err := estimateFrom(t,
		`{"bracket":1,"verdicts":[{"bracket":1,"verdict":"allowed"},`+allowed+`],"reasons":[]}`)
	if err != nil {
		t.Fatalf("a deck without reasons: error = %v", err)
	}
	if got := estimate.LowestBracket(); got != 1 {
		t.Errorf("a deck without reasons: LowestBracket() = %d, want 1", got)
	}
}

// TestEstimateBracketDecodesALiveResponse decodes a response recorded on December 31, 2026, so that the
// field names are checked against the API and not only against our own encoding.
func TestEstimateBracketDecodesALiveResponse(t *testing.T) {
	t.Parallel()
	estimate, err := estimateFrom(t, `{"bracket":5,"verdicts":[{"bracket":1,"verdict":"not_allowed"},
		{"bracket":2,"verdict":"not_allowed"},{"bracket":3,"verdict":"not_allowed"},
		{"bracket":4,"verdict":"not_allowed"},{"bracket":5,"verdict":"allowed"}],"reasons":[
		{"rule":"contextual_two_card_combo","notAllowed":[],"judgementCall":[1,2,3],"cards":[],
			"variants":["4821-5261","690-3966"]},
		{"rule":"game_changers","notAllowed":[1,2],"judgementCall":[],
			"cards":["Thassa's Oracle","Demonic Consultation"],"variants":[]},
		{"rule":"mass_land_denial","notAllowed":[1,2,3,4],"judgementCall":[],"cards":["Armageddon"],"variants":[]},
		{"rule":"two_card_combo","notAllowed":[1,2,3],"judgementCall":[],"cards":[],"variants":["742-1295"]},
		{"rule":"win_from_hand","notAllowed":[1,2,3],"judgementCall":[],"cards":[],"variants":["742-1295"]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if estimate.Bracket != 5 || estimate.LowestBracket() != 5 {
		t.Errorf("Bracket = %d, LowestBracket() = %d, want 5", estimate.Bracket, estimate.LowestBracket())
	}
	if got := len(estimate.JudgementCalls(3, DeckDetails{})); got != 2 {
		t.Errorf("%d judgement calls in bracket 3, want 2", got)
	}
	if got, want := estimate.ComboIDs(1), []string{testComboID}; !slices.Equal(got, want) {
		t.Errorf("ComboIDs(1) = %q, want %q", got, want)
	}
	excess := estimate.Excess(4, DeckDetails{})
	if len(excess) != 1 || !slices.Equal(excess[0].Cards, []string{"Armageddon"}) {
		t.Errorf("Excess(4) = %+v, want only Armageddon", excess)
	}
}

func TestLowestBracket(t *testing.T) {
	t.Parallel()
	lock := BracketReason{Rule: "lock", NotAllowed: upTo(2), JudgementCall: []int{3}, Variants: []string{winID}}
	for name, tt := range map[string]struct {
		estimate *Estimate
		want     int
	}{
		"nothing":           {reasoned(), 1},
		"judgement call":    {reasoned(judged(pairID)), 1},
		"lock":              {reasoned(judged(pairID), lock), 3},
		"land denial":       {reasoned(cardReason("mass_land_denial", upTo(4), "Armageddon")), 5},
		"banned is ignored": {reasoned(cardReason(ruleBannedCards, upTo(5), testCrypt), lock), 3},
		"unknown rule":      {reasoned(cardReason(testNewRule, upTo(1), testOracle)), 2},
		"no bracket":        {reasoned(cardReason(testNewRule, upTo(5), testOracle)), 0},
	} {
		if got := tt.estimate.LowestBracket(); got != tt.want {
			t.Errorf("%s: LowestBracket() = %d, want %d", name, got, tt.want)
		}
	}
}

func TestIsPermanentFastMana(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"Mana Vault": true, "  gaea’s cradle ": true, "LION'S EYE DIAMOND": true, "Serra's Sanctum": true,
		testSolRing: false, testCrypt: false, "Mox": false,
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
	four := []string{"A", "B", "C", "D"}
	seven := []string{"A", "B", "C", "D", "E", "F", "G"}
	combo := deckCombo(pairID, "U", 1, testOracle, testConsultation)
	for name, tt := range map[string]struct {
		estimate *Estimate
		details  DeckDetails
		target   int
		want     []string
	}{
		"nothing": {estimate: reasoned(), target: 1},
		"four Game Changers at 3": {
			estimate: reasoned(cardReason(ruleManyGameChangers, upTo(3), four...)), target: 3,
			want: []string{"4 Game Changers, bracket 3 allows 3: 1 of A, B, C, D"},
		},
		"four Game Changers at 4": {
			estimate: reasoned(cardReason(ruleManyGameChangers, upTo(3), four...)), target: 4,
		},
		"three Game Changers at 3": {
			estimate: reasoned(cardReason(ruleGameChangers, upTo(2), four[:3]...)), target: 3,
		},
		"three Game Changers at 2": {
			estimate: reasoned(cardReason(ruleGameChangers, upTo(2), four[:3]...)), target: 2,
			want: []string{"3 Game Changers, bracket 2 allows 0: 3 of A, B, C"},
		},
		"six Game Changers at 4": {
			estimate: reasoned(cardReason(ruleManyGameChangers, upTo(3), seven[:6]...)), target: 4,
		},
		"six Game Changers at 3": {
			estimate: reasoned(cardReason(ruleManyGameChangers, upTo(3), seven[:6]...)), target: 3,
			want: []string{"6 Game Changers, bracket 3 allows 3: 3 of A, B, C, D, E, F"},
		},
		"three fast mana at 4": {
			estimate: reasoned(cardReason(ruleFastMana, upTo(3), four[:3]...)), target: 4,
		},
		// The API counts copies but names a card once, so at least one must go.
		"two copies of an extra-turn card": {
			estimate: reasoned(cardReason(ruleExtraTurnCards, upTo(3), "A")), target: 3,
			want: []string{"1 extra-turn cards, bracket 3 allows 1: 1 of A"},
		},
		"seven Game Changers at 4": {
			estimate: reasoned(cardReason(ruleTooManyGameChangers, upTo(4), seven...)), target: 4,
			want: []string{"7 Game Changers, bracket 4 allows 6: 1 of A, B, C, D, E, F, G"},
		},
		"fast mana at 3": {
			estimate: reasoned(cardReason(ruleFastMana, upTo(3), "A")), target: 3,
			want: []string{"1 permanent fast mana Game Changers, bracket 3 allows 0: 1 of A"},
		},
		"four fast mana at 4": {
			estimate: reasoned(cardReason(ruleTooMuchFastMana, upTo(4), four...)), target: 4,
			want: []string{"4 permanent fast mana Game Changers, bracket 4 allows 3: 1 of A, B, C, D"},
		},
		// The API names only the fast mana here, but bracket 2 does not allow Rhystic Study either.
		"another Game Changer at 2": {
			estimate: reasoned(cardReason(ruleFastMana, upTo(3), "A")), target: 2,
			details: DeckDetails{GameChangers: []string{"A", testRhystic}},
			want:    []string{"2 Game Changers, bracket 2 allows 0: 2 of A, Rhystic Study"},
		},
		"fast mana counted once at 2": {
			estimate: reasoned(cardReason(ruleFastMana, upTo(3), "A"), cardReason(ruleManyGameChangers, upTo(3), four...)),
			details:  DeckDetails{GameChangers: four}, target: 2,
			want: []string{"4 Game Changers, bracket 2 allows 0: 4 of A, B, C, D"},
		},
		"extra turns": {
			estimate: reasoned(cardReason(ruleExtraTurnCards, upTo(3), "A", "B")), target: 3,
			want: []string{"2 extra-turn cards, bracket 3 allows 1: 1 of A, B"},
		},
		"banned at 5": {
			estimate: reasoned(cardReason(ruleBannedCards, upTo(5), "A")), target: 5,
			want: []string{"not legal in Commander: 1 of A"},
		},
		"one combo, two rules": {
			estimate: reasoned(comboReason(ruleTwoCards, upTo(3), pairID), comboReason("win_from_hand", upTo(3), pairID)),
			details:  DeckDetails{Combos: []Variant{combo}}, target: 3,
			want: []string{
				"two-card combo, win from hand: " + combo.LinkedName() + ": 1 of " + testOracle + ", " + testConsultation,
			},
		},
		"combo without its name": {
			estimate: reasoned(comboReason(ruleTwoCards, upTo(3), pairID)), target: 3,
			want: []string{"two-card combo: [combo 1-2](https://commanderspellbook.com/combo/1-2/): 1 of "},
		},
		"a judgement call is no excess": {estimate: reasoned(judged(pairID)), target: 1},
		"a card and a combo under one rule": {
			estimate: reasoned(BracketReason{
				Rule: "mass_land_denial", NotAllowed: upTo(4), Cards: []string{"A"}, Variants: []string{pairID},
			}), target: 4,
			want: []string{
				"mass land denial: 1 of A",
				"mass land denial: [combo 1-2](https://commanderspellbook.com/combo/1-2/): 1 of ",
			},
		},
		"a rule without cards or combos": {
			estimate: reasoned(cardReason(testNewRule, upTo(2))), target: 2, want: []string{"brand new rule: 0 of "},
		},
	} {
		var got []string
		for _, excess := range tt.estimate.Excess(tt.target, tt.details) {
			got = append(
				got,
				fmt.Sprintf("%s: %d of %s", excess.Reason, excess.Remove, strings.Join(excess.Cards, ", ")),
			)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: Excess(%d) = %q\nwant %q", name, tt.target, got, tt.want)
		}
	}
}

func TestFormatEstimate(t *testing.T) {
	t.Parallel()
	const official = "**Lowest official bracket:** "
	deck := mustDeck(t, []string{testCommander, testPartner}, []string{testOracle})
	win := comboReason(ruleTwoCards, upTo(3), winID, "5-6")
	details := DeckDetails{
		Combos: []Variant{
			deckCombo(pairID, "B", 9, "Exquisite Blood", "Sanguine Bond"), deckCombo(winID, "UB", 5, testOracle),
		},
		GameChangers: []string{testOracle},
	}
	for name, tt := range map[string]struct {
		estimate *Estimate
		limit    int
		want     []string
		notWant  []string
	}{
		"judgement call": {estimate: reasoned(judged(pairID)), limit: 5, want: []string{
			"# Bracket estimate for the Thrasios, Triton Hero + Tymna the Weaver deck",
			official + "1 (Exhibition), if your table agrees on 1 judgement call\n",
			"**Without judgement calls:** 4 (High-Power)\n", "**Cards sent:** 3", "- " + testUnknown,
			"## Judgement calls in bracket 1\n\n- contextual two-card combo: [Exquisite Blood + Sanguine Bond](",
			"**Game Changers (1):** " + testOracle, "judgement call in brackets 1, 2, 3", "not an official rating",
		}},
		"judgement calls beyond the limit": {estimate: reasoned(judged(pairID, winID, "5-6")), limit: 1, want: []string{
			"agrees on 3 judgement calls\n", "2 more not shown",
		}},
		"ruled out": {estimate: reasoned(judged(pairID), win), limit: 2, want: []string{
			official + "4 (High-Power)\n", "## Combos behind the estimate (3)",
			"1. **[" + testOracle + "](https://commanderspellbook.com/combo/3-4/)**\n" +
				"   - two-card combo: not in brackets 1, 2, 3\n   - Result: Win the game\n2. **[combo 5-6](",
			"1 more not shown",
		}, notWant: []string{"Without judgement calls", "## Judgement calls"}},
		"banned": {estimate: reasoned(cardReason(ruleBannedCards, upTo(5), testCrypt)), limit: 5, want: []string{
			official + "none, the deck has cards that are not legal in Commander\n**Without these cards:** 1 (Exhibition)\n",
			"**not legal in Commander (1):** Mana Crypt",
		}},
		"card and combo under one rule": {
			estimate: reasoned(BracketReason{
				Rule: testNewRule, JudgementCall: upTo(2), Cards: []string{testCrypt}, Variants: []string{pairID},
			}), limit: 5, want: []string{
				"agrees on 2 judgement calls\n", "- brand new rule: Mana Crypt\n- brand new rule: [Exquisite Blood",
				"**brand new rule (1):** Mana Crypt", "1. **[Exquisite Blood",
			},
		},
		"rule without cards or combos": {
			estimate: reasoned(BracketReason{Rule: testNewRule, JudgementCall: upTo(2)}), limit: 5, want: []string{
				official + "1 (Exhibition), if your table agrees on 1 judgement call\n",
				"**Without judgement calls:** 3 (Clash)\n", "## Judgement calls in bracket 1\n\n- brand new rule\n",
				"- **brand new rule**\n  - judgement call in brackets 1, 2\n",
			},
		},
		"Game Changers listed once": {
			estimate: reasoned(cardReason(ruleGameChangers, upTo(2), testOracle)), limit: 5,
			want:    []string{"**Game Changers (1):** " + testOracle + "\n  - not in brackets 1, 2\n"},
			notWant: []string{"none in brackets 1-2"},
		},
		"no bracket": {estimate: reasoned(cardReason(testNewRule, upTo(5), testOracle)), limit: 5, want: []string{
			official + "none, every bracket rules the deck out\n",
		}},
		"unknown rule": {estimate: reasoned(cardReason(testNewRule, upTo(1), testOracle)), limit: 5, want: []string{
			official + "2 (Battlecruiser)", "**brand new rule (1):** " + testOracle,
		}},
		"no reasons": {
			estimate: reasoned(), limit: 5, want: []string{official + "1 (Exhibition)\n", "None.\n"},
			notWant: []string{"Without judgement"},
		},
	} {
		text := FormatEstimate(tt.estimate, deck, details, []string{testUnknown}, tt.limit)
		for _, want := range tt.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: output lacks %q:\n%s", name, want, text)
			}
		}
		for _, unwanted := range tt.notWant {
			if strings.Contains(text, unwanted) {
				t.Errorf("%s: output contains %q:\n%s", name, unwanted, text)
			}
		}
	}
	text := FormatEstimate(
		reasoned(),
		mustDeck(t, []string{testCommander}, []string{testIsland}),
		DeckDetails{},
		nil,
		5,
	)
	if !strings.Contains(text, "None of the cards") || strings.Contains(text, "Ignored") {
		t.Errorf("want no cards and no warning:\n%s", text)
	}
}

// TestComboIDs checks that every combo the output shows is among the IDs, also a judgement call that
// comes late in the list of combos.
func TestComboIDs(t *testing.T) {
	t.Parallel()
	lock := func(ids ...string) BracketReason { return comboReason("lock", upTo(2), ids...) }
	late := BracketReason{Rule: ruleContextual, JudgementCall: upTo(3), Variants: []string{"9-9"}}
	for name, tt := range map[string]struct {
		estimate *Estimate
		want     []string
	}{
		"none":               {reasoned(), nil},
		"strongest first":    {reasoned(judged(pairID), comboReason(ruleTwoCards, upTo(3), winID, "5-6")), []string{winID, "5-6"}},
		"judgement call too": {reasoned(late, lock(pairID, winID, "5-6")), []string{pairID, winID, "9-9"}},
		"no combo twice":     {reasoned(judged(pairID)), []string{pairID}},
	} {
		if got := tt.estimate.ComboIDs(2); !slices.Equal(got, tt.want) {
			t.Errorf("%s: ComboIDs(2) = %q, want %q", name, got, tt.want)
		}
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
