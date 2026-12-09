package gosdk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type closeTrackingBody struct {
	io.Reader
	closed bool
}

func (b *closeTrackingBody) Close() error {
	b.closed = true
	return nil
}

func TestHTTPResponseBoundaries(t *testing.T) {
	t.Run("empty success body", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		raw, err := c.Raw(context.Background(), http.MethodGet, "/empty", nil, nil)
		if err != nil || raw != nil {
			t.Fatalf("raw=%s err=%v", raw, err)
		}
	})
	t.Run("oversized response", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, strings.Repeat("x", maxResponseBytes+1))
		})
		if _, err := c.Raw(context.Background(), http.MethodGet, "/large", nil, nil); err == nil || !strings.Contains(err.Error(), "32 MiB") {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("non JSON error", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "upstream text")
		})
		_, err := c.GetDatabase(context.Background(), "db")
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadGateway || apiErr.Code != "http_error" {
			t.Fatalf("error=%#v", err)
		}
	})
	t.Run("invalid success JSON", func(t *testing.T) {
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "not-json") })
		if _, err := c.GetDatabase(context.Background(), "db"); err == nil || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestRequestStreamErrorClosesBody(t *testing.T) {
	body := &closeTrackingBody{Reader: strings.NewReader(`{"code":"bad_request","message":"bad"}`)}
	client, err := NewClient(Options{
		URL: "http://sdk.test", APIKey: "k", ProjectID: "p",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusBadRequest, Header: make(http.Header), Body: body}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.requestStream(context.Background(), http.MethodGet, "/stream", nil, nil, ""); err == nil {
		t.Fatal("expected error")
	}
	if !body.closed {
		t.Fatal("response body was not closed")
	}
}

func TestHTTPRequestCreationAndTransportErrors(t *testing.T) {
	client, err := NewClient(Options{
		URL: "http://sdk.test", APIKey: "k", ProjectID: "p",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("network down")
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Raw(nil, http.MethodGet, "/x", nil, nil); err == nil {
		t.Fatal("nil context accepted")
	}
	if _, err := client.requestStream(nil, http.MethodGet, "/x", nil, nil, ""); err == nil {
		t.Fatal("nil stream context accepted")
	}
	if _, err := client.Raw(context.Background(), "bad\nmethod", "/x", nil, nil); err == nil {
		t.Fatal("invalid method accepted")
	}
	if _, err := client.requestStream(context.Background(), "bad\nmethod", "/x", nil, nil, ""); err == nil {
		t.Fatal("invalid stream method accepted")
	}
	if _, err := client.Raw(context.Background(), http.MethodGet, "/x", nil, nil); err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("request error=%v", err)
	}
	if _, err := client.requestStream(context.Background(), http.MethodGet, "/x", nil, nil, ""); err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("stream error=%v", err)
	}
	if err := client.requestJSON(context.Background(), http.MethodPost, "/x", nil, make(chan int), nil); err == nil {
		t.Fatal("unencodable body accepted")
	}
}
