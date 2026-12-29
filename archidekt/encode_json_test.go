package archidekt

import (
	"encoding/json"
	"net/http"
	"testing"
)

// encodeJSON writes v to w as a test server response and fails the test if encoding fails.
func encodeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Errorf("encoding test response: %v", err)
	}
}
