package edhrec

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRankingPageNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		color         string
		wantTop       string
		wantCommander string
		wantErr       bool
	}{
		// Mono-colour slugs differ: /top/white.json but /commanders/mono-white.json.
		{color: "w", wantTop: testWhite, wantCommander: testMonoWhite},
		{color: testMonoWhite, wantTop: testWhite, wantCommander: testMonoWhite},
		{color: "UW", wantTop: testAzorius, wantCommander: testAzorius},
		{color: "c", wantTop: testColorless, wantCommander: testColorless},
		{color: "wubrg", wantTop: testFiveColor, wantCommander: testFiveColor},
		{color: "zz", wantErr: true},
		{color: "", wantErr: true},
	}
	for _, tt := range tests {
		gotTop, errTop := TopCardsPageName(tt.color)
		gotCommander, errCommander := CommanderColorPageName(tt.color)
		if (errTop != nil) != tt.wantErr || (errCommander != nil) != tt.wantErr {
			t.Errorf("%q: errors = %v / %v, wantErr %v", tt.color, errTop, errCommander, tt.wantErr)
			continue
		}
		if gotTop != tt.wantTop || gotCommander != tt.wantCommander {
			t.Errorf("%q: top = %q, commander = %q; want %q, %q",
				tt.color, gotTop, gotCommander, tt.wantTop, tt.wantCommander)
		}
	}
}

func TestTopCardsPageNameMulticolor(t *testing.T) {
	t.Parallel()
	if got, err := TopCardsPageName(" Multicolor "); err != nil || got != TopPageMulticolor {
		t.Errorf("TopCardsPageName(multicolor) = %q, %v; want %q", got, err, TopPageMulticolor)
	}
	// multicolor is a top-cards page only; commander pages have no such slug.
	if _, err := CommanderColorPageName(TopPageMulticolor); err == nil {
		t.Error("CommanderColorPageName(multicolor) should be rejected")
	}
}

func TestGetRankingPageRequestsSectionAndSlug(t *testing.T) {
	t.Parallel()
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		encodeJSON(t, w, Response{Header: "Most Played Commanders"})
	}))
	defer server.Close()

	page, err := (&Client{BaseURL: server.URL}).GetRankingPage(t.Context(), RankingSectionCommanders, "week")
	if err != nil {
		t.Fatalf("GetRankingPage() error = %v", err)
	}
	if gotPath != "/commanders/week.json" {
		t.Errorf("requested %q, want /commanders/week.json", gotPath)
	}
	if page.Header != "Most Played Commanders" {
		t.Errorf("Header = %q", page.Header)
	}
}

func TestGetRankingPageError(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	if _, err := (&Client{BaseURL: server.URL}).GetRankingPage(t.Context(), RankingSectionTop, "nope"); err == nil {
		t.Error("expected an error for a 403 page")
	}
}

func TestRankingPagesSayWhenEDHRECRanksMore(t *testing.T) {
	t.Parallel()
	const note = "*This ranking is incomplete: EDHREC ranks further cards after these 2.*"
	for name, tt := range map[string]struct {
		more  string
		limit int
		want  bool
	}{
		"next page":            {more: `"top/equipment-topequipment-1.json"`, limit: 0, want: true},
		"next page, cut short": {more: `"top/equipment-topequipment-1.json"`, limit: 1, want: true},
		"null":                 {more: `null`, limit: 1, want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Raw JSON as EDHREC sends it, so that the field name is tested too.
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"container":{"json_dict":{"cardlists":[{"header":"Top Equipment",` +
					`"cardviews":[{"name":"A"},{"name":"B"}],"more":` + tt.more + `}]}}}`))
			}))
			defer server.Close()

			page, err := (&Client{BaseURL: server.URL}).GetRankingPage(t.Context(), RankingSectionTop, "equipment")
			if err != nil {
				t.Fatal(err)
			}
			got := FormatTopCards(page, "equipment", tt.limit)
			if !strings.Contains(got, "## Top Equipment (2 cards on this page)") {
				t.Errorf("heading should not present the page as the whole ranking, got:\n%s", got)
			}
			if strings.Contains(got, note) != tt.want {
				t.Errorf("note about further cards shown = %v, want %v, got:\n%s", !tt.want, tt.want, got)
			}
		})
	}
}

func TestFormatRankingPages(t *testing.T) {
	t.Parallel()
	page := &Response{
		Container: Container{JSONDict: Data{CardLists: []CardList{
			{Header: "", CardViews: []CardView{
				{Name: "Stasis", NumDecks: 300, PotentialDecks: 1200, Salt: 3.1},
				{Name: testSolRing, NumDecks: 900},
				{Name: testCard1, NumDecks: 10},
			}},
			{Header: "Empty", CardViews: nil},
		}}},
	}

	got := FormatTopCards(page, "salt", 2)
	for _, want := range []string{
		"# EDHREC Top Cards (salt)",
		"1. **Stasis**",
		"Decks: 300 of 1200 (25.0%)",
		"Salt Score: 3.10/4.0",
		"Decks: 900\n",
		"*...and 1 more cards on this page*",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("FormatTopCards() missing %q, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "## ") || strings.Contains(got, testCard1) {
		t.Errorf("FormatTopCards() should skip empty/headerless headings and truncated cards, got:\n%s", got)
	}

	page.Header = "Top Commanders (Past Week)"
	got = FormatTopCommanders(page, "week", 0)
	if !strings.Contains(got, "# EDHREC Top Commanders (Past Week) (week)") || !strings.Contains(got, testCard1) {
		t.Errorf("FormatTopCommanders() with limit 0 should use the page header and list everything, got:\n%s", got)
	}
}
