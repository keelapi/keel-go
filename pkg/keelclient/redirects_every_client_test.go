package keelclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRedirectsAreRefused(t *testing.T) {
	var reached atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"decision":"allow","permit_id":"from-elsewhere"}`))
	}))
	defer elsewhere.Close()
	var status atomic.Int32
	keel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, int(status.Load()))
	}))
	defer keel.Close()

	own := &http.Client{Timeout: 10 * time.Second}
	clients := map[string]func() (*ClientWithResponses, error){
		"NewClientWithResponses": func() (*ClientWithResponses, error) { return NewClientWithResponses(keel.URL) },
		"WithRequestDefaults": func() (*ClientWithResponses, error) {
			return NewClientWithResponses(keel.URL, WithRequestDefaults())
		},
		"NewRuntimeClient": func() (*ClientWithResponses, error) {
			client, err := NewRuntimeClient(keel.URL)
			return &ClientWithResponses{client}, err
		},
		"WithHTTPClient": func() (*ClientWithResponses, error) {
			return NewClientWithResponses(keel.URL, WithHTTPClient(own))
		},
		"http.DefaultClient": func() (*ClientWithResponses, error) {
			return NewClientWithResponses(keel.URL, WithHTTPClient(http.DefaultClient))
		},
	}
	for name, build := range clients {
		client, err := build()
		if err != nil {
			t.Fatal(err)
		}
		for _, code := range []int{301, 302, 303, 307, 308} {
			status.Store(int32(code))
			_, err := client.CreatePermitV1PermitsPostWithBodyWithResponse(
				context.Background(), nil, "application/json", strings.NewReader("{}"))
			if !errors.Is(err, ErrRedirectRefused) {
				t.Errorf("%s: HTTP %d: %v, want ErrRedirectRefused", name, code, err)
			}
		}
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the redirect target was reached %d times", n)
	}
	if own.CheckRedirect != nil || http.DefaultClient.CheckRedirect != nil {
		t.Error("the caller's http.Client was changed")
	}
}

// The caller's client keeps its own policy for its other uses; requests to Keel
// do not follow it (TestRedirectsAreNeverFollowed).
func TestCallersClientIsNotReplacedOrChanged(t *testing.T) {
	policy := errors.New("my policy")
	own := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return policy }}
	client, err := NewClient("https://keel.test", WithHTTPClient(own))
	if err != nil {
		t.Fatal(err)
	}
	if client.Client != HttpRequestDoer(own) {
		t.Error("a client with its own redirect policy was replaced")
	}
	if own.CheckRedirect(nil, nil) != policy {
		t.Error("the caller's redirect policy was changed")
	}
}
