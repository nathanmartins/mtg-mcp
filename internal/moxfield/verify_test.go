package moxfield

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/httpx"
)

var errNetworkDown = errors.New("network down")

// commanderDeck builds a deck payload whose commander zone holds the given cards.
func commanderDeck(publicID string, commanders ...string) Deck {
	zone := make(map[string]CardEntry, len(commanders))
	for _, name := range commanders {
		zone[name] = CardEntry{Quantity: 1, Card: CardInfo{Name: name}}
	}
	return Deck{PublicID: publicID, Name: "deck-" + publicID, Format: testFormatCommander, Commanders: zone}
}

// board builds a deck board holding one copy of each card.
func board(names ...string) map[string]CardEntry {
	cards := make(map[string]CardEntry, len(names))
	for _, name := range names {
		cards[name] = CardEntry{Quantity: 1, Card: CardInfo{Name: name}}
	}
	return cards
}

func TestDeckHasCommander(t *testing.T) {
	t.Parallel()
	deck := commanderDeck("a", testAtraxa)
	partners := commanderDeck("b", "Thrasios, Triton Hero", "Tymna the Weaver")

	tests := []struct {
		name      string
		deck      Deck
		commander string
		want      bool
	}{
		{"exact match", deck, testAtraxa, true},
		{"case and space insensitive", deck, "  atraxa, praetors' voice ", true},
		{"second partner matches", partners, "Tymna the Weaver", true},
		{"card present but not commander", deck, testSolRing, false},
		{"empty commander zone", Deck{PublicID: "c"}, testAtraxa, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := deckHasCommander(&tt.deck, tt.commander); got != tt.want {
				t.Errorf("deckHasCommander(%q) = %v, want %v", tt.commander, got, tt.want)
			}
		})
	}
}

func TestDeckHasCard(t *testing.T) {
	t.Parallel()
	const delver = "Delver of Secrets // Insectile Aberration"
	deck := commanderDeck("a", testAtraxa)
	deck.Mainboard, deck.Sideboard, deck.Maybeboard = board(testSolRing), board("Hydroblast"), board("Annul")
	flip := Deck{Mainboard: board(delver)}

	for name, tt := range map[string]struct {
		deck Deck
		card string
		want bool
	}{
		"main deck":           {deck, testSolRing, true},
		"sideboard":           {deck, " hydroblast ", true},
		"commander zone":      {deck, testAtraxa, true},
		"maybeboard does not": {deck, "Annul", false},
		"absent":              {deck, "Counterspell", false},
		"full double face":    {flip, delver, true},
		"front face":          {flip, "delver of secrets", true},
		"back face":           {flip, "Insectile Aberration", true},
		"part of a face":      {flip, "Delver", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := deckHasCard(&tt.deck, tt.card); got != tt.want {
				t.Errorf("deckHasCard(%q) = %v, want %v", tt.card, got, tt.want)
			}
		})
	}
}

func TestVerifyCommanderDecksWithCardKeepsDecksHoldingBoth(t *testing.T) {
	t.Parallel()
	withRing := commanderDeck(testMatch1, testAtraxa)
	withRing.Mainboard = board(testSolRing)
	ringOnly := commanderDeck("other", "Winota, Joiner of Forces")
	ringOnly.Mainboard = board(testSolRing)
	decks := map[string]Deck{testMatch1: withRing, "other": ringOnly, "plain": commanderDeck("plain", testAtraxa)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encodeJSON(t, w, decks[strings.TrimPrefix(r.URL.Path, "/decks/all/")])
	}))
	defer server.Close()

	candidates := []DeckSummary{{PublicID: "other"}, {PublicID: testMatch1}, {PublicID: "plain"}}
	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(
		t.Context(), candidates, testAtraxa, testSolRing, 10, 20,
	)
	if len(got.Decks) != 1 || got.Decks[0].PublicID != testMatch1 || got.Checked != 3 {
		t.Errorf("kept %+v after %d checks, want only %s after 3", got.Decks, got.Checked, testMatch1)
	}
}

func TestVerifyCommanderDecksKeepsOnlyRealCommanderDecks(t *testing.T) {
	t.Parallel()
	decks := map[string]Deck{
		testMatch1: commanderDeck(testMatch1, testAtraxa),
		"no1":      commanderDeck("no1", "Winota, Joiner of Forces"),
		testMatch2: commanderDeck(testMatch2, testAtraxa),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		deck, ok := decks[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		encodeJSON(t, w, deck)
	}))
	defer server.Close()

	candidates := []DeckSummary{{PublicID: testMatch1}, {PublicID: "no1"}, {PublicID: testMatch2}}
	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(
		t.Context(),
		candidates, testAtraxa, "", 10,
		20,
	)

	if len(got.Decks) != 2 {
		t.Fatalf("kept %d decks, want 2", len(got.Decks))
	}
	if got.Decks[0].PublicID != testMatch1 || got.Decks[1].PublicID != testMatch2 {
		t.Errorf("kept the wrong decks: %+v", got.Decks)
	}
	if got.Checked != 3 {
		t.Errorf("Checked = %d, want 3", got.Checked)
	}
	if got.Incomplete {
		t.Errorf("must not be marked incomplete: %q", got.Reason)
	}
}

func TestVerifyCommanderDecksStopsAtLimit(t *testing.T) {
	t.Parallel()
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		encodeJSON(t, w, commanderDeck(id, testAtraxa))
	}))
	defer server.Close()

	candidates := make([]DeckSummary, 0, 30)
	for i := range 30 {
		candidates = append(candidates, DeckSummary{PublicID: fmt.Sprintf("d%d", i)})
	}

	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(
		t.Context(),
		candidates, testAtraxa, "", 3,
		20,
	)
	if len(got.Decks) != 3 {
		t.Fatalf("returned %d decks, want 3", len(got.Decks))
	}
	if requests != 3 {
		t.Errorf("made %d upstream requests, want 3 — verification must stop at the limit", requests)
	}
	// Stopping at the limit is a success, not a truncation — but the 27 candidates the
	// loop never looked at are lost, because page 2 resumes after this candidate page.
	if got.Unexamined != 27 {
		t.Errorf("Unexamined = %d, want 27 (the candidates left after the limit was reached)", got.Unexamined)
	}
	if got.Incomplete || got.Reason != "" {
		t.Errorf("reaching the limit is not an incomplete verification: Incomplete=%v Reason=%q",
			got.Incomplete, got.Reason)
	}
}

func TestVerifyCommanderDecksRespectsCheckBudget(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		encodeJSON(t, w, commanderDeck(id, "Winota, Joiner of Forces"))
	}))
	defer server.Close()

	candidates := make([]DeckSummary, 0, 30)
	for i := range 30 {
		candidates = append(candidates, DeckSummary{PublicID: fmt.Sprintf("d%d", i)})
	}

	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(
		t.Context(),
		candidates, testAtraxa, "", 10,
		4,
	)
	if got.Checked != 4 {
		t.Errorf("Checked = %d, want 4 (the budget)", got.Checked)
	}
	if !got.Incomplete || !strings.Contains(got.Reason, "budget") {
		t.Errorf("exhausted budget must be reported, got Incomplete=%v Reason=%q", got.Incomplete, got.Reason)
	}
}

func TestVerifyCommanderDecksReportsUnreadableDecks(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		// "gone" stands for a deck made private between the search and its verification.
		if id == "gone" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		encodeJSON(t, w, commanderDeck(id, testAtraxa))
	}))
	defer server.Close()

	candidates := []DeckSummary{{PublicID: testMatch1}, {PublicID: "gone"}}
	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(
		t.Context(),
		candidates, testAtraxa, "", 10,
		20,
	)

	if len(got.Decks) != 1 || got.Decks[0].PublicID != testMatch1 {
		t.Fatalf("an unreadable deck must not be presented as a match: %+v", got.Decks)
	}
	if got.Failed != 1 {
		t.Errorf("Failed = %d, want 1", got.Failed)
	}
	if !got.Incomplete {
		t.Error("a candidate that could not be read leaves the verification incomplete")
	}
	if !strings.Contains(got.Reason, "could not be fetched") {
		t.Errorf("Reason must name the unfetchable candidates, got %q", got.Reason)
	}
}

func TestVerifyCommanderDecksStopsOnCancelledContext(t *testing.T) {
	t.Parallel()
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		encodeJSON(t, w, commanderDeck(id, testAtraxa))
	}))
	defer server.Close()

	// An expired verification budget arrives as a cancelled context, which must stop the
	// loop with a reason instead of being mistaken for a run that checked everything.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	candidates := []DeckSummary{{PublicID: "a"}, {PublicID: "b"}}
	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(ctx, candidates, testAtraxa, "", 10, 20)

	if requests != 0 {
		t.Errorf("made %d requests on a cancelled context, want 0", requests)
	}
	if got.Checked != 0 || got.Failed != 0 {
		t.Errorf("Checked = %d, Failed = %d, want 0 and 0 — a dead budget read no deck and"+
			" must not be blamed on one", got.Checked, got.Failed)
	}
	if !got.Incomplete {
		t.Error("a cancelled verification must be reported as incomplete")
	}
	if !strings.Contains(got.Reason, context.Canceled.Error()) {
		t.Errorf("Reason must name the cancellation, got %q", got.Reason)
	}
}

func TestVerifyCommanderDecksStopsOnRateLimit(t *testing.T) {
	t.Parallel()
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests > 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		encodeJSON(t, w, commanderDeck(id, testAtraxa))
	}))
	defer server.Close()

	candidates := []DeckSummary{{PublicID: "a"}, {PublicID: "b"}, {PublicID: "c"}}
	got := (&Client{BaseURL: server.URL}).VerifyCommanderDecks(
		t.Context(),
		candidates, testAtraxa, "", 10,
		20,
	)

	if len(got.Decks) != 1 {
		t.Fatalf("kept %d decks, want the 1 verified before the 429", len(got.Decks))
	}
	if !got.Incomplete || !strings.Contains(got.Reason, "429") {
		t.Errorf("rate limit must be reported, got Incomplete=%v Reason=%q", got.Incomplete, got.Reason)
	}
	if requests != 2 {
		t.Errorf("made %d requests, want 2 — verification must stop at the first 429", requests)
	}
}

func TestIsRateLimited(t *testing.T) {
	t.Parallel()
	if !isRateLimited(&httpx.StatusError{Source: apiSource, StatusCode: http.StatusTooManyRequests}) {
		t.Error("429 must be detected as a rate limit")
	}
	if isRateLimited(&httpx.StatusError{Source: apiSource, StatusCode: http.StatusNotFound}) {
		t.Error("404 must not be detected as a rate limit")
	}
	if isRateLimited(errNetworkDown) {
		t.Error("a plain error must not be detected as a rate limit")
	}
}
