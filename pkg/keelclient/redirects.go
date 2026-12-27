package keelclient

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrRedirectRefused means the server answered a request with a redirect. The
// client never follows one: a redirect could carry the API key, and the request
// body, to another host. Set the server URL to the address Keel answers on.
var ErrRedirectRefused = errors.New("keelclient: the server answered with a redirect, which this client does not follow")

// send performs every generated request (cmd/finish-client). It works on a copy
// of the caller's *http.Client, so that client keeps its own redirect policy
// for other uses. Another HttpRequestDoer must itself not follow redirects.
func (c *KeelHTTPClient) send(req *http.Request) (*http.Response, error) {
	doer := c.Client
	if client, ok := doer.(*http.Client); ok && client != nil {
		noRedirects := *client
		noRedirects.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		doer = &noRedirects
	}
	resp, err := doer.Do(req)
	if err == nil && resp != nil && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if resp.Body != nil {
			resp.Body.Close()
		}
		return nil, fmt.Errorf("%w (HTTP %d)", ErrRedirectRefused, resp.StatusCode)
	}
	return resp, err
}
