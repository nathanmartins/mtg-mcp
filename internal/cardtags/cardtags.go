// Package cardtags fetches and caches Scryfall's Oracle tags: short labels such as "counter doubler"
// that volunteers of the Tagger project give to cards with the same function.
package cardtags

import (
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nathanmartins/mtg-mcp/v4/internal/httpx"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
)

const (
	bulkInfoURL = "https://api.scryfall.com/bulk-data/oracle-tags"
	sourceName  = "Scryfall tag data"
	// cacheTTL matches the source: Scryfall rebuilds the file once a day.
	cacheTTL = 24 * time.Hour
	// downloadTimeout covers the whole file, about 6 MB compressed.
	downloadTimeout = 60 * time.Second
	// maxDataBytes caps the unpacked file, which is about 19 MB.
	maxDataBytes = 128 << 20
	// cyclePrefix starts the tags for printed cycles ("cycle-mrd-slith"). They are over a third of all
	// tags and say nothing about what a card does.
	cyclePrefix = "cycle-"
)

var (
	errNoDownload = errors.New("scryfall lists no download for the tag data")
	errNoTags     = errors.New("the tag data contains no tags")
)

// markdownLink matches the links to other tags in descriptions, of which only the text is kept.
var markdownLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)

// Tag is one Oracle tag.
type Tag struct {
	// Slug is the name Scryfall's search accepts after "otag:".
	Slug        string
	Label       string
	Description string
	Aliases     []string
	// Cards is the number of cards with this tag or a narrower one, as a Scryfall search counts them.
	Cards int

	parents []int
}

// Tags holds all Oracle tags and which cards have them.
type Tags struct {
	tags []Tag
	// byName finds a tag by its slug, label or an alias, each in the form nameKey returns.
	byName map[string]int
	// byCard lists the tags of each card by its Oracle ID.
	byCard map[string][]int
}

// tagLine is one line of the file.
type tagLine struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	ParentIDs   []string `json:"parent_ids"`
	Aliases     []string `json:"aliases"`
	Taggings    []struct {
		OracleID string `json:"oracle_id"`
	} `json:"taggings"`
}

// Parse reads the tag data, one JSON object per line.
func Parse(r io.Reader) (*Tags, error) {
	t := &Tags{byName: map[string]int{}, byCard: map[string][]int{}}
	byID := map[string]int{}
	var parentIDs [][]string
	decoder := jsontext.NewDecoder(r)
	for {
		var line tagLine
		if err := json.UnmarshalDecode(decoder, &line); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("decode the tag data: %w", err)
		}
		index := len(t.tags)
		byID[line.ID] = index
		parentIDs = append(parentIDs, line.ParentIDs)
		t.tags = append(t.tags, Tag{
			Slug:        line.Slug,
			Label:       line.Label,
			Description: strings.Join(strings.Fields(markdownLink.ReplaceAllString(line.Description, "$1")), " "),
			Aliases:     line.Aliases,
		})
		for _, tagging := range line.Taggings {
			t.byCard[tagging.OracleID] = append(t.byCard[tagging.OracleID], index)
		}
	}
	if len(t.tags) == 0 {
		return nil, errNoTags
	}

	for index, ids := range parentIDs {
		for _, id := range ids {
			if parent, ok := byID[id]; ok {
				t.tags[index].parents = append(t.tags[index].parents, parent)
			}
		}
	}
	t.indexNames()
	t.countCards()
	return t, nil
}

// indexNames fills byName. Slugs are unique and come first, so no label or alias can hide one.
func (t *Tags) indexNames() {
	for index, tag := range t.tags {
		t.byName[nameKey(tag.Slug)] = index
	}
	for index, tag := range t.tags {
		for _, name := range append([]string{tag.Label}, tag.Aliases...) {
			if _, taken := t.byName[nameKey(name)]; !taken {
				t.byName[nameKey(name)] = index
			}
		}
	}
}

// countCards counts every card once for each of its tags and for all broader tags above them.
func (t *Tags) countCards() {
	for _, direct := range t.byCard {
		counted := make(map[int]bool)
		pending := slices.Clone(direct)
		for len(pending) > 0 {
			index := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			if counted[index] {
				continue
			}
			counted[index] = true
			t.tags[index].Cards++
			pending = append(pending, t.tags[index].parents...)
		}
	}
}

// nameKey makes "Counter Doubler" and "counter-doubler" the same name.
func nameKey(name string) string {
	return strings.Join(words(name), "-")
}

func words(text string) []string {
	return strings.Fields(strings.ReplaceAll(strings.ToLower(text), "-", " "))
}

// Find returns the tag with the given slug, label or alias.
func (t *Tags) Find(name string) (Tag, bool) {
	index, ok := t.byName[nameKey(name)]
	if !ok {
		return Tag{}, false
	}
	return t.tags[index], true
}

// OfCard returns a card's own tags without cycle tags, the most specific (fewest cards) first.
func (t *Tags) OfCard(oracleID string) []Tag {
	var found []Tag
	for _, index := range t.byCard[oracleID] {
		if tag := t.tags[index]; !strings.HasPrefix(tag.Slug, cyclePrefix) {
			found = append(found, tag)
		}
	}
	slices.SortFunc(found, func(a, b Tag) int {
		return cmp.Or(cmp.Compare(a.Cards, b.Cards), strings.Compare(a.Slug, b.Slug))
	})
	return found
}

// HasTag reports whether a card has the tag slug or a narrower one. A tag that is also narrower
// than one of except does not count: "tutor" except "tutor-land" leaves out land tutors.
func (t *Tags) HasTag(oracleID, slug string, except ...string) bool {
	wanted, ok := t.byName[nameKey(slug)]
	if !ok {
		return false
	}
	excluded := make(map[int]bool, len(except))
	for _, name := range except {
		if index, found := t.byName[nameKey(name)]; found {
			excluded[index] = true
		}
	}
	for _, direct := range t.byCard[oracleID] {
		broader := t.broader(direct)
		if broader[wanted] && !overlaps(broader, excluded) {
			return true
		}
	}
	return false
}

func overlaps(a, b map[int]bool) bool {
	for index := range b {
		if a[index] {
			return true
		}
	}
	return false
}

// broader returns a tag and all tags above it.
func (t *Tags) broader(index int) map[int]bool {
	found := map[int]bool{}
	pending := []int{index}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if found[current] {
			continue
		}
		found[current] = true
		pending = append(pending, t.tags[current].parents...)
	}
	return found
}

// How well a tag answers a search, best first.
const (
	matchName = iota
	matchWords
	matchPrefix
	matchDescription
	noMatch
)

// Search returns the tags that contain every word of theme in a name or in the description. Tags
// matching by name come first, then those with more cards. Cycle tags and tags without cards are
// left out.
func (t *Tags) Search(theme string) []Tag {
	wanted := words(theme)
	if len(wanted) == 0 {
		return nil
	}
	matches := map[int][]Tag{}
	for _, tag := range t.tags {
		if tag.Cards == 0 || strings.HasPrefix(tag.Slug, cyclePrefix) {
			continue
		}
		rank := tag.match(wanted)
		matches[rank] = append(matches[rank], tag)
	}
	delete(matches, noMatch)

	var found []Tag
	for _, rank := range slices.Sorted(maps.Keys(matches)) {
		slices.SortFunc(matches[rank], func(a, b Tag) int {
			return cmp.Or(cmp.Compare(b.Cards, a.Cards), strings.Compare(a.Slug, b.Slug))
		})
		found = append(found, matches[rank]...)
	}
	return found
}

func (t Tag) match(wanted []string) int {
	best := noMatch
	for _, name := range append([]string{t.Slug, t.Label}, t.Aliases...) {
		best = min(best, matchText(wanted, words(name)))
	}
	if best == noMatch && matchText(wanted, words(t.Description)) != noMatch {
		return matchDescription
	}
	return best
}

func matchText(wanted, text []string) int {
	if slices.Equal(wanted, text) {
		return matchName
	}
	rank := matchWords
	for _, word := range wanted {
		word = singular(word)
		switch {
		case slices.ContainsFunc(text, func(other string) bool { return singular(other) == word }):
		case slices.ContainsFunc(text, func(other string) bool { return strings.HasPrefix(other, word) }):
			rank = matchPrefix
		default:
			return noMatch
		}
	}
	return rank
}

// singular drops a plural s, because tags use both "counter doubler" and "counters matter".
func singular(word string) string {
	return strings.TrimSuffix(word, "s")
}

// Cache holds the tags in memory and fetches them when they are missing or a day old.
type Cache struct {
	mu        sync.Mutex
	tags      *Tags
	fetchedAt time.Time
}

// NewSeededCache returns a cache already holding tags, fresh as of now.
func NewSeededCache(tags *Tags) *Cache {
	return &Cache{tags: tags, fetchedAt: time.Now()}
}

// Get returns the cached tags, fetching them from Scryfall when needed.
func (c *Cache) Get(ctx context.Context) (*Tags, error) {
	return c.getFromURL(ctx, bulkInfoURL)
}

// getFromURL serves the cache until it expires. If fetching then fails, it serves the old tags.
func (c *Cache) getFromURL(ctx context.Context, infoURL string) (*Tags, error) {
	// The lock is not held during the download, so a slow upstream does not block other callers.
	c.mu.Lock()
	cached, fresh := c.tags, time.Since(c.fetchedAt) < cacheTTL
	c.mu.Unlock()
	if cached != nil && fresh {
		return cached, nil
	}

	fetched, err := fetch(ctx, infoURL)
	if err != nil {
		if cached != nil {
			logging.Get().Warn().Err(err).Msg("using old tag data")
			return cached, nil
		}
		return nil, err
	}

	c.mu.Lock()
	c.tags, c.fetchedAt = fetched, time.Now()
	c.mu.Unlock()
	return fetched, nil
}

// fetch asks Scryfall for the current file, whose name changes daily, and downloads it.
func fetch(ctx context.Context, infoURL string) (*Tags, error) {
	client := &http.Client{Timeout: downloadTimeout}
	var info struct {
		DownloadURI string `json:"jsonl_download_uri"`
	}
	if err := httpx.GetJSON(ctx, client, infoURL, sourceName, &info); err != nil {
		return nil, fmt.Errorf("find the tag data: %w", err)
	}
	if info.DownloadURI == "" {
		return nil, errNoDownload
	}

	resp, err := httpx.GetWithClient(ctx, info.DownloadURI, client)
	if err != nil {
		return nil, fmt.Errorf("download the tag data: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, &httpx.StatusError{Source: sourceName, StatusCode: resp.StatusCode}
	}
	unpacked, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("unpack the tag data: %w", err)
	}
	// A file over the limit is cut off and then fails to parse, unless the cut falls between lines.
	return Parse(io.LimitReader(unpacked, maxDataBytes))
}
