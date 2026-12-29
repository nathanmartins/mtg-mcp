package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPostJSON(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		_, _ = io.Copy(w, r.Body) // echo
	}))
	t.Cleanup(server.Close)

	want := sample{Name: "Sol Ring", Count: 2}
	var got sample
	if err := PostJSON(t.Context(), APIClient(), server.URL, "test API", want, &got); err != nil {
		t.Fatalf("PostJSON() error = %v", err)
	}
	if got != want {
		t.Errorf("PostJSON() round trip = %+v, want %+v", got, want)
	}
}

func TestPostJSONErrors(t *testing.T) {
	t.Parallel()
	var got sample
	err := PostJSON(t.Context(), APIClient(), serve(t, http.StatusBadRequest, `{}`), "test API", sample{}, &got)
	if !HasStatus(err, http.StatusBadRequest) {
		t.Errorf("error = %v, want a 400 StatusError", err)
	}

	err = PostJSON(t.Context(), APIClient(), serve(t, http.StatusOK, `{"name":`), "test API", sample{}, &got)
	if err == nil || !strings.Contains(err.Error(), "failed to decode test API response") {
		t.Errorf("error = %v, want a decode error naming the source", err)
	}

	err = PostJSON(t.Context(), APIClient(), "http://127.0.0.1:1", "test API", make(chan int), &got)
	if err == nil || !strings.Contains(err.Error(), "failed to encode test API request") {
		t.Errorf("error = %v, want an encode error naming the source", err)
	}

	if err = PostJSON(t.Context(), APIClient(), "http://127.0.0.1:1", "test API", sample{}, &got); err == nil {
		t.Error("PostJSON() should fail when the server is unreachable")
	}
}
