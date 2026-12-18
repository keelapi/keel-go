package keelclient

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ErrNotAuthorized is matched (errors.Is) by every refusal from
// AuthorizesOnline and the Authorizes methods.
var ErrNotAuthorized = errors.New("keelclient: record does not authorize an online action")

// ErrOfflineObservation means the record is a site enforcer's decision,
// recorded by Keel after the site reconnected (status offline_observed,
// purpose offline_observation, or decision context mode offline). It is
// history: it never authorizes anything online. Send a new online request.
var ErrOfflineObservation = errors.New("keelclient: offline observation is history and never authorizes an online action")

// ErrUnsupportedBindingVersion means the record names a binding version
// outside SupportedBindingVersions.
var ErrUnsupportedBindingVersion = errors.New("keelclient: unsupported Permit binding version")

// ErrUnsupportedDecisionContext means the decision_context block is of an
// unknown version or does not describe an online authorization.
var ErrUnsupportedDecisionContext = errors.New("keelclient: decision context does not describe an online authorization")

// ErrDecisionNotAllowed means the decision is not allow (deny, review,
// throttle, missing or conflicting).
var ErrDecisionNotAllowed = errors.New("keelclient: decision is not allow")

const decisionContextV2 = "keel.permit_decision_context.v2"

// AuthorizationError is the error AuthorizesOnline returns. errors.Is matches
// ErrNotAuthorized and, when set, Kind.
type AuthorizationError struct {
	Kind   error  // one of the Err* values above, or nil
	Field  string // where the refusal was found, such as "status" or "decision_context.mode"
	Detail string
}

func (e *AuthorizationError) Error() string {
	msg := ErrNotAuthorized.Error()
	if e.Kind != nil {
		msg = e.Kind.Error()
	}
	if e.Field != "" {
		msg += ": " + e.Field
	}
	if e.Detail != "" {
		msg += ": " + e.Detail
	}
	return msg
}

func (e *AuthorizationError) Is(target error) bool {
	return target == ErrNotAuthorized || (e.Kind != nil && target == e.Kind)
}

func refuse(kind error, field, detail string) error {
	return &AuthorizationError{Kind: kind, Field: field, Detail: detail}
}

// AuthorizesOnline reports whether a Permit or decision record, as raw JSON,
// says Keel allowed the action online. It returns nil only when:
//
//   - nothing in the record marks it offline: status offline_observed,
//     purpose or record_purpose offline_observation, object or type
//     offline_observation, mode offline, authorizes_online false, or an
//     observed_decision member;
//   - every binding_version is in SupportedBindingVersions;
//   - every decision_context block is either version
//     keel.permit_decision_context.v2 with mode online, record_purpose
//     authorization and status.effective_result allowed, or an older
//     unversioned block with mode online;
//   - at least one decision is present and every decision is allow.
//
// It checks the record itself, its permit, binding, canonical_binding_payload,
// canonical_payload, payload and record members and record.payload, and the
// decision_context at each of those and under their constraints. Anything
// else fails closed. It does not check signatures, expiry, revocation or
// audience: use SignedBinding.Verify and your own checks for those.
//
// Pass the response Body, not a re-marshalled generated model: the models
// drop members the spec does not list.
func AuthorizesOnline(raw []byte) error {
	value, err := decodeStrict(raw)
	if err != nil {
		return refuse(nil, "", "not valid JSON: "+err.Error())
	}
	root, ok := value.(jsonObject)
	if !ok {
		return refuse(nil, "", "record is not a JSON object")
	}

	type node struct {
		path   string
		object jsonObject
	}
	nodes := []node{{"", root}}
	for _, name := range []string{"permit", "binding", "canonical_binding_payload", "canonical_payload", "payload", "record"} {
		if child, ok := objectMember(root, name); ok {
			nodes = append(nodes, node{name, child})
		}
	}
	if record, ok := objectMember(root, "record"); ok {
		if payload, ok := objectMember(record, "payload"); ok {
			nodes = append(nodes, node{"record.payload", payload})
		}
	}

	type context struct {
		path   string
		object jsonObject
	}
	var contexts []context
	for _, n := range nodes {
		if err := checkOfflineMarkers(n.path, n.object); err != nil {
			return err
		}
		for _, at := range []struct {
			parent jsonObject
			path   string
		}{{n.object, join(n.path, "decision_context")}, {constraintsOf(n.object), join(n.path, "constraints.decision_context")}} {
			if at.parent == nil {
				continue
			}
			v, present := at.parent.get("decision_context")
			if !present || v == nil {
				continue
			}
			ctx, ok := v.(jsonObject)
			if !ok {
				return refuse(ErrUnsupportedDecisionContext, at.path, "not an object")
			}
			contexts = append(contexts, context{at.path, ctx})
		}
	}
	// Offline markers inside any context win over every other reason.
	for _, c := range contexts {
		if s, _ := stringMember(c.object, "mode"); s == "offline" {
			return refuse(ErrOfflineObservation, c.path+".mode", "offline")
		}
		if s, _ := stringMember(c.object, "record_purpose"); s == "offline_observation" {
			return refuse(ErrOfflineObservation, c.path+".record_purpose", s)
		}
	}

	for _, n := range nodes {
		v, present := n.object.get("binding_version")
		if !present || v == nil {
			continue
		}
		s, ok := v.(string)
		if !ok || !IsSupportedBindingVersion(s) {
			return refuse(ErrUnsupportedBindingVersion, join(n.path, "binding_version"), fmt.Sprint(v))
		}
	}

	for _, c := range contexts {
		if err := checkOnlineContext(c.path, c.object); err != nil {
			return err
		}
	}

	decisions := 0
	for _, n := range nodes {
		v, present := n.object.get("decision")
		if !present {
			continue
		}
		decisions++
		if s, ok := v.(string); !ok || s != "allow" {
			return refuse(ErrDecisionNotAllowed, join(n.path, "decision"), fmt.Sprint(v))
		}
	}
	if decisions == 0 {
		return refuse(ErrDecisionNotAllowed, "decision", "missing")
	}
	return nil
}

func checkOfflineMarkers(path string, object jsonObject) error {
	markers := []struct{ name, value string }{
		{"status", "offline_observed"},
		{"purpose", "offline_observation"},
		{"record_purpose", "offline_observation"},
		{"object", "offline_observation"},
		{"mode", "offline"},
	}
	for _, m := range markers {
		if s, _ := stringMember(object, m.name); s == m.value {
			return refuse(ErrOfflineObservation, join(path, m.name), s)
		}
	}
	if s, _ := stringMember(object, "type"); strings.HasPrefix(s, "keel.offline_observation") {
		return refuse(ErrOfflineObservation, join(path, "type"), s)
	}
	if v, ok := object.get("authorizes_online"); ok && v != true {
		return refuse(ErrOfflineObservation, join(path, "authorizes_online"), fmt.Sprint(v))
	}
	if _, ok := object.get("observed_decision"); ok {
		return refuse(ErrOfflineObservation, join(path, "observed_decision"), "present")
	}
	return nil
}

func checkOnlineContext(path string, ctx jsonObject) error {
	mode, _ := stringMember(ctx, "mode")
	if mode != "online" {
		return refuse(ErrUnsupportedDecisionContext, path+".mode", fmt.Sprintf("%q", mode))
	}
	version, present := ctx.get("context_version")
	if !present {
		// Older unversioned block ({mode, approval, deployment}); mode is online.
		return nil
	}
	if version != decisionContextV2 {
		return refuse(ErrUnsupportedDecisionContext, path+".context_version", fmt.Sprint(version))
	}
	if s, _ := stringMember(ctx, "record_purpose"); s != "authorization" {
		return refuse(ErrUnsupportedDecisionContext, path+".record_purpose", fmt.Sprintf("%q", s))
	}
	status, _ := objectMember(ctx, "status")
	if s, _ := stringMember(status, "effective_result"); s != "allowed" {
		return refuse(ErrDecisionNotAllowed, path+".status.effective_result", fmt.Sprintf("%q", s))
	}
	return nil
}

func objectMember(object jsonObject, name string) (jsonObject, bool) {
	v, ok := object.get(name)
	if !ok {
		return nil, false
	}
	child, ok := v.(jsonObject)
	return child, ok
}

func stringMember(object jsonObject, name string) (string, bool) {
	v, ok := object.get(name)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func constraintsOf(object jsonObject) jsonObject {
	c, _ := objectMember(object, "constraints")
	return c
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func authorizesResponse(status, want int, body []byte) error {
	if status != want {
		return refuse(nil, "", fmt.Sprintf("HTTP %d", status))
	}
	return AuthorizesOnline(body)
}

// Authorizes returns nil only when this answer is an online Permit that
// allows the action; see AuthorizesOnline.
func (r *CreatePermitV1PermitsPostResponse) Authorizes() error {
	return authorizesResponse(r.StatusCode(), http.StatusOK, r.Body)
}

// Authorizes returns nil only when this answer is an online Permit that
// allows the action; see AuthorizesOnline.
func (r *CreateActionPermitV1SessionsSessionIdActionPermitsPostResponse) Authorizes() error {
	return authorizesResponse(r.StatusCode(), http.StatusCreated, r.Body)
}

// Authorizes returns nil only when this answer is an online Permit that
// allows the action; see AuthorizesOnline.
func (r *CreateSuccessorPermitV1PermitsPermitIdSuccessorPostResponse) Authorizes() error {
	return authorizesResponse(r.StatusCode(), http.StatusOK, r.Body)
}

// Authorizes returns nil only when the attested Permit is an online Permit
// that allows the action; see AuthorizesOnline.
func (r *CreatePermitAttestationV1PermitsPermitIdAttestPostResponse) Authorizes() error {
	return authorizesResponse(r.StatusCode(), http.StatusOK, r.Body)
}

// Authorizes returns nil only when the attested Permit is an online Permit
// that allows the action; see AuthorizesOnline.
func (r *CreateDashboardProjectPermitAttestationV1DashboardProjectsProjectIdPermitsPermitIdAttestPostResponse) Authorizes() error {
	return authorizesResponse(r.StatusCode(), http.StatusOK, r.Body)
}
