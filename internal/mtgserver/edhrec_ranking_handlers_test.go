package mtgserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
)

func TestEDHRECRankingHandlersRejectBadSelectors(t *testing.T) {
	t.Parallel()
	// Any request reaching EDHREC fails the test: bad arguments must be rejected first.
	ts := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request to %s", r.URL.Path)
	}))
	defer ts.Close()
	s := &Server{edhrec: &edhrec.Client{BaseURL: ts.URL}}

	tests := []struct {
		name    string
		args    map[string]any
		wantMsg string
	}{
		{"neither", map[string]any{}, "is required"},
		{"both", map[string]any{paramList: "salt", paramColor: "wu"}, "not both"},
		{"unknown list", map[string]any{paramList: "spicy"}, "game-changers"},
		{"bad color", map[string]any{paramColor: "zz"}, "invalid colors"},
		{"non-string list", map[string]any{paramList: 3.0}, "expected a string"},
	}
	for _, tt := range tests {
		res, _ := s.handleGetEDHRECTopCards(t.Context(), toolRequest(tt.args))
		if !res.IsError || !strings.Contains(resultText(t, res), tt.wantMsg) {
			t.Errorf("top cards %s: want error containing %q, got:\n%s", tt.name, tt.wantMsg, resultText(t, res))
		}
	}

	res, _ := s.handleGetEDHRECTopCommanders(t.Context(), toolRequest(map[string]any{paramPeriod: "decade"}))
	if !res.IsError || !strings.Contains(resultText(t, res), "week, month, year") {
		t.Errorf("top commanders bad period: want accepted periods listed, got:\n%s", resultText(t, res))
	}
	res, _ = s.handleGetEDHRECTopCommanders(t.Context(), toolRequest(map[string]any{paramColor: "multicolor"}))
	if !res.IsError {
		t.Error("top commanders should reject 'multicolor', which has no commanders page")
	}
}

func TestEDHRECRankingHandlersFetchResolvedPage(t *testing.T) {
	t.Parallel()
	resp := edhrec.Response{Container: edhrec.Container{JSONDict: edhrec.Data{CardLists: []edhrec.CardList{
		{CardViews: []edhrec.CardView{{Name: "Ojer Taq, Deepest Foundation", NumDecks: 1234}}},
	}}}}

	tests := []struct {
		name     string
		call     func(t *testing.T, s *Server, args map[string]any) string
		args     map[string]any
		wantPath string
	}{
		{"top cards list", topCardsText, map[string]any{paramList: "Salt"}, "/top/salt.json"},
		{"top cards mono", topCardsText, map[string]any{paramColor: "W"}, "/top/white.json"},
		{"top commanders period", topCommandersText, map[string]any{paramPeriod: "month"}, "/commanders/month.json"},
		{"top commanders mono", topCommandersText, map[string]any{paramColor: "w"}, "/commanders/mono-white.json"},
	}
	for _, tt := range tests {
		var gotPath string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			encodeJSON(t, w, resp)
		}))
		text := tt.call(t, &Server{edhrec: &edhrec.Client{BaseURL: ts.URL}}, tt.args)
		ts.Close()

		if gotPath != tt.wantPath {
			t.Errorf("%s: requested %q, want %q", tt.name, gotPath, tt.wantPath)
		}
		if !strings.Contains(text, "Ojer Taq, Deepest Foundation") {
			t.Errorf("%s: expected the ranked card in output:\n%s", tt.name, text)
		}
		if !strings.HasSuffix(text, readCardsNote()) {
			t.Errorf("%s: expected the note to read the cards at the end:\n%s", tt.name, text)
		}
	}
}

func TestEDHRECRankingHandlerUpstreamFailure(t *testing.T) {
	t.Parallel()
	s := &Server{edhrec: &edhrec.Client{BaseURL: jsonServer(t, http.StatusForbidden, nil)}}
	res, _ := s.handleGetEDHRECTopCards(t.Context(), toolRequest(map[string]any{paramList: "week"}))
	if !res.IsError || !strings.Contains(resultText(t, res), `top cards page "week"`) {
		t.Errorf("expected an error naming the page, got:\n%s", resultText(t, res))
	}
}

func topCardsText(t *testing.T, s *Server, args map[string]any) string {
	t.Helper()
	res, _ := s.handleGetEDHRECTopCards(t.Context(), toolRequest(args))
	return resultText(t, res)
}

func topCommandersText(t *testing.T, s *Server, args map[string]any) string {
	t.Helper()
	res, _ := s.handleGetEDHRECTopCommanders(t.Context(), toolRequest(args))
	return resultText(t, res)
}
