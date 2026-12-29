package mtgserver

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/internal/edhrec"
)

const (
	ambiguousJSON = `{"object":"error","code":"not_found","type":"ambiguous","status":404,"details":"Too many cards"}`
	unknownJSON   = `{"object":"error","code":"not_found","status":404,"details":"No cards found"}`

	atraxaVoiceJSON = `{"name":"Atraxa, Praetors' Voice","type_line":"Legendary Creature — Phyrexian Angel Horror",
		"legalities":{"commander":"legal"}}`
	atraxaFallJSON = `{"name":"Atraxa's Fall","type_line":"Sorcery","legalities":{"commander":"legal"}}`
)

// cardNameServer answers the named endpoint with the given card or error, and a search with the
// given cards. It returns the list of requests as "named NAME" and "search QUERY".
func cardNameServer(t *testing.T, named string, matches ...string) (*Server, *[]string) {
	t.Helper()
	requests := &[]string{}
	return newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cards/named" {
			*requests = append(*requests, "named "+r.URL.Query().Get("fuzzy"))
			if strings.Contains(named, `"object":"error"`) {
				notFoundResponse(w, named)
				return
			}
			jsonResponse(w, named)
			return
		}
		*requests = append(*requests, "search "+r.URL.Query().Get("q"))
		if len(matches) == 0 {
			notFoundResponse(w, unknownJSON)
			return
		}
		jsonResponse(w, fmt.Sprintf(`{"object":"list","total_cards":%d,"data":[%s]}`,
			len(matches), strings.Join(matches, ",")))
	}), requests
}

func notFoundResponse(w http.ResponseWriter, body string) {
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(body))
}

func cardDetails(t *testing.T, s *Server, name string) *mcp.CallToolResult {
	t.Helper()
	res, err := s.handleGetCardDetails(t.Context(), toolRequest(map[string]any{paramName: name}))
	if err != nil {
		t.Fatalf("handleGetCardDetails() error = %v", err)
	}
	return res
}

func TestCardDetailsByPartialName(t *testing.T) {
	t.Parallel()
	const searchAtraxa = `search name:"Atraxa"`
	tests := map[string]struct {
		name         string
		named        string
		matches      []string
		wantError    bool
		want         []string
		notWant      string
		wantRequests []string
	}{
		"exact name costs one request": {
			name:         testAtraxa,
			named:        atraxaVoiceJSON,
			want:         []string{"# " + testAtraxa},
			notWant:      "**Note:**",
			wantRequests: []string{"named " + testAtraxa},
		},
		"several matches are listed": {
			name:      testAtraxaShort,
			named:     ambiguousJSON,
			matches:   []string{atraxaVoiceJSON, atraxaFallJSON},
			wantError: true,
			want: []string{
				`"Atraxa" is not a full card name and fits 2 cards:`,
				"- **Atraxa, Praetors' Voice** (Legendary Creature — Phyrexian Angel Horror), can be a commander\n",
				"- **Atraxa's Fall** (Sorcery)\n",
				"let the user choose", showChoicesHint(),
			},
			notWant:      "Further possible commanders",
			wantRequests: []string{"named " + testAtraxaShort, searchAtraxa},
		},
		"a single match is used": {
			name:         testAtraxaShort,
			named:        ambiguousJSON,
			matches:      []string{atraxaVoiceJSON},
			want:         []string{"# " + testAtraxa},
			wantRequests: []string{"named " + testAtraxaShort, searchAtraxa},
		},
		"a failed search keeps the first error": {
			name:         testAtraxaShort,
			named:        ambiguousJSON,
			wantError:    true,
			want:         []string{"Card not found", "Too many cards"},
			wantRequests: []string{"named " + testAtraxaShort, searchAtraxa},
		},
		"an unknown name is not searched": {
			name:         testGibberish,
			named:        unknownJSON,
			wantError:    true,
			want:         []string{"Card not found", "No cards found"},
			wantRequests: []string{"named " + testGibberish},
		},
		"words are searched one by one and cannot add syntax": {
			name:         `jace" or\ mind`,
			named:        ambiguousJSON,
			wantError:    true,
			wantRequests: []string{`named jace" or\ mind`, `search name:"jace" name:"or" name:"mind"`},
		},
		"a token comes with the cards it may stand for": {
			name:    "Jace",
			named:   `{"name":"Jace","layout":"token","type_line":"Token Planeswalker — Jace","legalities":{}}`,
			matches: []string{`{"name":"Jace Beleren","type_line":"Legendary Planeswalker — Jace","legalities":{}}`},
			want: []string{
				"# Jace", "Jace is a token or another extra", showChoicesHint(),
				"- **Jace Beleren** (Legendary Planeswalker — Jace)\n",
			},
			wantRequests: []string{"named Jace", `search name:"Jace"`},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, requests := cardNameServer(t, tt.named, tt.matches...)
			res := cardDetails(t, s, tt.name)
			if res.IsError != tt.wantError {
				t.Errorf("IsError = %t, want %t", res.IsError, tt.wantError)
			}
			text := resultText(t, res)
			assertContainsAll(t, text, tt.want...)
			if tt.notWant != "" && strings.Contains(text, tt.notWant) {
				t.Errorf("text contains %q:\n%s", tt.notWant, text)
			}
			if !slices.Equal(*requests, tt.wantRequests) {
				t.Errorf("requests = %q, want %q", *requests, tt.wantRequests)
			}
		})
	}
}

// TestNameChoicesAreShort checks that a long list is cut, but still names the commanders it leaves out.
func TestNameChoicesAreShort(t *testing.T) {
	t.Parallel()
	matches := slices.Repeat([]string{atraxaFallJSON}, maxNameChoices)
	s, _ := cardNameServer(t, ambiguousJSON, append(matches, atraxaFallJSON, atraxaVoiceJSON)...)
	text := resultText(t, cardDetails(t, s, testAtraxaShort))
	if got := strings.Count(text, "- **"); got != maxNameChoices {
		t.Errorf("listed cards = %d, want %d", got, maxNameChoices)
	}
	assertContainsAll(t, text, "fits 12 cards. The 10 most played:", "Further possible commanders: "+testAtraxa+"\n")
}

// TestToolsOfferNameChoices checks that the other tools that take a card name list the choices too.
func TestToolsOfferNameChoices(t *testing.T) {
	t.Parallel()
	s, _ := cardNameServer(t, ambiguousJSON, atraxaVoiceJSON, atraxaFallJSON)
	s.edhrec = &edhrec.Client{BaseURL: jsonServer(t, http.StatusForbidden, edhrec.Response{})}
	for i, handler := range []server.ToolHandlerFunc{
		s.handleCheckLegality, s.handleGetCardImage, s.handleGetPrice, s.handleGetRulings,
		s.handleGetEDHRECRecommendations, s.handleValidateDeck,
	} {
		res, err := handler(t.Context(), toolRequest(map[string]any{
			paramName: testAtraxaShort, paramCommander: testAtraxaShort, argDecklist: testDecklistSolRing,
		}))
		if err != nil {
			t.Fatalf("handler %d: error = %v", i, err)
		}
		if text := resultText(t, res); !res.IsError || !strings.HasPrefix(text, `"Atraxa" is not a full card name`) {
			t.Errorf("handler %d: IsError = %t, text:\n%s", i, res.IsError, text)
		}
	}
}

// TestEDHRECCompletesPartialName checks that EDHREC is asked again with the only card that fits.
func TestEDHRECCompletesPartialName(t *testing.T) {
	t.Parallel()
	s, _ := cardNameServer(t, atraxaVoiceJSON)
	var paths []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if len(paths) == 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		jsonResponse(w, `{"container":{"json_dict":{"card":{"name":"Atraxa, Praetors' Voice","num_decks":10}}}}`)
	}))
	defer ts.Close()
	s.edhrec = &edhrec.Client{BaseURL: ts.URL}
	res, err := s.handleGetEDHRECRecommendations(
		t.Context(), toolRequest(map[string]any{paramCommander: "Atraxa Praetor"}))
	if err != nil || res.IsError {
		t.Fatalf("result = %+v, error = %v", res, err)
	}
	want := []string{"/commanders/atraxa-praetor.json", "/commanders/atraxa-praetors-voice.json"}
	if !slices.Equal(paths, want) {
		t.Errorf("EDHREC requests = %q, want %q", paths, want)
	}
}

func TestEDHRECCompletesPartnerNamesSeparately(t *testing.T) {
	t.Parallel()
	const (
		tymnaJSON = `{"name":"Tymna the Weaver","type_line":"Legendary Creature — Human Cleric",` +
			`"legalities":{"commander":"legal"}}`
		kraumJSON = `{"name":"Kraum, Ludevic's Opus","type_line":"Legendary Creature — Zombie Horror",` +
			`"legalities":{"commander":"legal"}}`
		tymna         = "Tymna"
		kraum         = "Kraum"
		ambiguousJSON = `{"object":"error","code":"not_found","status":404,"type":"ambiguous","details":"Too many"}`
	)
	tests := map[string]struct {
		named     map[string]string
		wantPaths []string
		wantText  string
	}{
		"both partial": {
			named: map[string]string{tymna: tymnaJSON, kraum: kraumJSON},
			wantPaths: []string{
				"/commanders/tymna-kraum.json",
				"/commanders/tymna-the-weaver-kraum-ludevics-opus.json",
			},
		},
		"partner fits several cards": {
			named:     map[string]string{tymna: tymnaJSON, kraum: ambiguousJSON},
			wantPaths: []string{"/commanders/tymna-kraum.json"},
			wantText:  "Kraum, Ludevic's Opus",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/cards/named" {
					jsonResponse(w, `{"object":"list","total_cards":2,"data":[`+kraumJSON+`,`+
						`{"name":"Kraum, Violent Cacophony","type_line":"Legendary Creature — Zombie Horror",`+
						`"legalities":{"commander":"legal"}}]}`)
					return
				}
				body := tt.named[r.URL.Query().Get("fuzzy")]
				if strings.Contains(body, `"object":"error"`) {
					notFoundResponse(w, body)
					return
				}
				jsonResponse(w, body)
			})
			var paths []string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				if len(paths) == 1 {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				jsonResponse(w, `{"container":{"json_dict":{"card":{"name":"Tymna the Weaver","num_decks":10}}}}`)
			}))
			defer ts.Close()
			s.edhrec = &edhrec.Client{BaseURL: ts.URL}
			res, err := s.handleGetEDHRECRecommendations(t.Context(),
				toolRequest(map[string]any{paramCommander: tymna, paramPartner: kraum}))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(paths, tt.wantPaths) {
				t.Errorf("EDHREC requests = %q, want %q", paths, tt.wantPaths)
			}
			text := resultText(t, res)
			if tt.wantText == "" && res.IsError {
				t.Errorf("unexpected error result: %s", text)
			}
			if tt.wantText != "" && (!res.IsError || !strings.Contains(text, tt.wantText)) {
				t.Errorf("result does not list %q:\n%s", tt.wantText, text)
			}
		})
	}
}
