package deckanalysis

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/brackets"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/deckstats"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

const (
	maxTips = 10
	// maxSuggestionsPerTip keeps each tip to one line.
	maxSuggestionsPerTip = 4
	// popularInclusion is the share of the commander's decks from which a missing card is a tip.
	popularInclusion = 0.4
	maxPopularTips   = 5
	maxCutTips       = 5
	maxComboTips     = 3
	maxPriceList     = 5
	// colorShareGap is how far a color's share of the pips may exceed its share of the sources.
	colorShareGap = 0.10
	percent       = 100
	// minComboTipBracket is the lowest bracket for which combos are suggested: brackets 1 and 2 set
	// up their wins over several turns.
	minComboTipBracket = 3
	// keepableLands to keepableLandsMax lands make an opening hand most players keep.
	keepableLands    = 2
	keepableLandsMax = 4
)

// tappedOddsNote says how the odds treat lands that enter tapped.
const tappedOddsNote = "To cast on curve, one of the lands that pay must be untapped: a land that always enters " +
	"tapped pays only if it was played on an earlier turn. Lands that may enter untapped count as untapped."

// Impact orders the tips: what breaks the target bracket first, then the mana, roles and the rest.
const (
	// impactBudget is the highest, so that a long list of bracket tips cannot push the budget out.
	impactBudget   = 105
	impactBracket  = 100
	impactFewLands = 85
	impactColor    = 70
	impactManyLand = 60
	impactRole     = 50
	impactTapped   = 40
	impactPopular  = 35
	impactCombo    = 30
	impactCut      = 25
)

// tip is one suggestion and how much it matters.
type tip struct {
	impact int
	text   string
}

// maxTappedLands is how many lands that always enter tapped a deck of each bracket can afford.
func maxTappedLands(bracket int) int {
	return [brackets.Max]int{8, 6, 4, 2, 0}[bracket-1]
}

// maxGameChangers is how many Game Changers a bracket allows, -1 for any number.
func maxGameChangers(bracket int) int {
	return [brackets.Max]int{0, 0, 3, 6, -1}[bracket-1]
}

// suggester picks cards to add from the popular cards the deck lacks, each card once. It counts
// the Game Changers, and the permanent fast mana among them, that the deck and the picks have. With a
// budget, left is the money for the cards not yet in paid.
type suggester struct {
	analysis     *Analysis
	used         map[string]bool
	gameChangers int
	fastMana     int
	left         prices.Money
	paid         map[string]bool
}

func (a *Analysis) newSuggester() *suggester {
	s := &suggester{analysis: a, used: map[string]bool{}, paid: map[string]bool{}}
	if a.budget > 0 {
		s.left = a.checkBudget().left
	}
	for _, card := range a.cards {
		s.count(card.card, card.copies)
	}
	for _, card := range a.commanders {
		s.count(card, 1)
	}
	return s
}

// count adds copies of a card to the Game Changers and the fast mana.
func (s *suggester) count(card scryfall.Card, copies int) {
	if cardrules.IsGameChanger(card) {
		s.gameChangers += copies
		if spellbook.IsPermanentFastMana(card.Name) {
			s.fastMana += copies
		}
	}
}

// pick returns up to limit cards that fit the deck and the money left and pass keep, most played first.
func (s *suggester) pick(limit int, keep func(scryfall.Card) bool) []popularCard {
	var picked []popularCard
	for _, popular := range s.analysis.popular {
		if len(picked) == limit {
			break
		}
		if popular.card == nil || s.used[popular.name] || !s.fits(*popular.card) || !keep(*popular.card) ||
			!s.pay(popular.card) {
			continue
		}
		s.count(*popular.card, 1)
		s.used[popular.name] = true
		picked = append(picked, popular)
	}
	return picked
}

// fits reports whether a card is legal in the deck, completes no two-card combo that the target rules
// out, and stays within the target's limits on Game Changers and on the permanent fast mana among them.
func (s *suggester) fits(card scryfall.Card) bool {
	if card.Legalities.Commander != scryfall.LegalityLegal ||
		!cardrules.ColorIdentityWithin(card, s.analysis.identity) {
		return false
	}
	if s.analysis.target < brackets.MinCombo && s.analysis.completesTwoCardCombo(card.Name) {
		return false
	}
	if !cardrules.IsGameChanger(card) {
		return true
	}
	within := func(count, limit int) bool { return limit < 0 || count < limit }
	return within(s.gameChangers, maxGameChangers(s.analysis.target)) &&
		(!spellbook.IsPermanentFastMana(card.Name) ||
			within(s.fastMana, spellbook.MaxPermanentFastMana(s.analysis.target)))
}

// completesTwoCardCombo reports whether a card makes a combo of two cards with one in the deck.
func (a *Analysis) completesTwoCardCombo(name string) bool {
	return a.combos != nil && slices.ContainsFunc(a.combos.MissingOne, func(combo spellbook.DeckCombo) bool {
		return combo.Pieces() <= 2 && cardlookup.SameName(combo.Missing, name)
	})
}

// bracketName shortens the guidance to "Bracket 3 (Clash)".
func bracketName(number int) string {
	name, _, _ := strings.Cut(brackets.Guidance()[number], ":")
	return name
}

// formatPopular renders cards with their share of the commander's decks and, with a budget, their price.
func (a *Analysis) formatPopular(cards []popularCard) string {
	parts := make([]string, len(cards))
	for i, card := range cards {
		parts[i] = fmt.Sprintf("%s (%.0f%%%s)", card.card.Name, card.inclusion*percent, a.newCardPrice(", ", card.card))
	}
	return strings.Join(parts, ", ")
}

// tips collects the tips, the most important first.
func (a *Analysis) tips(stats *manaStats) []tip {
	add := a.newSuggester()
	tips := a.budgetTips()
	tips = append(tips, a.bracketTips()...)
	tips = append(tips, a.landTips(stats, add)...)
	tips = append(tips, a.colorTips(stats, add)...)
	tips = append(tips, a.roleTips(add)...)
	tips = append(tips, a.comboTips(add)...)
	if popular := add.pick(maxPopularTips, func(scryfall.Card) bool { return true }); len(popular) > 0 &&
		popular[0].inclusion >= popularInclusion {
		popular = slices.DeleteFunc(popular, func(card popularCard) bool { return card.inclusion < popularInclusion })
		tips = append(tips, tip{impactPopular, fmt.Sprintf("**Popular with %s, but missing:** %s.",
			a.commanderNames(), a.formatPopular(popular))})
	}
	if cuts := a.cutCandidates(); len(cuts) > 0 {
		tips = append(tips, tip{impactCut, "**Cut candidates** (no role found, rarely played with this commander; " +
			"keep them if they carry your plan): " + strings.Join(cuts, ", ") + "."})
	}
	slices.SortStableFunc(tips, func(x, y tip) int { return cmp.Compare(y.impact, x.impact) })
	return tips[:min(len(tips), maxTips)]
}

func (a *Analysis) commanderNames() string {
	names := make([]string, len(a.commanders))
	for i, card := range a.commanders {
		names[i] = card.Name
	}
	return strings.Join(names, " and ")
}

// bracketTips says what keeps the deck out of the target bracket.
func (a *Analysis) bracketTips() []tip {
	if a.estimate == nil || a.inPauperCommander() {
		return nil
	}
	var tips []tip
	for _, excess := range a.estimate.Excess(a.target, a.bracketDetails) {
		tips = append(tips, tip{impactBracket, fmt.Sprintf("**Bracket %d:** %s. %s.", a.target, excess.Reason,
			a.excessAction(excess))})
	}
	return tips
}

// landTips compares the land count with the range for the bracket and flags tapped lands.
func (a *Analysis) landTips(stats *manaStats, add *suggester) []tip {
	var tips []tip
	low, high := a.landRange()
	lands := stats.library.Lands
	// Cheap ramp counts as half a land each.
	ramp := a.cheapRamp()
	effective := lands + ramp/cheapRampPerLand
	counted := fmt.Sprintf("**Lands: %d**", lands)
	if ramp > 1 {
		counted = fmt.Sprintf("**Lands: %d, plus %d cheap ramp counted as %d**", lands, ramp,
			ramp/cheapRampPerLand)
	}
	switch {
	case effective < low:
		text := fmt.Sprintf("%s: aim for %d-%d in %s (mana screw by turn %d: %.0f%%). Add %d lands",
			counted, low, high, a.goal(), a.turn, stats.library.Screw(a.turn)*percent, low-effective)
		if picked := add.pick(min(low-effective, maxSuggestionsPerTip), cardrules.IsLand); len(picked) > 0 {
			text += ", e.g. " + a.formatPopular(picked)
		}
		tips = append(tips, tip{impactFewLands, text + "."})
	case lands > high:
		text := fmt.Sprintf("**Lands: %d**: aim for %d-%d in %s (mana flood by turn %d: %.0f%%). Cut %d",
			lands, low, high, a.goal(), a.turn, stats.library.Flood(a.turn)*percent, lands-high)
		if tapped, _ := a.split(stats.tapped); len(tapped) > 0 {
			text += ", starting with lands that enter tapped: " +
				strings.Join(tapped[:min(lands-high, len(tapped))], ", ")
		}
		tips = append(tips, tip{impactManyLand, text + "."})
	}
	if a.inPauperCommander() {
		return tips // most common lands of several colors enter tapped, so there is little to swap them for
	}
	swap := a.tappedToSwap(stats.tapped)
	if limit := maxTappedLands(a.target); len(stats.tapped) > limit && swap != "" {
		tips = append(tips, tip{impactTapped, fmt.Sprintf(
			"**%d lands always enter tapped**, more than the %d a bracket %d deck can afford: %s. "+
				"Swap some for lands that enter untapped.",
			len(stats.tapped), limit, a.target, swap)})
	}
	return tips
}

func share(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}

// roleTips names cards for the roles below their target.
func (a *Analysis) roleTips(add *suggester) []tip {
	if a.tags == nil {
		return nil
	}
	var tips []tip
	for _, role := range deckRoles() {
		target := a.roleTarget(role)
		have := a.roleCount(role.name)
		if target == 0 || have >= target {
			continue
		}
		text := fmt.Sprintf("**%s: %d of %d** for %s.", role.name, have, target, a.goal())
		picked := add.pick(min(target-have, maxSuggestionsPerTip), func(card scryfall.Card) bool {
			return !cardrules.IsLand(card) && a.hasRole(card, role)
		})
		if len(picked) > 0 {
			text += " Add e.g. " + a.formatPopular(picked) + "."
		}
		text += a.moreCards(role)
		tips = append(tips, tip{impactRole + (impactColor-impactRole)*(target-have)/target, text})
	}
	return tips
}

// comboTips lists combos one card away that the target bracket and the money left allow, most popular
// first. The price of the missing card is known only if it is also a popular card.
func (a *Analysis) comboTips(add *suggester) []tip {
	if a.combos == nil {
		return nil
	}
	var parts []string
	for i := range a.combos.MissingOne {
		combo := &a.combos.MissingOne[i]
		if len(parts) == maxComboTips {
			break
		}
		suggested := func(part string) bool { return strings.HasPrefix(part, "add "+combo.Missing+" ") }
		if strings.HasPrefix(combo.Missing, "any card") || !a.comboFits(combo) ||
			slices.ContainsFunc(parts, suggested) {
			continue
		}
		card := a.popularCardNamed(combo.Missing)
		if !add.pay(card) {
			continue
		}
		parts = append(parts, fmt.Sprintf("add %s%s for %s (%s)", combo.Missing, a.newCardPrice(" at ", card),
			combo.LinkedName(), combo.Results()))
	}
	if len(parts) == 0 {
		return nil
	}
	return []tip{{impactCombo, "**Combos one card away:** " + strings.Join(parts, "; ") + "."}}
}

// cutCandidates lists unprotected nonland cards without a role, the least played with the commander first.
func (a *Analysis) cutCandidates() []string {
	if !a.edhrecSet || a.tags == nil {
		return nil
	}
	inclusion := map[string]float64{}
	for _, card := range a.popular {
		inclusion[cardlookup.Key(cardlookup.FrontName(card.name))] = card.inclusion
	}
	inCombo := map[string]bool{}
	if a.combos != nil {
		for i := range a.combos.Included {
			for _, use := range a.combos.Included[i].Uses {
				inCombo[cardlookup.Key(use.Card.Name)] = true
			}
		}
	}
	var candidates []deckCard
	for _, card := range a.cards {
		if !card.land && !cardrules.HasLandFace(card.card) && len(card.roles) == 0 &&
			!inCombo[cardlookup.Key(card.card.Name)] &&
			!a.isProtected(card.card.Name) {
			candidates = append(candidates, card)
		}
	}
	rate := func(card deckCard) float64 { return inclusion[cardlookup.Key(cardlookup.FrontName(card.card.Name))] }
	slices.SortStableFunc(candidates, func(x, y deckCard) int {
		return cmp.Or(cmp.Compare(rate(x), rate(y)), cmp.Compare(y.card.CMC, x.card.CMC))
	})
	var cuts []string
	for _, card := range candidates[:min(maxCutTips, len(candidates))] {
		if rate(card) >= popularInclusion {
			break
		}
		label := "not on its EDHREC page"
		if rate(card) > 0 {
			label = fmt.Sprintf("%.0f%%", rate(card)*percent)
		}
		cuts = append(cuts, fmt.Sprintf("%s (%s)", card.card.Name, label))
	}
	return cuts
}

// format renders the analysis: stats first, then the tips.
func (a *Analysis) format() string {
	if a.withoutCommander() {
		return a.formatMainDeck()
	}
	stats := a.manaStats()
	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "# Deck analysis: %s\n\n", a.commanderNames())
	a.writeTarget(&out)
	_, _ = fmt.Fprintf(&out, "**Main deck:** %d cards, %d lands\n", stats.library.Cards, stats.library.Lands)
	if len(a.unknown) > 0 {
		_, _ = fmt.Fprintf(&out, "⚠️ **Not found on Scryfall, left out:** %s\n", strings.Join(a.unknown, ", "))
	}

	a.writeProtected(&out)

	out.WriteString("\n## Stats\n\n")
	a.writeManaStats(&out, &stats)
	a.writeRoles(&out)
	a.writeOtherStats(&out)

	out.WriteString("\n## Tips (most impact first)\n\n")
	tips := a.tips(&stats)
	if len(tips) == 0 {
		out.WriteString("Nothing stands out: the deck meets the targets checked here.\n")
	}
	for i, tip := range tips {
		_, _ = fmt.Fprintf(&out, "%d. %s\n", i+1, tip.text)
	}

	out.WriteString("\n*" + a.guidance() +
		"Odds count lands only, and a draw on every turn, as in multiplayer games; ramp, " +
		"mulligans and commander tax are not counted. The odds to cast a card of the deck are those with the card in hand. " + tappedOddsNote + " " +
		a.suggestionSource() + "Show suggested cards with `show_cards`." + a.priceNote() + a.budgetNote() + "*\n")
	for _, note := range a.notes {
		_, _ = fmt.Fprintf(&out, "\nℹ️ %s\n", note)
	}
	return out.String()
}

// writeTarget writes the bracket the tips aim at, or the format if it has no brackets.
func (a *Analysis) writeTarget(out *strings.Builder) {
	if a.inPauperCommander() {
		_, _ = fmt.Fprintf(out, "**Format:** %s\n", a.deck.Format.Label)
		return
	}
	source := "given"
	if !a.targetGiven {
		source = "the lowest the deck fits now; pass bracket to aim elsewhere"
		switch {
		case a.estimate == nil:
			source = "default, the deck could not be estimated"
		case a.estimate.LowestBracket() == 0:
			source = "default, no bracket allows the deck"
		}
	}
	_, _ = fmt.Fprintf(out, "**Target bracket:** %s (%s)\n", bracketName(a.target), source)
}

func (a *Analysis) writeManaStats(out *strings.Builder, stats *manaStats) {
	a.writeCurve(out, stats)
	low, high := a.landRange()
	_, _ = fmt.Fprintf(out, "- **Lands:** %d (rough range for %s: %d-%d, cheap ramp counting half); "+
		"cheap ramp (mana value 2 or less): %d; always enter tapped: %d, may enter tapped: %d\n",
		stats.library.Lands, a.goal(), low, high, a.cheapRamp(), len(stats.tapped), len(stats.maybeTapped))
	if note := stats.tappedNote(); note != "" {
		_, _ = fmt.Fprintf(out, "- **Nonland cards castable on curve by the lands alone:** %.0f%% on average%s\n",
			a.curveChance(stats.library)*percent, note)
	}
	a.writeOdds(out, stats)
}

// writeCurve writes the mana curve and the average mana value.
func (a *Analysis) writeCurve(out *strings.Builder, stats *manaStats) {
	curve := make([]string, curveSlots)
	for value, count := range stats.curve {
		label := strconv.Itoa(value)
		if value == curveSlots-1 {
			label += "+"
		}
		curve[value] = fmt.Sprintf("%s: %d", label, count)
	}
	_, _ = fmt.Fprintf(out, "- **Mana curve (nonland cards):** %s; average mana value %.2f\n",
		strings.Join(curve, " · "), stats.averageValue)
}

// writeOdds writes the colored sources and the odds of the lands drawn.
func (a *Analysis) writeOdds(out *strings.Builder, stats *manaStats) {
	if len(a.identity) > 0 {
		colors := make([]string, len(a.identity))
		for i, color := range a.identity {
			colors[i] = fmt.Sprintf("{%s} %d / %d", color, stats.sources[color], stats.pipCounts[color])
		}
		_, _ = fmt.Fprintf(out, "- **Lands making each color / colored pips in costs:** %s\n",
			strings.Join(colors, " · "))
	}
	library := stats.library
	_, _ = fmt.Fprintf(out, "- **Opening hand:** %d-%d lands in %.0f%% of hands\n", keepableLands, keepableLandsMax,
		library.LandsBetween(0, keepableLands, keepableLandsMax)*percent)
	play := ""
	if library.OnThePlay {
		play = " on the play"
	}
	_, _ = fmt.Fprintf(out, "- **By turn %d%s (%d cards seen):** %.1f lands expected; mana screw (%d or fewer) "+
		"%.0f%%; mana flood (%d or more) %.0f%%\n", a.turn, play, library.Seen(a.turn),
		library.ExpectedLands(a.turn), deckstats.ScrewLands(a.turn), library.Screw(a.turn)*percent,
		deckstats.FloodLands(a.turn), library.Flood(a.turn)*percent)
	if len(stats.commanderCasts) > 0 {
		casts := make([]string, len(stats.commanderCasts))
		for i, card := range stats.commanderCasts {
			casts[i] = card.odds()
		}
		_, _ = fmt.Fprintf(out, "- **Commander on curve, first cast:** %s\n", strings.Join(casts, ", "))
	}
	if len(stats.hardCasts) > 0 {
		hard := make([]string, 0, maxSuggestionsPerTip)
		for _, card := range stats.hardCasts[:min(len(stats.hardCasts), maxSuggestionsPerTip)] {
			hard = append(hard, card.odds())
		}
		_, _ = fmt.Fprintf(out, "- **Hardest to cast on curve (%d cards):** %s\n", len(stats.hardCasts),
			strings.Join(hard, ", "))
	}
}

func (a *Analysis) writeRoles(out *strings.Builder) {
	if a.tags == nil {
		return
	}
	parts := make([]string, 0, len(deckRoles()))
	for _, role := range deckRoles() {
		have := a.roleCount(role.name)
		target := a.roleTarget(role)
		switch {
		case target == 0:
			parts = append(parts, fmt.Sprintf("%s %d", role.name, have))
		case have < target:
			parts = append(parts, fmt.Sprintf("%s %d/%d ⚠️", role.name, have, target))
		default:
			parts = append(parts, fmt.Sprintf("%s %d/%d", role.name, have, target))
		}
	}
	_, _ = fmt.Fprintf(out, "- **Roles (have/target):** %s\n", strings.Join(parts, " · "))
}

// maxJudgementCalls is how many judgement calls the stats name; estimate_bracket lists more.
const maxJudgementCalls = 3

// judgementCalls joins what the official rules leave to the players in a bracket.
func (a *Analysis) judgementCalls(bracket int) string {
	calls := a.estimate.JudgementCalls(bracket, a.bracketDetails)
	text := strings.Join(calls[:min(maxJudgementCalls, len(calls))], "; ")
	if rest := len(calls) - maxJudgementCalls; rest > 0 {
		text += fmt.Sprintf("; and %d more", rest)
	}
	return text
}

func (a *Analysis) writeOtherStats(out *strings.Builder) {
	a.writePrices(out, "Price", a.withCommanders())
	a.writeBudget(out)
	if a.estimate != nil && !a.inPauperCommander() {
		lowest, fits := a.estimate.LowestBracket(), "no bracket allows the deck"
		if lowest > 0 {
			fits = "fits " + bracketName(lowest) + " at the lowest"
		}
		if calls := a.judgementCalls(lowest); calls != "" {
			fits += ", if the table agrees on: " + calls
		}
		_, _ = fmt.Fprintf(out, "- **Bracket now:** %s (see `estimate_bracket`)\n", fits)
		if calls := a.judgementCalls(a.target); calls != "" && a.target != lowest {
			_, _ = fmt.Fprintf(out, "- **Judgement calls in bracket %d:** %s\n", a.target, calls)
		}
	}
	if a.combos != nil {
		which := "(see `find_deck_combos`)"
		if a.inPauperCommander() {
			which = "and legal in Pauper Commander" // find_deck_combos goes by Commander legality
		}
		_, _ = fmt.Fprintf(out, "- **Combos:** %d in the deck, %d one card away within the colors %s\n",
			len(a.combos.Included), len(a.combos.MissingOne), which)
	}
}
