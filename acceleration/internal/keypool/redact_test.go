package keypool

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSendScrubsExactAPIKeyFromProviderErrorBody(t *testing.T) {
	// Arbitrary unprefixed vendor key (e.g. hex/opaque token) echoed by a 401 provider body.
	rawKey := "9f8e7d6c5b4a3210fedcba9876543210abcdef12"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"rejected credential ` + rawKey + ` on account"}}`))
	}))
	defer server.Close()

	pool := New(rawKey)
	client := pool.WrapClient(server.Client(), Bearer)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer placeholder")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), rawKey) {
		t.Fatalf("expected raw key to be scrubbed from 401 response body, got %q", string(body))
	}
	if !strings.Contains(string(body), "[redacted]") {
		t.Fatalf("expected [redacted] marker in 401 response body, got %q", string(body))
	}
}

func TestScrubReadCloserHandlesKeyAcrossChunkBoundary(t *testing.T) {
	rawKey := "gsk_0123456789abcdefghijklmnopqrstuvwxyz"
	payload := strings.Repeat("a", 4080) + rawKey + strings.Repeat("b", 100)
	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Header:     http.Header{"Content-Length": {"4220"}},
		Body:       io.NopCloser(strings.NewReader(payload)),
	}
	redactKeyFromResponse(resp, rawKey)

	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), rawKey) {
		t.Fatalf("expected key split across 4KiB read boundary to be scrubbed")
	}
	if !strings.Contains(string(got), "[redacted]") {
		t.Fatalf("expected [redacted] marker in scrubbed output")
	}
}

func TestSendScrubsExactAPIKeyFromTransportError(t *testing.T) {
	rawKey := "xai-0123456789+abc/def=ghi"
	sentinel := errors.New("dial failed: https://api.example.com/?key=" + url.QueryEscape(rawKey) + " raw=" + rawKey)
	pool := New(rawKey)

	_, err := pool.Send(context.Background(), func(string) (*http.Response, error) {
		return nil, sentinel
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, sentinel) {
		t.Fatal("expected redacted error to preserve Unwrap chain")
	}
	if strings.Contains(err.Error(), rawKey) || strings.Contains(err.Error(), url.QueryEscape(rawKey)) {
		t.Fatalf("expected raw and url-escaped key scrubbed from error, got %q", err.Error())
	}
}
