package transport

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestUnitFetchDBSCookieHeader(t *testing.T) {
	var gotURL, gotFormat string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.Query().Get("url")
		gotFormat = r.URL.Query().Get("format")
		if r.URL.Path != "/_dbsc/cookies" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("d=abc; dbd=def\n"))
	}))
	defer server.Close()

	header, err := fetchDBSCookieHeader(
		context.Background(),
		server.URL+"/",
		"https://bmcompdev.slack.com/api/auth.test",
		server.Client(),
	)
	if err != nil {
		t.Fatalf("fetchDBSCookieHeader failed: %v", err)
	}
	if header != "d=abc; dbd=def" {
		t.Fatalf("unexpected cookie header: %q", header)
	}
	if gotURL != "https://bmcompdev.slack.com/api/auth.test" {
		t.Fatalf("unexpected url query: %q", gotURL)
	}
	if gotFormat != "header" {
		t.Fatalf("unexpected format query: %q", gotFormat)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestUnitUserAgentTransportInjectsDBSCookiesForSlackHosts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("d=abc; dbd=fresh"))
	}))
	defer server.Close()
	t.Setenv("DBSC_KEEPER_URL", server.URL)

	var captured *http.Request
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		captured = req
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("{}")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})

	tr := NewUserAgentTransport(
		base,
		"test-agent",
		[]*http.Cookie{{Name: "d", Value: "placeholder"}},
		zap.NewNop(),
	)
	req, err := http.NewRequest(http.MethodPost, "https://bmcompdev.slack.com/api/auth.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip failed: %v", err)
	}
	resp.Body.Close()

	if captured == nil {
		t.Fatal("base transport was not called")
	}
	if got := captured.Header.Get("Cookie"); got != "d=abc; dbd=fresh" {
		t.Fatalf("unexpected Cookie header: %q", got)
	}
	if got := captured.Header.Get("User-Agent"); got != "test-agent" {
		t.Fatalf("unexpected User-Agent: %q", got)
	}
}

func TestUnitUserAgentTransportSkipsDBSCookiesForNonSlackHosts(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
	}))
	defer server.Close()
	t.Setenv("DBSC_KEEPER_URL", server.URL)

	var captured *http.Request
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		captured = req
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("{}")),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})

	tr := NewUserAgentTransport(
		base,
		"test-agent",
		[]*http.Cookie{{Name: "d", Value: "placeholder"}},
		zap.NewNop(),
	)
	req, err := http.NewRequest(http.MethodGet, "https://example.com/file", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip failed: %v", err)
	}
	resp.Body.Close()

	if requests != 0 {
		t.Fatalf("dbsc-keeper should not be queried for non-Slack hosts, got %d requests", requests)
	}
	if captured == nil || captured.Header.Get("Cookie") != "" {
		t.Fatalf("unexpected Cookie header on non-Slack request: %v", captured)
	}
}
