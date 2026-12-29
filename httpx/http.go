// Package httpx holds the HTTP GET, POST and JSON helpers shared by the upstream API clients.
package httpx

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// UserAgent identifies mtg-mcp to the APIs it calls, as Scryfall and others ask clients to do.
const UserAgent = "mtg-mcp (+https://github.com/nathanmartins/mtg-mcp)"

// errInvalidURL reports a URL Get refuses: unparseable or not https.
var errInvalidURL = errors.New("invalid or non-HTTPS URL")

const (
	// DefaultTimeout bounds a single request made through Get.
	DefaultTimeout = 10 * time.Second
	// APITimeout bounds a single deck-site API request. MCP request contexts carry no
	// deadline, and several tools issue requests in sequence (Moxfield commander
	// verification, Archidekt pages that straddle two upstream pages), so an unbounded
	// client would let one hung upstream request stall the whole tool call.
	APITimeout = 15 * time.Second
)

// StatusError reports a non-200 upstream response. The status is preserved so callers
// can react to specific codes, such as Archidekt's 404 or Moxfield's 429.
type StatusError struct {
	Source     string
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s returned status %d", e.Source, e.StatusCode)
}

// HasStatus reports whether err is a *StatusError carrying the given status code.
func HasStatus(err error, code int) bool {
	statusErr, ok := errors.AsType[*StatusError](err)
	return ok && statusErr.StatusCode == code
}

// Shared clients: http.Client is safe for concurrent use and pools connections, so one per
// timeout lets consecutive requests (such as Moxfield verification) reuse connections.
var (
	apiClient     = &http.Client{Timeout: APITimeout}     //nolint:gochecknoglobals // shared connection pool
	defaultClient = &http.Client{Timeout: DefaultTimeout} //nolint:gochecknoglobals // shared connection pool
)

// APIClient returns the shared client with the deck-site API timeout.
func APIClient() *http.Client {
	return apiClient
}

// Get performs an HTTP GET request with context and timeout.
// The URL must use the https scheme.
func Get(ctx context.Context, rawURL string) (*http.Response, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" {
		return nil, fmt.Errorf("%w: %s", errInvalidURL, rawURL)
	}

	return GetWithClient(ctx, parsed.String(), defaultClient)
}

// GetWithClient performs an HTTP GET request using the provided client (used for testing).
func GetWithClient(ctx context.Context, rawURL string, client *http.Client) (*http.Response, error) {
	return send(ctx, client, http.MethodGet, rawURL, nil)
}

// send performs a request with the headers every upstream call carries. A non-nil body is JSON.
func send(ctx context.Context, client *http.Client, method, rawURL string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	return resp, nil
}

// GetJSON GETs reqURL with client and decodes a 200 response body into target with
// encoding/json/v2, which matches field names case-sensitively and rejects invalid UTF-8 and
// duplicate names. Any other status is returned as a *StatusError naming source, without
// decoding the body: upstream error pages are often not JSON (EDHREC answers unknown slugs
// with XML).
func GetJSON(ctx context.Context, client *http.Client, reqURL, source string, target any) error {
	resp, err := GetWithClient(ctx, reqURL, client)
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	return decodeJSON(resp, source, target)
}

// PostJSON POSTs payload as JSON to reqURL and handles the response the way GetJSON does.
func PostJSON(ctx context.Context, client *http.Client, reqURL, source string, payload, target any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to encode %s request: %w", source, err)
	}
	resp, err := send(ctx, client, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	return decodeJSON(resp, source, target)
}

// decodeJSON decodes a 200 response into target and reports any other status as a *StatusError.
// The caller closes the body.
func decodeJSON(resp *http.Response, source string, target any) error {
	if resp.StatusCode != http.StatusOK {
		return &StatusError{Source: source, StatusCode: resp.StatusCode}
	}

	if decodeErr := json.UnmarshalRead(resp.Body, target); decodeErr != nil {
		return fmt.Errorf("failed to decode %s response: %w", source, decodeErr)
	}

	return nil
}
