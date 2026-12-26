package keelclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRedirectsAreNeverFollowed(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"permit_id":"p","decision":"allow"}`))
	}))
	defer other.Close()
	keel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/followed" {
			reached.Add(1)
			return
		}
		status, _ := strconv.Atoi(r.Header.Get("X-Test-Status"))
		target := other.URL
		if r.Header.Get("X-Test-Target") == "same host" {
			target = ""
		}
		w.Header().Set("Location", target+"/followed")
		w.WriteHeader(status)
	}))
	defer keel.Close()

	policy := func(*http.Request, []*http.Request) error { return nil }
	own := &http.Client{CheckRedirect: policy}
	clients := map[string][]ClientOption{
		"default":          nil,
		"request defaults": {WithRequestDefaults()},
		"caller's client":  {WithHTTPClient(own)},
	}
	for name, options := range clients {
		for _, target := range []string{"other host", "same host"} {
			for _, status := range []int{301, 302, 303, 307, 308} {
				t.Run(name+"/"+target+"/"+strconv.Itoa(status), func(t *testing.T) {
					reached.Store(0)
					editor := WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
						r.Header.Set("Authorization", "Bearer keel_sk_test")
						r.Header.Set("X-API-Key", "keel_sk_test")
						r.Header.Set("X-Test-Status", strconv.Itoa(status))
						r.Header.Set("X-Test-Target", target)
						return nil
					})
					client, err := NewClientWithResponses(keel.URL, append(options[:len(options):len(options)], editor)...)
					if err != nil {
						t.Fatal(err)
					}
					answer, err := client.CreatePermitV1PermitsPostWithBodyWithResponse(context.Background(), nil, "application/json", strings.NewReader(`{}`))
					if !errors.Is(err, ErrRedirectRefused) || answer != nil {
						t.Fatalf("got %v, %v, want ErrRedirectRefused", answer, err)
					}
					if n := reached.Load(); n != 0 {
						t.Fatalf("the redirect was followed %d times", n)
					}
				})
			}
		}
	}
	if own.CheckRedirect == nil {
		t.Fatal("the caller's client was changed")
	}
}
