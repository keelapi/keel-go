package keelclient

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestDefaultRequestFreshness(t *testing.T) {
	client, err := NewRuntimeClient("https://api.keel.test")
	if err != nil {
		t.Fatal(err)
	}
	if got := client.Client.(*http.Client).Timeout; got != 30*time.Second {
		t.Errorf("timeout = %s, want 30s", got)
	}
	seen := map[string]bool{}
	client.Client = permitLifecycleDoer(func(r *http.Request) (*http.Response, error) {
		now := time.Now().Unix()
		stamp, err := strconv.ParseInt(r.Header.Get("X-Keel-Timestamp"), 10, 64)
		if err != nil || stamp < now-300 || stamp > now+300 {
			t.Errorf("invalid timestamp")
		}
		nonce := r.Header.Get("X-Keel-Nonce")
		if len(nonce) < 16 || seen[nonce] {
			t.Errorf("nonce absent, short or reused")
		}
		seen[nonce] = true
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	for range 2 {
		resp, err := client.HealthzHealthzGet(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
}
