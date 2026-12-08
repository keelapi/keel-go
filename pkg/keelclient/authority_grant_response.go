package keelclient

import (
	"errors"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

// ErrUnexpectedGrantResponse is returned by Outcome when a grant call's 2xx
// answer does not match its status: 201 must carry a grant (id and edge_id, or grant_id on the dashboard route),
// 202 an enrollment request that is waiting or was applied at once.
var ErrUnexpectedGrantResponse = errors.New("keelclient: unexpected authority grant response")

// Outcome reads a POST /v1/authority/grants answer. Exactly one of grant and
// enrollment is set when err is nil. A 202 whose enrollment was approved
// before keel-api answered has status approved_applied and may carry the new
// grant_id; the agent is then authorized.
func (r *PostAuthorityGrantV1AuthorityGrantsPostResponse) Outcome() (grant *AuthorityGrantResponse, enrollment *AuthorityEnrollmentRequest, err error) {
	switch r.StatusCode() {
	case http.StatusCreated:
		if r.JSON201 != nil && r.JSON201.Id != (openapi_types.UUID{}) && r.JSON201.EdgeId != (openapi_types.UUID{}) {
			return r.JSON201, nil, nil
		}
	case http.StatusAccepted:
		if validEnrollment(r.JSON202) {
			return nil, r.JSON202, nil
		}
	}
	return nil, nil, unexpectedGrantResponse(r.StatusCode())
}

// Outcome reads a dashboard agent-grant answer
// (POST /v1/dashboard/projects/{project_id}/authority/agents/{principal_id}/grant)
// with the same rules as PostAuthorityGrantV1AuthorityGrantsPostResponse.Outcome;
// here the 201 grant is identified by grant_id.
func (r *PostDashboardProjectAuthorityGrantAgentV1DashboardProjectsProjectIdAuthorityAgentsPrincipalIdGrantPostResponse) Outcome() (grant *AuthorityGrantLifecycleResponse, enrollment *AuthorityEnrollmentRequest, err error) {
	switch r.StatusCode() {
	case http.StatusCreated:
		if r.JSON201 != nil && r.JSON201.GrantId != (openapi_types.UUID{}) {
			return r.JSON201, nil, nil
		}
	case http.StatusAccepted:
		if validEnrollment(r.JSON202) {
			return nil, r.JSON202, nil
		}
	}
	return nil, nil, unexpectedGrantResponse(r.StatusCode())
}

func validEnrollment(e *AuthorityEnrollmentRequest) bool {
	if e == nil || e.Id == (openapi_types.UUID{}) || e.AgentPrincipalId == (openapi_types.UUID{}) {
		return false
	}
	return e.Status == AuthorityEnrollmentRequestStatusRequested || e.Status == AuthorityEnrollmentRequestStatusApprovedApplied
}

func unexpectedGrantResponse(status int) error {
	return fmt.Errorf("%w: HTTP %d", ErrUnexpectedGrantResponse, status)
}
