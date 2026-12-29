// Package brackets describes the Commander brackets, the power levels that players agree on before a
// game.
package brackets

const (
	// Min is the lowest bracket.
	Min = 1
	// Max is the highest bracket.
	Max = 5
	// MinCombo is the lowest bracket that allows two-card combos.
	MinCombo = 4
)

// Guidance returns one line per Commander bracket, keyed by bracket number.
//
// Condensed from the official Wizards of the Coast description, as of December 14, 2026:
// https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026
// The current Game Changer limits are also on the format page:
// https://magic.wizards.com/en/formats/commander
// Brackets are still a beta, so check both pages when changing this text.
func Guidance() map[int]string {
	return map[int]string{
		1: "Bracket 1 (Exhibition): theme before power; expect about nine turns of setup before anyone loses. " +
			"No Game Changers, no two-card combos, no mass land denial, no more than one intended extra turn.",
		2: "Bracket 2 (Battlecruiser): focused but unhurried, with wins set up over several turns; expect about " +
			"eight turns of setup before anyone loses. " +
			"No Game Changers, no two-card combos, no mass land denial, no more than one intended extra turn.",
		3: "Bracket 3 (Clash): more disruption, consistency and power; expect about seven turns of setup before " +
			"anyone loses. Up to three Game Changers, none of them permanent fast mana. " +
			"No two-card combos, no mass land denial, no more than one intended extra turn.",
		4: "Bracket 4 (High-Power): explosive and well tuned; expect about five turns of setup before anyone " +
			"loses. Up to six Game Changers, at most three of them permanent fast mana. " +
			"Two-card combos and extra turns are fine; no mass land denial.",
		5: "Bracket 5 (Unlimited): the strongest deck you can build, cEDH included. " +
			"No restrictions beyond the format's own rules and banned list.",
	}
}
