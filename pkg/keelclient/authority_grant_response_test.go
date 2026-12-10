package keelclient

import (
	"context"
	"errors"
	"net/http"
	"testing"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

const (
	v1GrantBody         = `{"id":"7a000000-0000-4000-8000-000000000001","edge_id":"7a000000-0000-4000-8000-000000000004"}`
	grantBody           = `{"grant_id":"7a000000-0000-4000-8000-000000000001","delegate_principal_id":"7a000000-0000-4000-8000-000000000002"}`
	waitingEnrollment   = `{"id":"7a000000-0000-4000-8000-000000000003","status":"requested","agent_principal_id":"7a000000-0000-4000-8000-000000000002"}`
	appliedEnrollment   = `{"id":"7a000000-0000-4000-8000-000000000003","status":"approved_applied","agent_principal_id":"7a000000-0000-4000-8000-000000000002","grant_id":"7a000000-0000-4000-8000-000000000001"}`
	rejectedEnrollment  = `{"id":"7a000000-0000-4000-8000-000000000003","status":"rejected","agent_principal_id":"7a000000-0000-4000-8000-000000000002"}`
	enrollmentWithoutID = `{"status":"requested","agent_principal_id":"7a000000-0000-4000-8000-000000000002"}`
)

type grantCase struct {
	name           string
	status         int
	body           string
	wantGrant      bool
	wantEnrollment bool
}

var grantCases = []grantCase{
	{"201 grant", http.StatusCreated, grantBody, true, false},
	{"202 waiting", http.StatusAccepted, waitingEnrollment, false, true},
	{"202 applied at once", http.StatusAccepted, appliedEnrollment, false, true},
	{"201 empty object", http.StatusCreated, `{}`, false, false},
	{"201 enrollment body", http.StatusCreated, waitingEnrollment, false, false},
	{"202 grant body", http.StatusAccepted, grantBody, false, false},
	{"202 rejected", http.StatusAccepted, rejectedEnrollment, false, false},
	{"202 without id", http.StatusAccepted, enrollmentWithoutID, false, false},
	{"200 grant body", http.StatusOK, grantBody, false, false},
	{"204 no body", http.StatusNoContent, ``, false, false},
}

func checkOutcome[G any](t *testing.T, c grantCase, grant *G, enrollment *AuthorityEnrollmentRequest, err error) {
	t.Helper()
	if c.wantGrant || c.wantEnrollment {
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if (grant != nil) != c.wantGrant || (enrollment != nil) != c.wantEnrollment {
			t.Fatalf("grant set = %v, enrollment set = %v", grant != nil, enrollment != nil)
		}
		return
	}
	if !errors.Is(err, ErrUnexpectedGrantResponse) || grant != nil || enrollment != nil {
		t.Fatalf("want ErrUnexpectedGrantResponse and nothing else, got grant=%v enrollment=%v err=%v", grant != nil, enrollment != nil, err)
	}
}

// The v1 route names its grant "id"; a dashboard lifecycle body (grant_id
// only) is not a v1 grant.
var v1GrantCases = append([]grantCase{
	{"201 v1 grant", http.StatusCreated, v1GrantBody, true, false},
	{"201 lifecycle body", http.StatusCreated, grantBody, false, false},
}, grantCases[1:]...)

func TestAuthorityGrantOutcomeReadsTheBodyByStatus(t *testing.T) {
	for _, c := range v1GrantCases {
		t.Run(c.name, func(t *testing.T) {
			client, err := NewClientWithResponses("https://api.keel.test", WithHTTPClient(managementDoer(t, c.status, c.body, nil)))
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.PostAuthorityGrantV1AuthorityGrantsPostWithResponse(
				context.Background(), &PostAuthorityGrantV1AuthorityGrantsPostParams{}, PostAuthorityGrantV1AuthorityGrantsPostJSONRequestBody{})
			if err != nil {
				t.Fatal(err)
			}
			grant, enrollment, err := response.Outcome()
			checkOutcome(t, c, grant, enrollment, err)
		})
	}
}

func TestDashboardAgentGrantOutcomeReadsTheBodyByStatus(t *testing.T) {
	for _, c := range grantCases {
		t.Run(c.name, func(t *testing.T) {
			client, err := NewClientWithResponses("https://api.keel.test", WithHTTPClient(managementDoer(t, c.status, c.body, nil)))
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.PostDashboardProjectAuthorityGrantAgentV1DashboardProjectsProjectIdAuthorityAgentsPrincipalIdGrantPostWithResponse(
				context.Background(), openapi_types.UUID{1}, openapi_types.UUID{2},
				PostDashboardProjectAuthorityGrantAgentV1DashboardProjectsProjectIdAuthorityAgentsPrincipalIdGrantPostJSONRequestBody{})
			if err != nil {
				t.Fatal(err)
			}
			grant, enrollment, err := response.Outcome()
			checkOutcome(t, c, grant, enrollment, err)
		})
	}
}
