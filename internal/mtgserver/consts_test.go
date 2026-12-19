package mtgserver

// Tool argument keys without a production constant; the tools register them in server.go.
const (
	argLimit         = "limit"
	argPage          = "page"
	argPageSize      = "page_size"
	argDeckID        = "deck_id"
	argUsername      = "username"
	argColors        = "colors"
	argDecklist      = "decklist"
	argQuery         = "query"
	argKeyword       = "keyword"
	argSort          = "sort"
	argSortDirection = "sort_direction"
)

// Names of the tools that take a whole deck.
const (
	testToolValidateDeck    = "validate_deck"
	testToolFindDeckCombos  = "find_deck_combos"
	testToolEstimateBracket = "estimate_bracket"
	testToolAnalyzeDeck     = "analyze_deck"
)

// Test fixture values shared across this package's tests.
const (
	testAtraxa              = "Atraxa, Praetors' Voice"
	testAtraxaShort         = "Atraxa"
	testBanned              = "banned"
	testCounterDoubler      = "counter-doubler"
	testDeckID              = "abc123"
	testDecklistSolRing     = "1 Sol Ring"
	testDelver              = "Delver of Secrets"
	testDoublingSeason      = "Doubling Season"
	testDuel                = "duel"
	testGibberish           = "zzz"
	testInsectileAberration = "Insectile Aberration"
	testIsland              = "Island"
	testLegal               = "legal"
	testLand                = "Land"
	testLightningBolt       = "Lightning Bolt"
	testManaCrypt           = "Mana Crypt"
	testMountain            = "Mountain"
	testPauper              = "pauper"
	testPlains              = "Plains"
	testRulesURI            = "commander://rules"
	testSetC21              = "c21"
	testSolRing             = "Sol Ring"
	testSolRingQuery        = "sol ring"
	testThemeCounters       = "counters"
	testThemeInfect         = "infect"
	testTymna               = "Tymna the Weaver"
	testTrample             = "Trample"
	testUnknownCard         = "nope"
	testUsername            = "tester"
	testVintage             = "vintage"
	unreachableURL          = "http://127.0.0.1:1"
	testSortViews           = "views"
	testSol                 = "sol"
	testKeywordTrample      = "trample"
)
