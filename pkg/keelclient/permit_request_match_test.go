package keelclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The cases are shared, byte for byte, with keel-python and keel-sdk-js.
type matchCases struct {
	Cases []struct {
		Name     string          `json:"name"`
		Request  json.RawMessage `json:"request"`
		Response json.RawMessage `json:"response"`
		Mismatch *string         `json:"mismatch"`
	} `json:"cases"`
}

func checkMatch(t *testing.T, err error, mismatch *string) {
	t.Helper()
	if mismatch == nil {
		if err != nil {
			t.Fatalf("a Permit for this request was refused: %v", err)
		}
		return
	}
	var refusal *AuthorizationError
	if !errors.Is(err, ErrPermitMismatch) || !errors.Is(err, ErrNotAuthorized) || !errors.As(err, &refusal) {
		t.Fatalf("got %v, want ErrPermitMismatch", err)
	}
	if refusal.Reason != "permit_request_mismatch" {
		t.Fatalf("Reason = %q", refusal.Reason)
	}
	if refusal.Field != *mismatch {
		t.Fatalf("Field = %q, want %q", refusal.Field, *mismatch)
	}
	if strings.Contains(err.Error(), "cart_") {
		t.Fatalf("the message names a resource id: %v", err)
	}
}

func TestPermitMustMatchTheRequest(t *testing.T) {
	var file matchCases
	readJSON(t, "testdata/permit_request_match_cases.json", &file)
	if len(file.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			checkMatch(t, AuthorizesRequest(c.Response, c.Request), c.Mismatch)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(c.Response)
			}))
			defer server.Close()
			client, err := NewClientWithResponses(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			httpResponse, err := client.ClientInterface.CreatePermitV1PermitsPostWithBody(
				context.Background(), nil, "application/json", strings.NewReader(string(c.Request)))
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(httpResponse.Body)
			if err != nil {
				t.Fatal(err)
			}
			created := &CreatePermitV1PermitsPostResponse{Body: body, HTTPResponse: httpResponse}
			checkMatch(t, created.Authorizes(), c.Mismatch)
		})
	}
}

func TestAuthorizesRefusesWhenTheRequestCannotBeRead(t *testing.T) {
	allow := []byte(`{"decision":"allow","permit_id":"p"}`)
	for name, body := range map[string]func() (io.ReadCloser, error){
		"no GetBody":    nil,
		"GetBody fails": func() (io.ReadCloser, error) { return nil, errors.New("gone") },
		"not JSON":      func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("{")), nil },
	} {
		response := &CreatePermitV1PermitsPostResponse{Body: allow, HTTPResponse: &http.Response{
			StatusCode: http.StatusOK, Request: &http.Request{GetBody: body},
		}}
		if err := response.Authorizes(); !errors.Is(err, ErrNotAuthorized) {
			t.Errorf("%s: Authorizes = %v, want a refusal", name, err)
		}
	}
	if err := AuthorizesRequest(allow, []byte("null")); !errors.Is(err, ErrNotAuthorized) {
		t.Errorf("a request that is not an object: %v, want a refusal", err)
	}
	if err := AuthorizesRequest(allow, nil); !errors.Is(err, ErrNotAuthorized) {
		t.Errorf("no request: %v, want a refusal", err)
	}
	if err := AuthorizesRequest([]byte(`{"decision":"deny"}`), []byte("{}")); !errors.Is(err, ErrDecisionNotAllowed) {
		t.Errorf("deny: %v, want ErrDecisionNotAllowed", err)
	}
}

// A caller that applies the output limit also gets the comparison.
func TestAuthorizesForComparesTheRequest(t *testing.T) {
	request := `{"action":{"name":"a"},"resource":{"type":"t","id":"1"}}`
	answer := func(id string) *CreatePermitV1PermitsPostResponse {
		return &CreatePermitV1PermitsPostResponse{
			Body: []byte(`{"permit_id":"p","decision":"allow","constraints":{"max_output_tokens":9},"resource_attributes_json":{"resource_type":"t","resource_id":"` + id + `"}}`),
			HTTPResponse: &http.Response{StatusCode: http.StatusOK, Request: &http.Request{GetBody: func() (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(request)), nil
			}}},
		}
	}
	caller := PermitCaller{Applies: []string{ConstraintMaxOutputTokens}}
	if err := answer("1").AuthorizesFor(caller); err != nil {
		t.Errorf("the requested Permit: %v", err)
	}
	if err := answer("2").AuthorizesFor(caller); !errors.Is(err, ErrPermitMismatch) {
		t.Errorf("another resource: %v, want ErrPermitMismatch", err)
	}
	caller.Request = []byte(strings.Replace(request, `"1"`, `"2"`, 1))
	if err := answer("2").AuthorizesFor(caller); err != nil {
		t.Errorf("PermitCaller.Request must be used: %v", err)
	}
}
