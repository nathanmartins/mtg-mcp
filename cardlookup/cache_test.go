package cardlookup

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BlueMonday/go-scryfall"
)

const (
	testSmelt               = "Smelt"
	testSmeltSplit          = "Smelt // Herd // Saw"
	testSol                 = "sol"
	testSolRing             = "Sol Ring"
	testDelver              = "Delver of Secrets"
	testInsectileAberration = "Insectile Aberration"
	testIsland              = "Island"
	testSetC21              = "c21"
	testUnknownCard         = "nope"
	unreachableURL          = "http://127.0.0.1:1"
)

// scryfallCardJSON is the subset of a Scryfall card object these tests need.
type scryfallCardJSON struct {
	Object    string             `json:"object"`
	Name      string             `json:"name"`
	CardFaces []scryfallFaceJSON `json:"card_faces,omitempty"`
}

type scryfallFaceJSON struct {
	Name string `json:"name"`
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, v); err != nil {
		t.Errorf("writing fixture: %v", err)
	}
}

// scryfallError writes a Scryfall-style error response with the given status.
func scryfallError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"object":"error","code":"error","status":%d,"details":"test error"}`, status)
}

// cardCacheUpstream answers name lookups and records which names were requested.
type cardCacheUpstream struct {
	mu        sync.Mutex
	requested [][]string
}

// requests returns the names of every request so far, one slice per request.
func (u *cardCacheUpstream) requests() [][]string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.requested)
}

// client returns a Client backed by u. The fuzzy name "sol" finds Sol Ring, testDelver is
// double-faced, and testUnknownCard is not a card.
func (u *cardCacheUpstream) client(t *testing.T) *Client {
	t.Helper()
	card := func(name string) *scryfallCardJSON {
		switch name {
		case testSol:
			return &scryfallCardJSON{Name: testSolRing}
		case testDelver:
			return &scryfallCardJSON{
				Name:      testDelver + " // " + testInsectileAberration,
				CardFaces: []scryfallFaceJSON{{Name: testDelver}, {Name: testInsectileAberration}},
			}
		default:
			return &scryfallCardJSON{Name: name}
		}
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var names []string
		if r.Method == http.MethodGet {
			names = []string{r.URL.Query().Get("fuzzy")}
		} else {
			var body struct {
				Identifiers []struct {
					Name string `json:"name"`
				} `json:"identifiers"`
			}
			if err := json.UnmarshalRead(r.Body, &body); err != nil {
				t.Errorf("bad collection request: %v", err)
			}
			for _, identifier := range body.Identifiers {
				names = append(names, identifier.Name)
			}
		}
		u.mu.Lock()
		u.requested = append(u.requested, names)
		u.mu.Unlock()

		if r.Method == http.MethodGet {
			if names[0] == testUnknownCard {
				scryfallError(w, http.StatusNotFound)
				return
			}
			writeJSON(t, w, card(names[0]))
			return
		}
		data := []*scryfallCardJSON{}
		for _, name := range names {
			if name != testUnknownCard {
				data = append(data, card(name))
			}
		}
		writeJSON(t, w, map[string]any{"object": "list", "data": data})
	}))
	t.Cleanup(ts.Close)

	client, err := scryfall.NewClient(scryfall.WithBaseURL(ts.URL), scryfall.WithLimiter(nil))
	if err != nil {
		t.Fatalf("failed to create scryfall test client: %v", err)
	}
	return Wrap(client)
}

// lookupByName fetches a card the way the single-card tools do and returns its full name.
func lookupByName(t *testing.T, c *Client, name string, opts scryfall.GetCardByNameOptions) string {
	t.Helper()
	card, err := c.GetCardByName(t.Context(), name, false, opts)
	if err != nil {
		t.Fatalf("GetCardByName(%q) error = %v", name, err)
	}
	return card.Name
}

// lookupCollection fetches cards the way the deck tools do and returns their sorted full names.
func lookupCollection(t *testing.T, c *Client, names ...string) []string {
	t.Helper()
	identifiers := make([]scryfall.CardIdentifier, len(names))
	for i, name := range names {
		identifiers[i] = scryfall.CardIdentifier{Name: name}
	}
	resp, err := c.GetCardsByIdentifiers(t.Context(), identifiers)
	if err != nil {
		t.Fatalf("GetCardsByIdentifiers(%q) error = %v", names, err)
	}
	found := make([]string, len(resp.Data))
	for i, card := range resp.Data {
		found[i] = card.Name
	}
	slices.Sort(found)
	return found
}

func assertRequests(t *testing.T, upstream *cardCacheUpstream, want ...[]string) {
	t.Helper()
	if got := upstream.requests(); !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("requested names = %q, want %q", got, want)
	}
}

func TestCardClientRemembersNamedCards(t *testing.T) {
	t.Parallel()
	upstream := &cardCacheUpstream{}
	c := upstream.client(t)

	// The fuzzy name, the full name and any spelling of either share one request.
	for _, name := range []string{testSol, testSol, testSolRing, " SOL RING "} {
		if got := lookupByName(t, c, name, scryfall.GetCardByNameOptions{}); got != testSolRing {
			t.Errorf("GetCardByName(%q) = %q, want %q", name, got, testSolRing)
		}
	}
	if got := lookupCollection(t, c, testSolRing); !slices.Equal(got, []string{testSolRing}) {
		t.Errorf("collection = %q, want Sol Ring from memory", got)
	}
	assertRequests(t, upstream, []string{testSol})
}

func TestCardClientRequestsOnlyMissingCards(t *testing.T) {
	t.Parallel()
	upstream := &cardCacheUpstream{}
	c := upstream.client(t)

	lookupCollection(t, c, testSolRing, testDelver)
	got := lookupCollection(t, c, testSolRing, testDelver, testIsland)

	want := []string{testDelver + " // " + testInsectileAberration, testIsland, testSolRing}
	if !slices.Equal(got, want) {
		t.Errorf("collection = %q, want %q", got, want)
	}
	assertRequests(t, upstream, []string{testSolRing, testDelver}, []string{testIsland})
}

func TestCardClientAlwaysRequestsSetsAndUnknownCards(t *testing.T) {
	t.Parallel()
	upstream := &cardCacheUpstream{}
	c := upstream.client(t)

	lookupByName(t, c, testSolRing, scryfall.GetCardByNameOptions{})
	for range 2 {
		lookupByName(t, c, testSolRing, scryfall.GetCardByNameOptions{Set: testSetC21})
		lookupCollection(t, c, testUnknownCard)
		_, err := c.GetCardByName(t.Context(), testUnknownCard, false, scryfall.GetCardByNameOptions{})
		scryfallErr, ok := errors.AsType[*scryfall.Error](err)
		if !ok || scryfallErr.Status != http.StatusNotFound {
			t.Errorf("unknown card error = %v, want Scryfall's 404", err)
		}
	}
	round := [][]string{{testSolRing}, {testUnknownCard}, {testUnknownCard}}
	assertRequests(t, upstream, slices.Concat([][]string{{testSolRing}}, round, round)...)
}

func TestCardClientReportsCollectionErrors(t *testing.T) {
	t.Parallel()
	client, err := scryfall.NewClient(scryfall.WithBaseURL(unreachableURL), scryfall.WithLimiter(nil))
	if err != nil {
		t.Fatalf("failed to create scryfall test client: %v", err)
	}
	c := Wrap(client)
	if _, err = c.GetCardsByIdentifiers(t.Context(), []scryfall.CardIdentifier{{Name: testSolRing}}); err == nil {
		t.Error("expected an error from an unreachable Scryfall")
	}
}

func TestCardNamedPrefersFullName(t *testing.T) {
	t.Parallel()
	split := scryfall.Card{Name: testSmeltSplit, CardFaces: []scryfall.CardFace{{Name: testSmelt}}}
	cards := []scryfall.Card{split, {Name: testSmelt}}

	if card, ok := cardNamed(cards, testSmelt); !ok || card.Name != testSmelt {
		t.Errorf("cardNamed() = %q, %v, want the card called Smelt", card.Name, ok)
	}
	if card, ok := cardNamed(cards[:1], testSmelt); !ok || card.Name != testSmeltSplit {
		t.Errorf("cardNamed() = %q, %v, want the card with a face called Smelt", card.Name, ok)
	}
}

func TestCardClientForgetsOldCards(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := Wrap(nil)
		c.remember(testSolRing, scryfall.Card{Name: testSolRing})

		time.Sleep(cardCacheTTL - time.Second)
		if _, ok := c.recall(testSolRing); !ok {
			t.Error("card was forgotten before a day had passed")
		}
		time.Sleep(time.Second)
		if _, ok := c.recall(testSolRing); ok {
			t.Error("card was still remembered after a day")
		}
	})
}

func TestCardClientStaysBounded(t *testing.T) {
	t.Parallel()
	c := Wrap(nil)
	for i := range cardCacheMaxEntries + 1 {
		c.remember(strconv.Itoa(i), scryfall.Card{})
	}
	if len(c.cards) != 1 {
		t.Errorf("cache holds %d cards, want it to start over with 1", len(c.cards))
	}
}
