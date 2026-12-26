package keelclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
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

// ErrMalformedRecord means the record cannot be read as one Permit answer: it
// is not one JSON object, repeats a member name, names no Permit, or has a
// nested record or constraints that are not objects.
var ErrMalformedRecord = errors.New("keelclient: Permit record is malformed")

// ErrNotExecutable means the Permit's status is not one that may run, or the
// record is a dry run or carries a blocking outcome.
var ErrNotExecutable = errors.New("keelclient: Permit is not executable")

// ErrPermitExpired means the Permit's expires_at has passed.
var ErrPermitExpired = errors.New("keelclient: Permit has expired")

// ErrProjectMismatch means the Permit is for another project than the one the
// caller asked for.
var ErrProjectMismatch = errors.New("keelclient: Permit is for another project")

// ErrApprovalOutstanding means the Permit needs a signed approval that Keel
// does not say it verified (approvals_satisfied).
var ErrApprovalOutstanding = errors.New("keelclient: Permit is waiting for a signed approval")

// ErrConstraintNotApplied means the Permit carries a constraint that Keel did
// not apply itself and the caller does not say it applies.
var ErrConstraintNotApplied = errors.New("keelclient: Permit carries a constraint nobody applies")

// ErrPermitMismatch means the Permit is for another action or resource than
// the request. Keel answers a repeated idempotency key with the Permit it
// issued before: use a new idempotency key for each new request.
var ErrPermitMismatch = errors.New("keelclient: Permit is for another action or resource than the request")

const decisionContextV2 = "keel.permit_decision_context.v2"

// clockTolerance is how far the local clock may run ahead of Keel's before a
// Permit that is still valid is refused. A Permit is refused from expires_at
// plus this.
const clockTolerance = 30 * time.Second

// now is the local clock; tests replace it.
var now = time.Now

// Constraints a caller can name in PermitCaller.Applies.
const (
	ConstraintMaxOutputTokens = "max_output_tokens"
	ConstraintAllowedModels   = "allowed_models"
	ConstraintUsageLimits     = "usage_limits"
)

// PermitCaller says what the caller does about the constraints an allow may
// carry. The zero value applies none.
type PermitCaller struct {
	// Model is the model the caller is about to call. It is checked against
	// allowed_models.
	Model string
	// ProjectID is the project the caller asked for. The Permit must be for it.
	// Authorizes and AuthorizesFor read it from the request they answer when
	// it is empty here.
	ProjectID string
	// Request is the JSON body the caller sent to POST /v1/permits. When it is
	// not nil, the Permit must be for that action name, resource type and
	// resource id, or the error matches ErrPermitMismatch and its Field is
	// action.name, resource.type or resource.id.
	//
	// What the Permit is for is read from metadata.action,
	// authorization_evidence, resource_attributes_json and
	// exact_request_review. Every statement that is present must equal the
	// request exactly; one that is not a string is refused. A member that is
	// missing or null states nothing. Keel leaves some out (the evidence of an
	// unsigned Permit, the review of a Permit nobody reviewed), so a Permit
	// that states no target is judged by the other checks alone.
	//
	// Authorizes and AuthorizesFor on the create and successor answers read it
	// from the request they answer when it is nil here.
	Request []byte
	// Applies names the constraints the caller's own code applies to the call.
	// With ConstraintMaxOutputTokens, limit the call to MaxOutputTokens(raw).
	Applies []string
}

func (c PermitCaller) applies(name string) bool { return slices.Contains(c.Applies, name) }

// Reason codes, the same in keel-sdk (Python) and keel-sdk-js.
const (
	reasonOffline           = "offline_observation_not_authority"
	reasonBinding           = "binding_version_unsupported"
	reasonContextInvalid    = "decision_context_invalid"
	reasonContextMismatch   = "decision_context_mismatch"
	reasonDecision          = "decision_not_allow"
	reasonDecisionConflict  = "decision_conflict"
	reasonMalformed         = "record_malformed"
	reasonNotExecutable     = "permit_not_executable"
	reasonExpired           = "permit_expired"
	reasonProject           = "project_mismatch"
	reasonRequest           = "permit_request_mismatch"
	reasonApproval          = "approval_outstanding"
	reasonConstraint        = "constraint_not_applied"
	maxPermitDepth          = 4
	maxSafeInteger          = 1<<53 - 1
	registeredKeyConstraint = "registered_key_counter_signature"
)

// nestedRecords are the members that may hold a decision record.
var nestedRecords = []string{"canonical_payload", "canonical_binding_payload", "record", "payload", "permit", "binding"}
var constraintMembers = []string{"constraints", "constraints_json"}

// The member of approvals_satisfied that answers each approval flag.
var approvalForFlag = map[string]string{
	"requires_operator_approval": "operator_approval",
	"requires_distinct_approver": "distinct_approver",
	"requires_counter_signature": "counter_signature",
	registeredKeyConstraint:      "counter_signature",
}
var approvalFlags = []string{"requires_operator_approval", "requires_distinct_approver", "requires_counter_signature"}

// Online approvals of the older unversioned decision context that allow.
var v1AllowApprovals = []string{"within_policy", "keel_review", "keel_review_sheet", "keel_dashboard"}

// Constraint members that ask nothing of the caller: Keel applied them when it
// issued the Permit, or they are signed evidence of how it decided.
// decision_context and the approval members are checked on their own.
var keelAppliedConstraints = append([]string{
	"schema_version", "permit_lifetime", "permit_target", "permit_subject", "identity_assurance", "work",
	"positive_authority_v1", "mcp_review_resume_v1", "mcp_decision_inputs_v1", "native_decision_inputs_v1",
	"mcp_action_mapping_evidence_v1", "mcp_classification_basis_v1", "offline_report_digest",
	"decision_context", registeredKeyConstraint,
}, approvalFlags...)

var uuidDigits = regexp.MustCompile(`^[0-9a-f]{32}$`)
var dateTime = regexp.MustCompile(`^[1-9][0-9]{3}-[0-9]{2}-[0-9]{2}T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

var modelSnapshotSuffix = regexp.MustCompile(`-(?:latest|[0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{8})$`)

// AuthorizationError is the error AuthorizesOnline returns. errors.Is matches
// ErrNotAuthorized and, when set, Kind.
type AuthorizationError struct {
	Kind   error  // one of the Err* values above, or nil
	Reason string // reason code, the same as in Keel's other SDKs; "" for an HTTP status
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

func refuse(kind error, reason, field, detail string) error {
	return &AuthorizationError{Kind: kind, Reason: reason, Field: field, Detail: detail}
}

// AuthorizesOnline reports whether a Permit or decision record, as raw JSON,
// says Keel allowed the action online and leaves the caller nothing to apply.
// It is AuthorizesOnlineFor with the zero PermitCaller.
func AuthorizesOnline(raw []byte) error { return AuthorizesOnlineFor(raw, PermitCaller{}) }

// AuthorizesOnlineFor reports whether a Permit or decision record, as raw
// JSON, says Keel allowed the action online. It returns nil only when:
//
//   - nothing in the record marks it offline: status offline_observed,
//     purpose or record_purpose offline_observation, object or type
//     offline_observation, mode offline, authorizes_online other than true,
//     or an observed_decision member;
//   - every binding_version is in SupportedBindingVersions, and a v10 record
//     has its decision_context;
//   - every decision_context block is either version
//     keel.permit_decision_context.v2 with mode online, record_purpose
//     authorization and status.effective_result allowed, or an older
//     unversioned block with mode online and an approval that allows;
//   - the record's own decision is allow, and so is every nested one;
//   - the record names its Permit, its status is absent, evaluated or
//     attested, and it is not a dry run;
//   - it is for caller.ProjectID, when that is set, and for caller.Request;
//   - it has not expired. A Permit without expires_at has no expiry. An
//     expired one is accepted for 30 seconds more, in case the local clock is
//     ahead of Keel's. Keel's own issued_at is taken as the time when the
//     local clock is behind it;
//   - Keel says it verified every signature the Permit requires: true for
//     each in approvals_satisfied. A signature shown in the record, a review
//     status, or a record without that field (a list, or an older Keel) does
//     not count;
//   - every constraint is one Keel applied itself or one caller applies.
//
// It checks the record itself and the permit, binding,
// canonical_binding_payload, canonical_payload, payload and record members
// below it. Anything else fails closed. It does not check the binding
// signature, revocation or audience: use SignedBinding.Verify and your own
// checks for those. Call it just before you act: a Permit may expire while you
// wait.
//
// Without caller.Request it cannot tell what the Permit was asked for.
//
// Pass the response Body, not a re-marshalled generated model: the models
// drop members the spec does not list.
func AuthorizesOnlineFor(raw []byte, caller PermitCaller) error {
	for _, name := range caller.Applies {
		if name != ConstraintMaxOutputTokens && name != ConstraintAllowedModels && name != ConstraintUsageLimits {
			return refuse(ErrConstraintNotApplied, reasonConstraint, "PermitCaller.Applies", fmt.Sprintf("unknown constraint %q", name))
		}
	}
	root, err := parsePermitRecord(raw)
	if err != nil {
		return err
	}
	nodes := permitNodes(root, "", 0)

	// Offline markers win over every other reason.
	for _, n := range nodes {
		if err := checkOfflineMarkers(n.path, n.object); err != nil {
			return err
		}
	}
	for _, n := range nodes {
		if err := checkBindingVersion(n); err != nil {
			return err
		}
	}

	if v, _ := root.get("decision"); v != "allow" {
		return refuse(ErrDecisionNotAllowed, reasonDecision, "decision", describe(v))
	}
	for _, n := range nodes[1:] {
		if v, present := n.object.get("decision"); present && v != "allow" {
			return refuse(ErrDecisionNotAllowed, reasonDecisionConflict, join(n.path, "decision"), describe(v))
		}
	}

	if permitID(root) == "" {
		return refuse(ErrMalformedRecord, reasonMalformed, "permit_id", "missing")
	}
	if err := checkPermitShape(root, "", 0); err != nil {
		return err
	}
	for _, n := range nodes {
		if err := checkExecutable(n); err != nil {
			return err
		}
	}
	for _, n := range nodes {
		for _, c := range decisionContexts(n) {
			if err := checkContextAllows(c.path, c.value.(jsonObject)); err != nil {
				return err
			}
		}
	}

	if caller.ProjectID != "" {
		if err := checkProject(nodes, caller.ProjectID); err != nil {
			return err
		}
	}
	if caller.Request != nil {
		if err := checkRequest(root, caller.Request); err != nil {
			return err
		}
	}
	if err := checkExpiry(nodes); err != nil {
		return err
	}

	constraints, err := permitConstraints(nodes)
	if err != nil {
		return err
	}
	if err := checkApprovals(root, nodes, constraints); err != nil {
		return err
	}
	for _, c := range constraints {
		if err := checkConstraints(c, caller); err != nil {
			return err
		}
	}
	return nil
}

// MaxOutputTokens returns the output-token limit a Permit record carries, and
// whether it carries one. When the record and a nested signed payload both
// carry one, it returns the lower. A limit that is not a positive whole number
// is an error (ErrConstraintNotApplied).
func MaxOutputTokens(raw []byte) (limit int64, ok bool, err error) {
	root, err := parsePermitRecord(raw)
	if err != nil {
		return 0, false, err
	}
	constraints, err := permitConstraints(permitNodes(root, "", 0))
	if err != nil {
		return 0, false, err
	}
	for _, c := range constraints {
		v, present := c.object.get(ConstraintMaxOutputTokens)
		if !present {
			continue
		}
		n, whole := wholeNumber(v)
		if !whole {
			return 0, false, refuse(ErrConstraintNotApplied, reasonConstraint, join(c.path, ConstraintMaxOutputTokens), describe(v))
		}
		if !ok || n < limit {
			limit, ok = n, true
		}
	}
	return limit, ok, nil
}

type permitNode struct {
	path   string
	object jsonObject
}

type permitValue struct {
	path  string
	value any
}

func parsePermitRecord(raw []byte) (jsonObject, error) {
	value, err := decodeStrict(raw)
	if err != nil {
		return nil, refuse(ErrMalformedRecord, reasonMalformed, "", "not valid JSON: "+err.Error())
	}
	root, ok := value.(jsonObject)
	if !ok {
		return nil, refuse(ErrMalformedRecord, reasonMalformed, "", "record is not a JSON object")
	}
	return root, nil
}

func permitNodes(object jsonObject, path string, depth int) []permitNode {
	nodes := []permitNode{{path, object}}
	if depth >= maxPermitDepth {
		return nodes
	}
	for _, name := range nestedRecords {
		if child, ok := objectMember(object, name); ok {
			nodes = append(nodes, permitNodes(child, join(path, name), depth+1)...)
		}
	}
	return nodes
}

func checkPermitShape(object jsonObject, path string, depth int) error {
	for _, name := range nestedRecords {
		v, _ := object.get(name)
		if v == nil {
			continue
		}
		child, ok := v.(jsonObject)
		if !ok || depth >= maxPermitDepth {
			return refuse(ErrMalformedRecord, reasonMalformed, join(path, name), "not a record this client can read")
		}
		if err := checkPermitShape(child, join(path, name), depth+1); err != nil {
			return err
		}
	}
	return nil
}

func permitID(root jsonObject) string {
	v, _ := root.get("permit_id")
	if v == nil {
		v, _ = root.get("id")
	}
	s, _ := v.(string)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

func checkBindingVersion(n permitNode) error {
	version, _ := n.object.get("binding_version")
	if version != nil {
		s, ok := version.(string)
		if !ok || !IsSupportedBindingVersion(s) {
			return refuse(ErrUnsupportedBindingVersion, reasonBinding, join(n.path, "binding_version"), describe(version))
		}
	}
	if version == "v10" {
		// An action Permit answer names v10 at the top and keeps the context in
		// its canonical_binding_payload; that context is checked at its own node.
		context, _ := n.object.get("decision_context")
		if context == nil {
			signed, _ := objectMember(n.object, "canonical_binding_payload")
			context, _ = signed.get("decision_context")
		}
		if context == nil {
			return refuse(ErrUnsupportedDecisionContext, reasonContextInvalid, join(n.path, "decision_context"), "missing on a v10 Permit")
		}
	}
	for _, c := range decisionContexts(n) {
		ctx, ok := c.value.(jsonObject)
		if !ok {
			return refuse(ErrUnsupportedDecisionContext, reasonContextInvalid, c.path, "not an object")
		}
		if err := checkOnlineContext(c.path, ctx); err != nil {
			return err
		}
	}
	return nil
}

// decisionContexts returns the node's decision_context and the one older
// Permits keep in their constraints.
func decisionContexts(n permitNode) []permitValue {
	var found []permitValue
	add := func(object jsonObject, path string) {
		if v, _ := object.get("decision_context"); v != nil {
			found = append(found, permitValue{join(path, "decision_context"), v})
		}
	}
	add(n.object, n.path)
	for _, name := range constraintMembers {
		if c, ok := objectMember(n.object, name); ok {
			add(c, join(n.path, name))
		}
	}
	return found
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
			return refuse(ErrOfflineObservation, reasonOffline, join(path, m.name), s)
		}
	}
	if s, _ := stringMember(object, "type"); strings.HasPrefix(s, "keel.offline_observation") {
		return refuse(ErrOfflineObservation, reasonOffline, join(path, "type"), s)
	}
	if v, ok := object.get("authorizes_online"); ok && v != true {
		return refuse(ErrOfflineObservation, reasonOffline, join(path, "authorizes_online"), describe(v))
	}
	if _, ok := object.get("observed_decision"); ok {
		return refuse(ErrOfflineObservation, reasonOffline, join(path, "observed_decision"), "present")
	}
	for _, c := range decisionContexts(permitNode{path, object}) {
		ctx, _ := c.value.(jsonObject)
		if s, _ := stringMember(ctx, "mode"); s == "offline" {
			return refuse(ErrOfflineObservation, reasonOffline, c.path+".mode", s)
		}
		if s, _ := stringMember(ctx, "record_purpose"); s == "offline_observation" {
			return refuse(ErrOfflineObservation, reasonOffline, c.path+".record_purpose", s)
		}
	}
	return nil
}

func checkOnlineContext(path string, ctx jsonObject) error {
	if mode, _ := ctx.get("mode"); mode != "online" {
		return refuse(ErrUnsupportedDecisionContext, reasonContextInvalid, path+".mode", describe(mode))
	}
	version, present := ctx.get("context_version")
	if !present {
		// Older unversioned block ({mode, approval, deployment}).
		return nil
	}
	if version != decisionContextV2 {
		return refuse(ErrUnsupportedDecisionContext, reasonContextInvalid, path+".context_version", describe(version))
	}
	if v, _ := ctx.get("record_purpose"); v != "authorization" {
		return refuse(ErrUnsupportedDecisionContext, reasonContextInvalid, path+".record_purpose", describe(v))
	}
	return nil
}

func checkContextAllows(path string, ctx jsonObject) error {
	if _, versioned := ctx.get("context_version"); !versioned {
		if s, _ := stringMember(ctx, "approval"); !slices.Contains(v1AllowApprovals, s) {
			return refuse(ErrDecisionNotAllowed, reasonContextMismatch, path+".approval", fmt.Sprintf("%q", s))
		}
		return nil
	}
	status, _ := objectMember(ctx, "status")
	if v, _ := status.get("effective_result"); v != "allowed" {
		return refuse(ErrDecisionNotAllowed, reasonContextMismatch, path+".status.effective_result", describe(v))
	}
	return nil
}

func checkExecutable(n permitNode) error {
	for _, name := range []string{"dry_run", "is_dry_run"} {
		if v, _ := n.object.get(name); v != nil && v != false {
			return refuse(ErrNotExecutable, reasonNotExecutable, join(n.path, name), describe(v))
		}
	}
	if n.path != "" && n.path != "permit" && !strings.HasSuffix(n.path, ".permit") {
		return nil
	}
	// A missing or null status is "evaluated".
	if v, _ := n.object.get("status"); v != nil && v != "evaluated" && v != "attested" {
		return refuse(ErrNotExecutable, reasonNotExecutable, join(n.path, "status"), describe(v))
	}
	if v, _ := n.object.get("blocking_outcome"); v != nil {
		return refuse(ErrNotExecutable, reasonNotExecutable, join(n.path, "blocking_outcome"), "present")
	}
	return nil
}

func checkProject(nodes []permitNode, projectID string) error {
	for _, n := range nodes {
		v, _ := n.object.get("project_id")
		if _, ok := v.(string); !ok && (v != nil || n.path == "") {
			return refuse(ErrMalformedRecord, reasonMalformed, join(n.path, "project_id"), describe(v))
		}
	}
	for _, n := range nodes {
		if named, ok := stringMember(n.object, "project_id"); ok && projectKey(named) != projectKey(projectID) {
			return refuse(ErrProjectMismatch, reasonProject, join(n.path, "project_id"), fmt.Sprintf("%q, not %q", named, projectID))
		}
	}
	return nil
}

// projectKey returns a UUID in one spelling, and any other name as it is.
func projectKey(projectID string) string {
	key := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(projectID)), "-", "")
	if uuidDigits.MatchString(key) {
		return key
	}
	return projectID
}

func checkExpiry(nodes []permitNode) error {
	current := now().Add(-clockTolerance)
	// Keel issued the Permit at issued_at, so it cannot be earlier than that now.
	if err := eachTime(nodes, "issued_at", func(_ string, issued time.Time) error {
		if issued.After(current) {
			current = issued
		}
		return nil
	}); err != nil {
		return err
	}
	return eachTime(nodes, "expires_at", func(field string, expires time.Time) error {
		if !current.Before(expires) {
			return refuse(ErrPermitExpired, reasonExpired, field, expires.Format(time.RFC3339)+"; ask Keel for a new one")
		}
		return nil
	})
}

func eachTime(nodes []permitNode, name string, visit func(field string, t time.Time) error) error {
	for _, n := range nodes {
		v, _ := n.object.get(name)
		if v == nil {
			continue
		}
		s, _ := v.(string)
		t, err := time.Parse(time.RFC3339, s)
		if err != nil || !dateTime.MatchString(s) {
			return refuse(ErrMalformedRecord, reasonMalformed, join(n.path, name), "not a date and time with an offset: "+describe(v))
		}
		if err := visit(join(n.path, name), t); err != nil {
			return err
		}
	}
	return nil
}

func permitConstraints(nodes []permitNode) ([]permitNode, error) {
	var found []permitNode
	for _, n := range nodes {
		for _, name := range constraintMembers {
			v, _ := n.object.get(name)
			if v == nil {
				continue
			}
			object, ok := v.(jsonObject)
			if !ok {
				return nil, refuse(ErrMalformedRecord, reasonMalformed, join(n.path, name), "not an object")
			}
			found = append(found, permitNode{join(n.path, name), object})
		}
	}
	return found, nil
}

// checkApprovals counts only a literal true, and only in the answer itself.
// Nothing Keel reports as unverified may run, whether or not a flag asks for it.
func checkApprovals(root jsonObject, nodes, constraints []permitNode) error {
	outstanding := func(field string) error {
		return refuse(ErrApprovalOutstanding, reasonApproval, field, "Keel does not say it verified a signature; have it signed, then ask Keel again")
	}
	for _, n := range nodes {
		value, _ := n.object.get("approvals_satisfied")
		if value == nil {
			continue
		}
		field := join(n.path, "approvals_satisfied")
		reported, ok := value.(jsonObject)
		if !ok {
			return outstanding(field)
		}
		for _, m := range reported {
			if m.value != true {
				return outstanding(join(field, m.name))
			}
		}
	}

	satisfied, _ := objectMember(root, "approvals_satisfied")
	verified := func(flag string) bool {
		v, _ := satisfied.get(approvalForFlag[flag])
		return v == true
	}
	for _, n := range slices.Concat(nodes, constraints) {
		for _, flag := range approvalFlags {
			// Anything but absent, null or false counts as set.
			if v, _ := n.object.get(flag); v != nil && v != false && !verified(flag) {
				return outstanding(join(n.path, flag))
			}
		}
	}
	for _, c := range constraints {
		if _, present := c.object.get(registeredKeyConstraint); present && !verified(registeredKeyConstraint) {
			return outstanding(join(c.path, registeredKeyConstraint))
		}
	}
	return nil
}

func checkConstraints(c permitNode, caller PermitCaller) error {
	stop := func(name, detail string) error {
		return refuse(ErrConstraintNotApplied, reasonConstraint, join(c.path, name), detail)
	}
	for _, m := range c.object {
		if slices.Contains(keelAppliedConstraints, m.name) {
			continue
		}
		switch m.name {
		case ConstraintMaxOutputTokens:
			if _, ok := wholeNumber(m.value); !ok {
				return stop(m.name, "not a usable limit: "+describe(m.value))
			}
			if !caller.applies(m.name) {
				return stop(m.name, "the caller does not say it applies this limit")
			}
		case ConstraintAllowedModels:
			models, ok := modelNames(m.value)
			if !ok {
				return stop(m.name, "not a list of model names")
			}
			if caller.Model != "" {
				if !slices.ContainsFunc(models, func(allowed string) bool { return sameModel(caller.Model, allowed) }) {
					return stop(m.name, fmt.Sprintf("%q is not one of %q", caller.Model, models))
				}
			} else if !caller.applies(m.name) {
				return stop(m.name, "the caller does not say which model it calls")
			}
		case ConstraintUsageLimits:
			limits, ok := m.value.(jsonObject)
			if !ok {
				return stop(m.name, "not an object")
			}
			for _, limit := range limits {
				if limit.value == nil || limit.name == "count_mode" {
					continue
				}
				if _, whole := wholeNumber(limit.value); limit.name == "max_calls" && whole {
					continue
				}
				if (limit.name == "max_tokens" || limit.name == "estimated_cost_ceiling") && caller.applies(m.name) {
					continue
				}
				return stop(m.name+"."+limit.name, describe(limit.value))
			}
		default:
			return stop(m.name, "this client does not know this constraint")
		}
	}
	return nil
}

func modelNames(v any) ([]string, bool) {
	items, _ := v.([]any)
	var names []string
	for _, item := range items {
		s, ok := item.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return nil, false
		}
		names = append(names, s)
	}
	return names, len(names) > 0
}

func sameModel(called, allowed string) bool {
	normalize := func(name string) string {
		return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "models/")
	}
	a, b := normalize(called), normalize(allowed)
	return a != "" && (a == b ||
		modelSnapshotSuffix.ReplaceAllString(a, "") == b ||
		a == modelSnapshotSuffix.ReplaceAllString(b, ""))
}

// wholeNumber reads a positive whole number. 256.0 is 256.
func wholeNumber(v any) (int64, bool) {
	number, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := number.Float64()
	if err != nil || f != math.Trunc(f) || f < 1 || f > maxSafeInteger {
		return 0, false
	}
	return int64(f), true
}

// describe prints a decoded JSON value for an error message.
func describe(v any) string {
	switch t := v.(type) {
	case nil:
		return "missing or null"
	case string:
		return fmt.Sprintf("%q", t)
	case jsonObject:
		return "an object"
	default:
		return fmt.Sprint(t)
	}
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

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// AuthorizesRequest is AuthorizesOnline for a Permit you asked for: response
// is the body Keel answered and request the JSON body you sent to
// POST /v1/permits. It is AuthorizesOnlineFor with PermitCaller.Request.
func AuthorizesRequest(response, request []byte) error {
	if request == nil {
		request = []byte{} // not JSON, so it is refused
	}
	return AuthorizesOnlineFor(response, PermitCaller{Request: request})
}

func checkRequest(permit jsonObject, request []byte) error {
	value, err := decodeStrict(request)
	if err != nil {
		return refuse(ErrPermitMismatch, reasonRequest, "", "the request is not valid JSON: "+err.Error())
	}
	want, ok := value.(jsonObject)
	if !ok {
		return refuse(ErrPermitMismatch, reasonRequest, "", "the request is not a JSON object")
	}
	return matchesRequest(permit, want)
}

// malformed stands for a statement that cannot be read, because its container
// is not an object.
type malformed struct{}

func valueAt(value any, path ...string) any {
	for _, name := range path {
		if value == nil {
			return nil
		}
		object, ok := value.(jsonObject)
		if !ok {
			return malformed{}
		}
		value, _ = object.get(name)
	}
	return value
}

func matchesRequest(permit, request jsonObject) error {
	// The message leaves the values out: it often ends up in a log.
	compare := func(field string, stated, want any) error {
		if stated == nil {
			return nil
		}
		if s, ok := stated.(string); ok && want == any(s) {
			return nil
		}
		return refuse(ErrPermitMismatch, reasonRequest, field, "use a new idempotency key for each new request")
	}

	for _, path := range [][]string{
		{"metadata", "action", "name"},
		{"authorization_evidence", "canonical_payload", "action_name"},
		{"exact_request_review", "canonical_request", "action", "name"},
	} {
		if err := compare("action.name", valueAt(permit, path...), valueAt(request, "action", "name")); err != nil {
			return err
		}
	}
	for _, at := range []struct {
		container       any
		typeKey, idKey  string
		placeholderType bool
	}{
		{valueAt(permit, "authorization_evidence", "resource_attributes_json"), "resource_type", "resource_id", false},
		{valueAt(permit, "resource_attributes_json"), "resource_type", "resource_id", false},
		// An older review projection has no resource id and a placeholder type.
		{valueAt(permit, "exact_request_review", "canonical_request", "resource"), "type", "id", true},
	} {
		id := valueAt(at.container, at.idKey)
		if id == nil && at.placeholderType {
			continue
		}
		if err := compare("resource.type", valueAt(at.container, at.typeKey), valueAt(request, "resource", "type")); err != nil {
			return err
		}
		if err := compare("resource.id", id, valueAt(request, "resource", "id")); err != nil {
			return err
		}
	}
	return nil
}

func authorizesResponse(response *http.Response, status, want int, body []byte, caller PermitCaller) error {
	if status != want {
		return refuse(nil, "", "", fmt.Sprintf("HTTP %d", status))
	}
	if caller.ProjectID == "" {
		caller.ProjectID = requestedProject(response)
	}
	return AuthorizesOnlineFor(body, caller)
}

// requestedProject reads which project the request behind this answer asked
// for: the project_id of its JSON body, or the one in a /projects/{id}/ path.
// It returns "" when the request does not say.
func requestedProject(response *http.Response) string {
	if response == nil || response.Request == nil {
		return ""
	}
	request := response.Request
	if request.GetBody != nil {
		if body, err := request.GetBody(); err == nil {
			defer body.Close()
			var asked struct {
				ProjectID string `json:"project_id"`
			}
			if json.NewDecoder(body).Decode(&asked) == nil && asked.ProjectID != "" {
				return asked.ProjectID
			}
		}
	}
	if request.URL != nil {
		segments := strings.Split(request.URL.Path, "/")
		if i := slices.Index(segments, "projects"); i >= 0 && i+2 < len(segments) {
			return segments[i+1]
		}
	}
	return ""
}

// authorizesPermitResponse also compares the Permit with the request that
// HTTPResponse answers, unless caller.Request says what was asked. An
// *http.Client always records that request; a response built by hand, as in a
// test, has none and is not compared.
func authorizesPermitResponse(response *http.Response, status int, body []byte, caller PermitCaller) error {
	if caller.Request == nil && response != nil && response.Request != nil {
		request, err := sentBody(response.Request)
		if err != nil {
			// The Permit's own reason to refuse comes first.
			if refusal := authorizesResponse(response, status, http.StatusOK, body, caller); refusal != nil {
				return refusal
			}
			return refuse(ErrPermitMismatch, reasonRequest, "", "cannot compare the Permit with its request: "+err.Error()+"; use AuthorizesRequest")
		}
		caller.Request = request
	}
	return authorizesResponse(response, status, http.StatusOK, body, caller)
}

// sentBody reads the body of a sent request again. It never returns nil bytes
// without an error.
func sentBody(request *http.Request) ([]byte, error) {
	if request.GetBody == nil {
		return nil, errors.New("the request body cannot be read again")
	}
	reader, err := request.GetBody()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

// Authorizes returns nil only when this answer is an online Permit that
// allows the action that was asked for and leaves nothing for the caller to
// apply; see AuthorizesOnlineFor. The request is
// read from HTTPResponse.Request. When its body cannot be read again (you
// passed a custom io.Reader to a WithBody method) the answer is a refusal:
// set PermitCaller.Request to the bytes you sent, or call AuthorizesRequest.
func (r *CreatePermitV1PermitsPostResponse) Authorizes() error {
	return r.AuthorizesFor(PermitCaller{})
}

// AuthorizesFor is Authorizes for a caller that applies constraints itself;
// see AuthorizesOnlineFor.
func (r *CreatePermitV1PermitsPostResponse) AuthorizesFor(caller PermitCaller) error {
	return authorizesPermitResponse(r.HTTPResponse, r.StatusCode(), r.Body, caller)
}

// Authorizes returns nil only when this answer is an online Permit that
// allows the action and leaves nothing for the caller to apply; see
// AuthorizesOnline.
func (r *CreateActionPermitV1SessionsSessionIdActionPermitsPostResponse) Authorizes() error {
	return r.AuthorizesFor(PermitCaller{})
}

// AuthorizesFor is Authorizes for a caller that applies constraints itself;
// see AuthorizesOnlineFor.
func (r *CreateActionPermitV1SessionsSessionIdActionPermitsPostResponse) AuthorizesFor(caller PermitCaller) error {
	return authorizesResponse(r.HTTPResponse, r.StatusCode(), http.StatusCreated, r.Body, caller)
}

// Authorizes returns nil only when this answer is an online Permit that
// allows the action that was asked for, as on CreatePermitV1PermitsPostResponse.
func (r *CreateSuccessorPermitV1PermitsPermitIdSuccessorPostResponse) Authorizes() error {
	return r.AuthorizesFor(PermitCaller{})
}

// AuthorizesFor is Authorizes for a caller that applies constraints itself;
// see AuthorizesOnlineFor.
func (r *CreateSuccessorPermitV1PermitsPermitIdSuccessorPostResponse) AuthorizesFor(caller PermitCaller) error {
	return authorizesPermitResponse(r.HTTPResponse, r.StatusCode(), r.Body, caller)
}

// Authorizes returns nil only when the attested Permit is an online Permit that
// allows the action and leaves nothing for the caller to apply; see
// AuthorizesOnline.
func (r *CreatePermitAttestationV1PermitsPermitIdAttestPostResponse) Authorizes() error {
	return r.AuthorizesFor(PermitCaller{})
}

// AuthorizesFor is Authorizes for a caller that applies constraints itself;
// see AuthorizesOnlineFor.
func (r *CreatePermitAttestationV1PermitsPermitIdAttestPostResponse) AuthorizesFor(caller PermitCaller) error {
	return authorizesResponse(r.HTTPResponse, r.StatusCode(), http.StatusOK, r.Body, caller)
}

// Authorizes returns nil only when the attested Permit is an online Permit that
// allows the action and leaves nothing for the caller to apply; see
// AuthorizesOnline.
func (r *CreateDashboardProjectPermitAttestationV1DashboardProjectsProjectIdPermitsPermitIdAttestPostResponse) Authorizes() error {
	return r.AuthorizesFor(PermitCaller{})
}

// AuthorizesFor is Authorizes for a caller that applies constraints itself;
// see AuthorizesOnlineFor.
func (r *CreateDashboardProjectPermitAttestationV1DashboardProjectsProjectIdPermitsPermitIdAttestPostResponse) AuthorizesFor(caller PermitCaller) error {
	return authorizesResponse(r.HTTPResponse, r.StatusCode(), http.StatusOK, r.Body, caller)
}
