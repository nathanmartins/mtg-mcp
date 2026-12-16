package mtgserver

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHandleGetGameChangersList(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		args      map[string]any
		wantQuery string
		wantText  string
	}{
		{"full list", nil, "is:gamechanger", "Total Game Changers: 2"},
		{
			"color identity filter",
			map[string]any{paramColorIdentity: " UW "},
			"is:gamechanger id<=uw",
			"Playable within color identity: UW",
		},
		{
			"colorless filter",
			map[string]any{paramColorIdentity: "C"},
			"is:gamechanger id<=c",
			"Playable within color identity: C",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("q"); got != tc.wantQuery {
					t.Errorf("query = %q, want %q", got, tc.wantQuery)
				}
				jsonResponse(w, `{"object":"list","total_cards":2,"has_more":false,"data":[`+
					`{"id":"1","name":"Card One"},{"id":"2","name":"Card Two"}]}`)
			})
			res, err := s.handleGetGameChangers(t.Context(), toolRequest(tc.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertContainsAll(t, resultText(t, res), tc.wantText, "1. Card One\n", "2. Card Two\n")
		})
	}
}

func TestHandleGetGameChangersFollowsPagination(t *testing.T) {
	t.Parallel()
	s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch page := r.URL.Query().Get("page"); page {
		case "1":
			jsonResponse(w, `{"object":"list","total_cards":3,"has_more":true,"data":[`+
				`{"id":"1","name":"Card One"},{"id":"2","name":"Card Two"}]}`)
		case "2":
			jsonResponse(w, `{"object":"list","total_cards":3,"has_more":false,"data":[`+
				`{"id":"3","name":"Card Three"}]}`)
		default:
			t.Errorf("unexpected page %q", page)
			scryfallError(w, http.StatusNotFound)
		}
	})
	res, err := s.handleGetGameChangers(t.Context(), toolRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertContainsAll(t, resultText(t, res), "Total Game Changers: 3", "1. Card One\n", "3. Card Three\n")
}

func TestHandleGetGameChangersEmpty(t *testing.T) {
	t.Parallel()
	// Scryfall answers a search without matches with a 404.
	s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
		scryfallError(w, http.StatusNotFound)
	})
	res, err := s.handleGetGameChangers(t.Context(), toolRequest(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Error("an empty list should not be an error")
	}
	assertContainsAll(t, resultText(t, res), "Total Game Changers: 0")
}

func TestHandleGetGameChangersNeverReturnsAPartialList(t *testing.T) {
	t.Parallel()
	const firstPage = `{"object":"list","total_cards":2,"has_more":true,"data":[{"id":"1","name":"Card One"}]}`
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"first page fails", func(w http.ResponseWriter, _ *http.Request) {
			// scryfallError always reports status 404 in its body, which means "no match" here.
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"object":"error","code":"server_error","status":500,"details":"down"}`)
		}},
		{"second page is missing", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "1" {
				jsonResponse(w, firstPage)
				return
			}
			scryfallError(w, http.StatusNotFound)
		}},
		{"second page is empty but claims more", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "1" {
				jsonResponse(w, firstPage)
				return
			}
			jsonResponse(w, `{"object":"list","total_cards":2,"has_more":true,"data":[]}`)
		}},
		{"fewer cards than the total", func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, `{"object":"list","total_cards":2,"has_more":false,"data":[{"id":"1","name":"Card One"}]}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, tc.handler)
			res, err := s.handleGetGameChangers(t.Context(), toolRequest(nil))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !res.IsError {
				t.Errorf("expected an error result, got:\n%s", resultText(t, res))
			}
		})
	}
}

func TestHandleGetGameChangersRejectsInvalidColors(t *testing.T) {
	t.Parallel()
	for _, colors := range []any{"", " ", "azorius", "wc", "w or is:commander", 5.0} {
		s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {
			t.Errorf("scryfall should not be called for color identity %v", colors)
		})
		res, _ := s.handleGetGameChangers(t.Context(), toolRequest(map[string]any{paramColorIdentity: colors}))
		if !res.IsError {
			t.Errorf("expected an error result for color identity %v", colors)
		}
	}
}

func TestHandleGetCardDetailsGameChanger(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, field, want string
	}{
		{"true", `"game_changer":true,`, "**Game Changer:** Yes\n"},
		{"false", `"game_changer":false,`, "**Game Changer:** No\n"},
		{"unknown", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
				jsonResponse(w, `{`+tc.field+`"id":"1","name":"Sol Ring"}`)
			})
			res, err := s.handleGetCardDetails(t.Context(), toolRequest(map[string]any{paramName: testSolRing}))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := resultText(t, res)
			if tc.want == "" {
				if strings.Contains(text, "Game Changer") {
					t.Errorf("unknown flag should print nothing, got:\n%s", text)
				}
				return
			}
			assertContainsAll(t, text, tc.want)
		})
	}
}
