package mtgserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"encoding/json/v2"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/httpx"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
)

// lowestPrices holds the cheapest copy of a card on each marketplace.
type lowestPrices struct {
	USD *lowestPrice `json:"usd,omitempty"`
	EUR *lowestPrice `json:"eur,omitempty"`
}

// lowestPrice is the price of one finish of a printing, which URL identifies.
type lowestPrice struct {
	Price  string          `json:"price"`
	Finish scryfall.Finish `json:"finish,omitempty"`
	URL    string          `json:"scryfall_url"`

	amount float64
}

// add compares the prices of all finishes of a printing, because a foil can be the cheapest copy.
func (l *lowestPrices) add(card scryfall.Card) {
	if !tournamentLegal(card) {
		return
	}
	l.USD = cheaper(l.USD, card.Prices.USD, "", card.ScryfallURI)
	l.USD = cheaper(l.USD, card.Prices.USDFoil, scryfall.FinishFoil, card.ScryfallURI)
	l.USD = cheaper(l.USD, card.Prices.USDEtched, prices.FinishEtched, card.ScryfallURI)
	l.EUR = cheaper(l.EUR, card.Prices.EUR, "", card.ScryfallURI)
	l.EUR = cheaper(l.EUR, card.Prices.EURFoil, scryfall.FinishFoil, card.ScryfallURI)
}

func cheaper(lowest *lowestPrice, price string, finish scryfall.Finish, url string) *lowestPrice {
	amount, err := strconv.ParseFloat(price, 64)
	if err != nil || (lowest != nil && lowest.amount <= amount) {
		return lowest
	}
	return &lowestPrice{Price: price, Finish: finish, URL: url, amount: amount}
}

// tournamentLegal reports whether a printing may be played in tournaments. Oversized cards,
// gold-bordered World Championship decks, the Collectors' Editions and the 30th Anniversary
// Edition may not, and they are often far cheaper than a real copy.
func tournamentLegal(card scryfall.Card) bool {
	return !card.Oversized && card.BorderColor != "gold" && !slices.Contains([]string{"ced", "cei", "30a"}, card.Set)
}

var errNoBRLRate = errors.New("exchange rate response has no BRL rate")

func (s *Server) handleGetPrice(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	name, err := request.RequireString(paramName)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	setCode := ""
	args := request.GetArguments()
	if setVal, hasSet := args[paramSet]; hasSet {
		if set, ok := setVal.(string); ok {
			setCode = set
		}
	}

	var card scryfall.Card
	if setCode != "" {
		searchQuery := fmt.Sprintf(`!"%s" set:%s`, name, setCode)
		result, searchErr := s.scryfallClient.SearchCards(ctx, searchQuery, scryfall.SearchCardsOptions{})
		if searchErr != nil {
			return nil, fmt.Errorf("failed to search for card: %w", searchErr)
		}
		if len(result.Cards) == 0 {
			return mcp.NewToolResultError(fmt.Sprintf("Card not found in set %s", setCode)), nil
		}
		card = result.Cards[0]
	} else {
		c, getErr := s.findCard(ctx, name)
		if getErr != nil {
			return mcp.NewToolResultError(nameErrorText("Card not found", getErr)), nil
		}
		card = c
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Pricing for %s\n", card.Name)
	_, _ = fmt.Fprintf(&output, "Set: %s (%s) #%s\n\n", card.SetName, strings.ToUpper(card.Set), card.CollectorNumber)

	usdToBRL, err := s.fetchExchangeRate(ctx)
	conversionNote := "converted"
	if err != nil {
		logging.Get().Warn().Err(err).Msg("Failed to get exchange rate, using fallback")
		usdToBRL = fallbackUSDToBRL
		conversionNote = fmt.Sprintf(
			"converted at a fallback rate of %.2f; the live rate was unavailable",
			fallbackUSDToBRL,
		)
	}

	hasPricing := false

	if card.Prices.USD != "" {
		_, _ = fmt.Fprintf(&output, "**USD:** $%s\n", card.Prices.USD)
		if brl, ok := convertToBRL(card.Prices.USD, usdToBRL); ok {
			_, _ = fmt.Fprintf(&output, "**BRL:** R$ %.2f (%s)\n", brl, conversionNote)
		}
		hasPricing = true
	}

	if card.Prices.USDFoil != "" {
		_, _ = fmt.Fprintf(&output, "**USD (Foil):** $%s\n", card.Prices.USDFoil)
		if brl, ok := convertToBRL(card.Prices.USDFoil, usdToBRL); ok {
			_, _ = fmt.Fprintf(&output, "**BRL (Foil):** R$ %.2f (%s)\n", brl, conversionNote)
		}
		hasPricing = true
	}

	if card.Prices.EUR != "" {
		_, _ = fmt.Fprintf(&output, "**EUR:** €%s\n", card.Prices.EUR)
		hasPricing = true
	}

	if card.Prices.EURFoil != "" {
		_, _ = fmt.Fprintf(&output, "**EUR (Foil):** €%s\n", card.Prices.EURFoil)
		hasPricing = true
	}

	if card.Prices.Tix != "" {
		_, _ = fmt.Fprintf(&output, "**MTGO Tix:** %s\n", card.Prices.Tix)
		hasPricing = true
	}

	if !hasPricing {
		output.WriteString("No pricing data available for this card.\n")
	} else {
		_, _ = fmt.Fprintf(&output, "\n*Exchange rate: 1 USD = %.4f BRL*\n", usdToBRL)
		output.WriteString(
			"*Note: BRL prices are converted from USD and may not reflect Brazilian market conditions*\n",
		)
	}

	return mcp.NewToolResultText(output.String()), nil
}

const (
	exchangeRateURL = "https://api.frankfurter.app/latest?from=USD&to=BRL"
	// exchangeRateBackupURL serves the same ECB table in Frankfurter's response shape; it is
	// only asked when exchangeRateURL fails.
	exchangeRateBackupURL = "https://allratestoday.com/api/compat/frankfurter/latest?from=USD&to=BRL"
	// fallbackUSDToBRL is used when the live rate cannot be fetched; the output says so.
	fallbackUSDToBRL = 5.40
)

// httpGetter performs an HTTP GET; httpx.Get satisfies it in production, and a stub satisfies it in tests.
type httpGetter func(ctx context.Context, rawURL string) (*http.Response, error)

// getUSDToBRLRate fetches the current USD to BRL exchange rate.
func getUSDToBRLRate(ctx context.Context) (float64, error) {
	return getFirstExchangeRate(ctx, []string{exchangeRateURL, exchangeRateBackupURL}, httpx.Get)
}

// getFirstExchangeRate returns the first usable rate from urls, tried in order, so one feed
// being down does not send the caller to the hardcoded fallback rate.
func getFirstExchangeRate(ctx context.Context, urls []string, get httpGetter) (float64, error) {
	var errs []error
	for _, rawURL := range urls {
		rate, err := getExchangeRate(ctx, rawURL, get)
		if err == nil && rate > 0 {
			return rate, nil
		}
		if err == nil {
			err = errNoBRLRate
		}
		errs = append(errs, err)
	}
	return 0, errors.Join(errs...)
}

// getExchangeRate fetches and decodes the USD to BRL rate from the given URL using the provided getter.
func getExchangeRate(ctx context.Context, rawURL string, get httpGetter) (float64, error) {
	resp, err := get(ctx, rawURL)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return 0, &httpx.StatusError{Source: "exchange rate API", StatusCode: resp.StatusCode}
	}

	var result struct {
		Rates struct {
			BRL float64 `json:"BRL"`
		} `json:"rates"`
	}

	if decodeErr := json.UnmarshalRead(resp.Body, &result); decodeErr != nil {
		return 0, fmt.Errorf("decode exchange rate: %w", decodeErr)
	}

	return result.Rates.BRL, nil
}

// convertToBRL converts a USD price string to BRL using the given exchange rate. It reports
// false when the price is not a number, so the caller can omit the conversion rather than
// show a misleading R$ 0.00.
func convertToBRL(priceStr string, rate float64) (float64, bool) {
	price, err := strconv.ParseFloat(strings.TrimSpace(priceStr), 64)
	if err != nil {
		return 0, false
	}
	return price * rate, true
}
