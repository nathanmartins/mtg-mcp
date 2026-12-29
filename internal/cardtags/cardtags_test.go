package cardtags

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nathanmartins/mtg-mcp/v4/internal/httpx"
)

const (
	testDoubler   = "counter-doubler"
	testIncreaser = "counter-increaser"
	testMatter    = "p1-p1-counters-matter"
)

// testData has a tag hierarchy (doubler below increaser), in which card-b has both tags.
const testData = `{"id":"1","slug":"counter-doubler","label":"counter doubler","description":null,` +
	`"parent_ids":["2","missing"],"aliases":["doubles counters"],` +
	`"taggings":[{"oracle_id":"card-a","weight":"median"},{"oracle_id":"card-b"}]}
{"id":"2","slug":"counter-increaser","label":"counter increaser",` +
	`"description":"Adds more.\nSee [the doubler](https://example.org/x).","parent_ids":[],"aliases":[],` +
	`"taggings":[{"oracle_id":"card-b"},{"oracle_id":"card-c"}]}
{"id":"3","slug":"p1-p1-counters-matter","label":"+1/+1 counters matter","description":null,"parent_ids":[],` +
	`"aliases":[],"taggings":[{"oracle_id":"card-a"}]}
{"id":"4","slug":"counterspell","label":"counterspell","description":null,"parent_ids":[],"aliases":[],` +
	`"taggings":[{"oracle_id":"card-d"},{"oracle_id":"card-e"},{"oracle_id":"card-f"},{"oracle_id":"card-g"}]}
{"id":"5","slug":"proliferate","label":"proliferate","description":"Adds counters.","parent_ids":[],"aliases":[],` +
	`"taggings":[{"oracle_id":"card-a"}]}
{"id":"6","slug":"cycle-abc-counter","label":"cycle-abc-counter","description":null,"parent_ids":[],"aliases":[],` +
	`"taggings":[{"oracle_id":"card-a"}]}
{"id":"7","slug":"empty-counter","label":"empty counter","description":null,"parent_ids":[],"aliases":["counter-doubler"],"taggings":[]}
`

func parseTestData(t *testing.T) *Tags {
	t.Helper()
	tags, err := Parse(strings.NewReader(testData))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	return tags
}

func slugs(tags []Tag) []string {
	names := make([]string, len(tags))
	for i, tag := range tags {
		names[i] = tag.Slug
	}
	return names
}

func TestFind(t *testing.T) {
	t.Parallel()
	tags := parseTestData(t)
	for name, want := range map[string]string{
		testDoubler:             testDoubler, // also an alias of empty-counter, which must not win
		" Counter Doubler ":     testDoubler,
		"doubles-counters":      testDoubler,
		"+1/+1 counters matter": testMatter,
		"nope":                  "",
		"":                      "",
	} {
		if tag, ok := tags.Find(name); tag.Slug != want || ok != (want != "") {
			t.Errorf("Find(%q) = %q, %v, want %q", name, tag.Slug, ok, want)
		}
	}

	increaser, _ := tags.Find(testIncreaser)
	if increaser.Cards != 3 {
		t.Errorf("a broader tag counts %d cards, want 3: its own and the narrower tag's, each once", increaser.Cards)
	}
	if want := "Adds more. See the doubler."; increaser.Description != want {
		t.Errorf("description = %q, want %q", increaser.Description, want)
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	tags := parseTestData(t)
	for theme, want := range map[string][]string{
		// Whole words first, then the word beginning, then the description.
		"counters":         {testIncreaser, testDoubler, testMatter, "counterspell", "proliferate"},
		"doubler":          {testDoubler, testIncreaser},
		"Counter-Increase": {testIncreaser},
		"counter nope":     {},
		"cycle":            {},
		" ":                {},
	} {
		if got := slugs(tags.Search(theme)); !slices.Equal(got, want) {
			t.Errorf("Search(%q) = %q, want %q", theme, got, want)
		}
	}
}

func TestOfCard(t *testing.T) {
	t.Parallel()
	tags := parseTestData(t)
	if got, want := slugs(tags.OfCard("card-a")), []string{
		testMatter, "proliferate", testDoubler,
	}; !slices.Equal(got, want) {
		t.Errorf("OfCard() = %q, want %q", got, want)
	}
	if got := tags.OfCard("unknown"); len(got) != 0 {
		t.Errorf("OfCard(unknown) = %v, want none", got)
	}
}

func TestHasTag(t *testing.T) {
	t.Parallel()
	tags := parseTestData(t)
	const cardA, unknownTag = "card-a", "no-such-tag"
	tests := []struct {
		card, tag string
		except    []string
		want      bool
	}{
		{cardA, testDoubler, nil, true},
		{cardA, testIncreaser, nil, true}, // through the narrower doubler
		{cardA, testIncreaser, []string{testDoubler}, false},
		{"card-b", testIncreaser, []string{testDoubler}, true}, // also tagged directly
		{"card-c", testDoubler, nil, false},
		{cardA, unknownTag, nil, false},
		{cardA, testMatter, []string{unknownTag}, true},
		{"unknown", testIncreaser, nil, false},
	}
	for _, tt := range tests {
		if got := tags.HasTag(tt.card, tt.tag, tt.except...); got != tt.want {
			t.Errorf("HasTag(%s, %s, except %v) = %v, want %v", tt.card, tt.tag, tt.except, got, tt.want)
		}
	}
}

func TestParseRejectsBadData(t *testing.T) {
	t.Parallel()
	for _, data := range []string{"", "<html>", `{"id":"1","slug":"cut off`} {
		if _, err := Parse(strings.NewReader(data)); err == nil {
			t.Errorf("Parse(%q) should fail", data)
		}
	}
}

// tagServer serves the bulk data entry at /info and the packed file at /file.
func tagServer(t *testing.T, file http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	mux.HandleFunc("/info", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"object":"bulk_data","jsonl_download_uri":"`+ts.URL+`/file"}`)
	})
	mux.HandleFunc("/no-download", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"object":"bulk_data"}`)
	})
	mux.HandleFunc("/file", file)
	return ts
}

func TestCacheFetchesOnceAndAgainWhenOld(t *testing.T) {
	t.Parallel()
	downloads := 0
	ts := tagServer(t, func(w http.ResponseWriter, _ *http.Request) {
		downloads++
		packed := gzip.NewWriter(w)
		_, _ = io.WriteString(packed, testData)
		_ = packed.Close()
	})

	var cache Cache
	for range 2 {
		tags, err := cache.getFromURL(t.Context(), ts.URL+"/info")
		if err != nil {
			t.Fatalf("getFromURL() error = %v", err)
		}
		if _, ok := tags.Find(testDoubler); !ok {
			t.Error("the fetched tags lack " + testDoubler)
		}
	}
	if downloads != 1 {
		t.Errorf("%d downloads for two calls, want 1", downloads)
	}

	cache.fetchedAt = time.Now().Add(-cacheTTL)
	if _, err := cache.getFromURL(t.Context(), ts.URL+"/info"); err != nil || downloads != 2 {
		t.Errorf("after expiry: %d downloads, error %v, want a second download", downloads, err)
	}
}

func TestCacheKeepsOldTagsWhenFetchingFails(t *testing.T) {
	t.Parallel()
	ts := tagServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	old := parseTestData(t)
	cache := NewSeededCache(old)
	cache.fetchedAt = time.Now().Add(-cacheTTL)
	if got, err := cache.getFromURL(t.Context(), ts.URL+"/info"); err != nil || got != old {
		t.Errorf("getFromURL() = %p, %v, want the old tags %p", got, err, old)
	}

	var empty Cache
	if _, err := empty.getFromURL(t.Context(), ts.URL+"/info"); !httpx.HasStatus(err, http.StatusServiceUnavailable) {
		t.Errorf("without old tags: error = %v, want status 503", err)
	}
}

func TestFetchRejectsUnusableAnswers(t *testing.T) {
	t.Parallel()
	ts := tagServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "not packed")
	})
	for path, want := range map[string]string{
		"/no-download": errNoDownload.Error(),
		"/missing":     "status 404",
		"/info":        "unpack",
	} {
		if _, err := fetch(t.Context(), ts.URL+path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("fetch(%s) error = %v, want one containing %q", path, err, want)
		}
	}
}
