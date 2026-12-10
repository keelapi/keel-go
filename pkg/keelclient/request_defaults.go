package keelclient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"
)

// NewRuntimeClient constructs a generated client with the HTTP defaults required
// for Keel requests. Options may supply a different HTTP client or add editors.
func NewRuntimeClient(server string, options ...ClientOption) (*KeelHTTPClient, error) {
	return NewClient(server, append([]ClientOption{WithRequestDefaults()}, options...)...)
}

// WithRequestDefaults also works with NewClientWithResponses.
func WithRequestDefaults() ClientOption {
	return func(client *KeelHTTPClient) error {
		if client.Client == nil {
			client.Client = &http.Client{Timeout: 30 * time.Second}
		}
		return WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
			var nonce [16]byte
			if _, err := rand.Read(nonce[:]); err != nil {
				return err
			}
			req.Header.Set("X-Keel-Nonce", hex.EncodeToString(nonce[:]))
			req.Header.Set("X-Keel-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
			return nil
		})(client)
	}
}
