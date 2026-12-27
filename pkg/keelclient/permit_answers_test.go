package keelclient

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The shared Permit answers: keel-sdk (Python), keel-sdk-js and keel-go must
// decide each of them the same way. The file is byte-identical in all three,
// and the same digest is asserted there.
const (
	permitAnswersPath   = "testdata/permit_answers_v1.json"
	permitAnswersSHA256 = "5488189710d57c02881d64ed3f64de29875caba6bf757d3eb2b35e3b99eb3996"
)

func TestSharedPermitAnswers(t *testing.T) {
	file, err := os.ReadFile(permitAnswersPath)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(file); hex.EncodeToString(sum[:]) != permitAnswersSHA256 {
		t.Fatalf("%s changed: sha256 %x", permitAnswersPath, sum)
	}
	var doc struct {
		Now     time.Time `json:"now"`
		Vectors []struct {
			ID     string          `json:"id"`
			Why    string          `json:"why"`
			Record json.RawMessage `json:"record"`
			Raw    *string         `json:"raw"`
			Caller struct {
				Model     string   `json:"model"`
				ProjectID string   `json:"project_id"`
				Applies   []string `json:"applies"`
			} `json:"caller"`
			Authorized bool    `json:"authorized"`
			Reason     *string `json:"reason"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(file, &doc); err != nil {
		t.Fatal(err)
	}
	setClock(t, doc.Now)
	if len(doc.Vectors) < 200 {
		t.Fatalf("only %d answers", len(doc.Vectors))
	}
	for _, v := range doc.Vectors {
		t.Run(v.ID, func(t *testing.T) {
			raw := []byte(v.Record)
			if v.Raw != nil {
				raw = []byte(*v.Raw)
			}
			caller := PermitCaller{Model: v.Caller.Model, ProjectID: v.Caller.ProjectID, Applies: v.Caller.Applies}
			err := AuthorizesOnlineFor(raw, caller)
			if (err == nil) != v.Authorized {
				t.Fatalf("%s: got %v, want authorized %v", v.Why, err, v.Authorized)
			}
			if err != nil {
				var refusal *AuthorizationError
				if !errors.As(err, &refusal) || refusal.Reason != *v.Reason || !errors.Is(err, ErrNotAuthorized) {
					t.Fatalf("%s: got %v (%+v), want %s", v.Why, err, refusal, *v.Reason)
				}
			}
			// The create answer's methods decide the same way.
			answer := &CreatePermitV1PermitsPostResponse{Body: raw, HTTPResponse: &http.Response{StatusCode: http.StatusOK}}
			if got := answer.AuthorizesFor(caller); (got == nil) != v.Authorized {
				t.Fatalf("AuthorizesFor = %v", got)
			}
		})
	}
}

func TestMaxOutputTokens(t *testing.T) {
	limit, ok, err := MaxOutputTokens([]byte(`{"constraints":{"max_output_tokens":256},"canonical_payload":{"constraints":{"max_output_tokens":100}}}`))
	if limit != 100 || !ok || err != nil {
		t.Fatalf("got %d %v %v, want the lower limit", limit, ok, err)
	}
	if _, ok, err := MaxOutputTokens([]byte(`{"constraints":{}}`)); ok || err != nil {
		t.Fatalf("no limit: %v %v", ok, err)
	}
	if _, _, err := MaxOutputTokens([]byte(`{"constraints":{"max_output_tokens":"1"}}`)); !errors.Is(err, ErrConstraintNotApplied) {
		t.Fatalf("a string limit: %v", err)
	}
	if err := AuthorizesOnlineFor([]byte(`{"permit_id":"p","decision":"allow"}`), PermitCaller{Applies: []string{"region"}}); !errors.Is(err, ErrConstraintNotApplied) {
		t.Fatalf("an unknown name in Applies: %v", err)
	}
}

func setClock(t *testing.T, to time.Time) {
	t.Helper()
	now = func() time.Time { return to }
	t.Cleanup(func() { now = time.Now })
}

// Authorizes knows the project from the request it answers.
func TestAuthorizesReadsTheProjectFromTheRequest(t *testing.T) {
	const asked, other = "0b0b0b0b-4444-4c4c-8d8d-999900001111", "0b0b0b0b-4444-4c4c-8d8d-999900002222"
	var answered string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answered))
	}))
	defer server.Close()
	client, err := NewClientWithResponses(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, project string
		want          error
	}{
		{"same", `"` + asked + `"`, nil},
		{"other", `"` + other + `"`, ErrProjectMismatch},
		{"none", `null`, ErrMalformedRecord},
	} {
		t.Run(c.name, func(t *testing.T) {
			answered = `{"permit_id":"7d3f1b1e-3c1a-4f0e-9b58-2f6f0b6f7a10","decision":"allow","project_id":` + c.project + `}`
			created, err := client.CreatePermitV1PermitsPostWithBodyWithResponse(t.Context(), nil, "application/json", strings.NewReader(`{"project_id":"`+asked+`"}`))
			if err != nil {
				t.Fatal(err)
			}
			attested, err := client.CreateDashboardProjectPermitAttestationV1DashboardProjectsProjectIdPermitsPermitIdAttestPostWithBodyWithResponse(t.Context(), asked, "p", "application/json", strings.NewReader(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			for name, got := range map[string]error{"create": created.Authorizes(), "attest": attested.Authorizes()} {
				if (got == nil) != (c.want == nil) || (c.want != nil && !errors.Is(got, c.want)) {
					t.Fatalf("%s: Authorizes = %v, want %v", name, got, c.want)
				}
			}
		})
	}
}
