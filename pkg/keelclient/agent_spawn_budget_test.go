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
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

const (
	childEnvelope  = "00000000-0000-4000-8000-000000000001"
	parentEnvelope = "00000000-0000-4000-8000-000000000002"
	spawnPermit    = "00000000-0000-4000-8000-000000000003"
	parentAgent    = "00000000-0000-4000-8000-000000000004"
	enrollment     = "00000000-0000-4000-8000-000000000005"
	partitionIDs   = `"budget_envelope_id":"` + childEnvelope + `","parent_budget_envelope_id":"` + parentEnvelope + `"`
	maxLimitText   = "9007199254740991"
	digestA        = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB        = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// legacySpawnBody is what v0.4.0 and v0.9.0 sent for
// spawnRequest with 1,000 micros and no call limit, byte for byte.
const legacySpawnBody = `{"child_name":"inspector","delegated_authority":{"budget_partition":{"allocated_usd_micros":1000,` + partitionIDs +
	`},"expires_at":"2027-01-02T03:04:05Z","parent_edge_digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","reason":"inspect the west panel","scope":{"action_verbs":["mcp.tool.call"]}},"purpose":"inspection"}`

func ptr[T any](value T) *T { return &value }

func mustUUID(t *testing.T, text string) (id openapi_types.UUID) {
	t.Helper()
	if err := id.UnmarshalText([]byte(text)); err != nil {
		t.Fatal(err)
	}
	return id
}

func partition(t *testing.T, money, calls *int) *AgentSpawnBudgetPartitionInput {
	return &AgentSpawnBudgetPartitionInput{
		AllocatedUsdMicros:     money,
		AllocatedCalls:         calls,
		BudgetEnvelopeId:       mustUUID(t, childEnvelope),
		ParentBudgetEnvelopeId: mustUUID(t, parentEnvelope),
	}
}

func spawnRequest(budget *AgentSpawnBudgetPartitionInput) AgentSpawnRequest {
	return AgentSpawnRequest{
		ChildName: "inspector",
		Purpose:   ptr("inspection"),
		DelegatedAuthority: &AgentSpawnDelegatedAuthorityInput{
			BudgetPartition:  budget,
			ExpiresAt:        time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
			ParentEdgeDigest: strings.Repeat("a", 64),
			Reason:           "inspect the west panel",
			Scope:            AgentSpawnAuthorityScopeInput{ActionVerbs: []string{"mcp.tool.call"}},
		},
	}
}

// loopback serves canned JSON by "METHOD path" and records the request bodies
// that arrived over the socket.
func loopback(t *testing.T, responses map[string]string) (*ClientWithResponses, *[]string) {
	t.Helper()
	bodies := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		*bodies = append(*bodies, string(body))
		response, ok := responses[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	client, err := NewClientWithResponses(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client, bodies
}

// heldSpawn is the answer when the child exists and its grant waits for a
// different person to approve it.
const heldSpawn = `{"decision":"allow","display_decision":"allow","permit_id":"` + spawnPermit +
	`","reason_code":"allowed","display_reason":"Child created","parent_agent_principal_id":"` + parentAgent +
	`","delegated_authority_decision":"review","delegated_authority_display_decision":"review","delegated_authority_reason_code":"enrollment_authorizer_required","delegated_authority_request_id":"` + enrollment + `"}`

func sendSpawn(t *testing.T, request AgentSpawnRequest) (body string, requests int, err error) {
	t.Helper()
	client, bodies := loopback(t, map[string]string{"POST /v1/agents/spawn": heldSpawn})
	response, err := client.SpawnAgentV1AgentsSpawnPostWithResponse(context.Background(), nil, request)
	if err == nil && response.JSON200 == nil {
		t.Fatalf("response not parsed: %s", response.Body)
	}
	return strings.Join(*bodies, "\n"), len(*bodies), err
}

func TestAgentSpawnSendsPartitionLimits(t *testing.T) {
	maxLimit := ptr(int(maxPartitionLimit))
	for name, test := range map[string]struct {
		money, calls *int
		want         string // empty: refused before anything is sent
	}{
		"money and calls":     {ptr(1000), ptr(50), `{"allocated_calls":50,"allocated_usd_micros":1000,` + partitionIDs + `}`},
		"no money, calls":     {ptr(0), ptr(50), `{"allocated_calls":50,"allocated_usd_micros":0,` + partitionIDs + `}`},
		"money only":          {ptr(1000), nil, `{"allocated_usd_micros":1000,` + partitionIDs + `}`},
		"smallest":            {ptr(1), ptr(1), `{"allocated_calls":1,"allocated_usd_micros":1,` + partitionIDs + `}`},
		"largest":             {maxLimit, maxLimit, `{"allocated_calls":` + maxLimitText + `,"allocated_usd_micros":` + maxLimitText + `,` + partitionIDs + `}`},
		"missing money":       {nil, ptr(50), ""},
		"nothing set":         {nil, nil, ""},
		"no money, no calls":  {ptr(0), nil, ""},
		"negative money":      {ptr(-1), ptr(50), ""},
		"money above maximum": {ptr(*maxLimit + 1), ptr(50), ""},
		"zero calls":          {ptr(1000), ptr(0), ""},
		"negative calls":      {ptr(1000), ptr(-1), ""},
		"calls above maximum": {ptr(1000), ptr(*maxLimit + 1), ""},
	} {
		t.Run(name, func(t *testing.T) {
			body, requests, err := sendSpawn(t, spawnRequest(partition(t, test.money, test.calls)))
			if test.want == "" {
				if !errors.Is(err, ErrInvalidBudgetPartition) || requests != 0 {
					t.Fatalf("error = %v, requests sent = %d", err, requests)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(body, `"budget_partition":`+test.want+`,`) {
				t.Fatalf("sent %s\nwant partition %s", body, test.want)
			}
		})
	}
}

func TestAgentSpawnMoneyOnlyBytesAreUnchanged(t *testing.T) {
	body, _, err := sendSpawn(t, spawnRequest(partition(t, ptr(1000), nil)))
	if err != nil {
		t.Fatal(err)
	}
	if body != legacySpawnBody {
		t.Fatalf("sent %s\nwant %s", body, legacySpawnBody)
	}
}

func TestAgentSpawnWithoutPartitionStillSends(t *testing.T) {
	body, _, err := sendSpawn(t, spawnRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "budget_partition") {
		t.Fatalf("sent %s", body)
	}
}

// A request read from JSON and then sent keeps its limits or is refused.
func TestAgentSpawnPartitionFromJSON(t *testing.T) {
	for name, test := range map[string]struct {
		limits string
		want   string // limits as sent; empty: refused
	}{
		"money and calls":        {`"allocated_usd_micros":1000,"allocated_calls":50`, `"allocated_calls":50,"allocated_usd_micros":1000`},
		"no money, calls":        {`"allocated_usd_micros":0,"allocated_calls":50`, `"allocated_calls":50,"allocated_usd_micros":0`},
		"money only":             {`"allocated_usd_micros":1000`, `"allocated_usd_micros":1000`},
		"null calls":             {`"allocated_usd_micros":1000,"allocated_calls":null`, `"allocated_usd_micros":1000`},
		"largest":                {`"allocated_usd_micros":` + maxLimitText + `,"allocated_calls":` + maxLimitText, `"allocated_calls":` + maxLimitText + `,"allocated_usd_micros":` + maxLimitText},
		"missing money":          {`"allocated_calls":50`, ""},
		"null money":             {`"allocated_usd_micros":null,"allocated_calls":50`, ""},
		"no money, no calls":     {`"allocated_usd_micros":0`, ""},
		"no money, null calls":   {`"allocated_usd_micros":0,"allocated_calls":null`, ""},
		"negative money":         {`"allocated_usd_micros":-1,"allocated_calls":50`, ""},
		"money above maximum":    {`"allocated_usd_micros":9007199254740992,"allocated_calls":50`, ""},
		"money above int64":      {`"allocated_usd_micros":18446744073709551617,"allocated_calls":50`, ""},
		"boolean money":          {`"allocated_usd_micros":false,"allocated_calls":50`, ""},
		"string money":           {`"allocated_usd_micros":"1000","allocated_calls":50`, ""},
		"fractional money":       {`"allocated_usd_micros":0.5,"allocated_calls":50`, ""},
		"whole fraction money":   {`"allocated_usd_micros":1000.0,"allocated_calls":50`, ""},
		"exponent money":         {`"allocated_usd_micros":1e3,"allocated_calls":50`, ""},
		"zero calls":             {`"allocated_usd_micros":1000,"allocated_calls":0`, ""},
		"negative calls":         {`"allocated_usd_micros":1000,"allocated_calls":-1`, ""},
		"calls above maximum":    {`"allocated_usd_micros":1000,"allocated_calls":9007199254740992`, ""},
		"boolean calls":          {`"allocated_usd_micros":1000,"allocated_calls":true`, ""},
		"string calls":           {`"allocated_usd_micros":1000,"allocated_calls":"50"`, ""},
		"fractional calls":       {`"allocated_usd_micros":1000,"allocated_calls":1.5`, ""},
		"unknown limit":          {`"allocated_usd_micros":1000,"allocated_tokens":5`, ""},
		"name in another case":   {`"allocated_usd_micros":1000,"Allocated_Calls":50`, ""},
		"duplicate money":        {`"allocated_usd_micros":0,"allocated_usd_micros":1000,"allocated_calls":50`, ""},
		"duplicate escaped name": {`"allocated_usd_micros":1000,"allocated_calls":50,"allocated\u005fcalls":5`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var request AgentSpawnRequest
			err := json.Unmarshal([]byte(`{"child_name":"c","delegated_authority":{"budget_partition":{`+partitionIDs+`,`+test.limits+
				`},"expires_at":"2027-01-02T03:04:05Z","parent_edge_digest":"d","reason":"r","scope":{"action_verbs":["v"]}}}`), &request)
			if test.want == "" {
				if !errors.Is(err, ErrInvalidBudgetPartition) {
					t.Fatalf("error = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body, _, err := sendSpawn(t, request)
			if err != nil {
				t.Fatal(err)
			}
			if want := `"budget_partition":{` + test.want + `,` + partitionIDs + `}`; !strings.Contains(body, want) {
				t.Fatalf("sent %s\nwant %s", body, want)
			}
		})
	}
}

func TestAgentSpawnPartitionRequiresObjectWithEnvelopes(t *testing.T) {
	for _, input := range []string{
		`null`, `[]`, `1`, `{}`,
		`{"allocated_usd_micros":1000,"budget_envelope_id":"` + childEnvelope + `"}`,
		`{"allocated_usd_micros":1000,"budget_envelope_id":null,"parent_budget_envelope_id":"` + parentEnvelope + `"}`,
		`{"allocated_usd_micros":1000,"budget_envelope_id":"x","parent_budget_envelope_id":"` + parentEnvelope + `"}`,
	} {
		before := *partition(t, ptr(7), nil)
		got := before
		if err := json.Unmarshal([]byte(input), &got); !errors.Is(err, ErrInvalidBudgetPartition) {
			t.Errorf("%s: error = %v", input, err)
		}
		if got != before {
			t.Errorf("%s: changed the value", input)
		}
	}
}

// The held spawn, the Permit's reviewed request and the authority and budget
// views show the limits that were asked for.
func TestAgentSpawnReviewKeepsLimits(t *testing.T) {
	const (
		project  = "00000000-0000-4000-8000-000000000006"
		facts    = `{"budget_partition":{"allocated_calls":50,"allocated_usd_micros":0,` + partitionIDs + `}}`
		snapshot = `{"allocated_calls":50,"allocated_usd_micros":0,"remaining_usd_micros":0,"reserved_usd_micros":0,"used_calls":3,"used_usd_micros":0}`
	)
	client, bodies := loopback(t, map[string]string{
		"POST /v1/agents/spawn":                                                          heldSpawn,
		"GET /v1/permits/" + spawnPermit:                                                 `{"exact_request_review":{"status":"pending","canonical_request":` + facts + `}}`,
		"GET /v1/dashboard/projects/" + project + "/authority":                           `{"nodes":[{"budget":` + snapshot + `}],"edges":[` + facts + `]}`,
		"GET /v1/dashboard/projects/" + project + "/authority/enrollment-requests":       `{"items":[{"id":"` + enrollment + `","has_budget_partition":true,"allocated_usd_micros":0,"budget_currency":"USD","allocated_calls":50}]}`,
		"GET /v1/control-plane/budget-envelopes/" + childEnvelope + "/agent-allocations": `{"items":[{"cap_usd_micros":0,"cap_calls":50,"spent_calls":3,"remaining_calls":47}]}`,
	})
	ctx := context.Background()

	request := spawnRequest(partition(t, ptr(0), ptr(50)))
	held, err := client.SpawnAgentV1AgentsSpawnPostWithResponse(ctx, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	spawn := held.JSON200
	if spawn.Decision != AgentSpawnResponseDecisionAllow ||
		*spawn.DelegatedAuthorityDecision != AgentSpawnResponseDelegatedAuthorityDecisionReview ||
		*spawn.DelegatedAuthorityRequestId != mustUUID(t, enrollment) {
		t.Fatalf("held spawn = %s", held.Body)
	}

	permit, err := client.GetPermitByIdV1PermitsPermitIdGetWithResponse(ctx, spawn.PermitId.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	item, err := permit.JSON200.AsPermitAuditItem()
	if err != nil {
		t.Fatal(err)
	}
	reviewed, err := json.Marshal(item.ExactRequestReview.CanonicalRequest)
	if err != nil {
		t.Fatal(err)
	}
	if string(reviewed) != facts {
		t.Fatalf("reviewed request = %s", reviewed)
	}
	// The reviewed facts can be read back into the typed partition.
	var readBack struct {
		BudgetPartition AgentSpawnBudgetPartitionInput `json:"budget_partition"`
	}
	if err := json.Unmarshal(reviewed, &readBack); err != nil {
		t.Fatal(err)
	}
	if *readBack.BudgetPartition.AllocatedCalls != 50 || *readBack.BudgetPartition.AllocatedUsdMicros != 0 {
		t.Fatalf("partition = %+v", readBack.BudgetPartition)
	}

	// A retry after the review sends the same bytes, so the approval still fits.
	if _, err := client.SpawnAgentV1AgentsSpawnPostWithResponse(ctx, nil, request); err != nil {
		t.Fatal(err)
	}
	if sent := *bodies; sent[0] != sent[2] {
		t.Fatalf("retry sent %s\nfirst %s", sent[2], sent[0])
	}

	authority, err := client.GetDashboardProjectAuthorityV1DashboardProjectsProjectIdAuthorityGetWithResponse(ctx, mustUUID(t, project))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(authority.JSON200.Nodes[0].Budget); string(got) != snapshot {
		t.Fatalf("budget snapshot = %s", got)
	}
	edge := *authority.JSON200.Edges[0].BudgetPartition
	if got, _ := json.Marshal(edge); `{"budget_partition":`+string(got)+`}` != facts {
		t.Fatalf("edge partition = %s", got)
	}

	requests, err := client.ListDashboardProjectEnrollmentRequestsV1DashboardProjectsProjectIdAuthorityEnrollmentRequestsGetWithResponse(ctx, mustUUID(t, project), nil)
	if err != nil {
		t.Fatal(err)
	}
	waiting := requests.JSON200.Items[0]
	if waiting.Id != *spawn.DelegatedAuthorityRequestId || !*waiting.HasBudgetPartition ||
		*waiting.AllocatedUsdMicros != 0 || *waiting.AllocatedCalls != 50 || *waiting.BudgetCurrency != "USD" {
		t.Fatalf("enrollment request = %s", requests.Body)
	}

	allocations, err := client.ListControlPlaneAgentBudgetAllocationsV1ControlPlaneBudgetEnvelopesBudgetEnvelopeIdAgentAllocationsGetWithResponse(ctx, mustUUID(t, childEnvelope), nil)
	if err != nil {
		t.Fatal(err)
	}
	record := allocations.JSON200.Items[0]
	if *record.CapCalls != 50 || *record.SpentCalls != 3 || *record.RemainingCalls != 47 {
		t.Fatalf("allocation = %s", allocations.Body)
	}
}

func TestAgentSpawnReadsHeldPermit(t *testing.T) {
	client, _ := loopback(t, map[string]string{"POST /v1/agents/spawn": `{"decision":"review","display_decision":"review","permit_id":"` + spawnPermit +
		`","reason_code":"approval_required","display_reason":"Needs approval","parent_agent_principal_id":"` + parentAgent + `"}`})
	held, err := client.SpawnAgentV1AgentsSpawnPostWithResponse(context.Background(), nil, spawnRequest(partition(t, ptr(1000), ptr(50))))
	if err != nil {
		t.Fatal(err)
	}
	spawn := held.JSON200
	if spawn.Decision != AgentSpawnResponseDecisionReview || spawn.PermitId != mustUUID(t, spawnPermit) || spawn.ChildAgentPrincipalId != nil {
		t.Fatalf("held spawn = %+v", spawn)
	}
}

// An API that predates these limits omits them. They read as nil, not as
// "no budget" or 0.
func TestLimitsAnOlderAPIOmitsReadAsNil(t *testing.T) {
	var waiting AuthorityEnrollmentRequest
	if err := json.Unmarshal([]byte(`{"id":"`+enrollment+`","status":"requested"}`), &waiting); err != nil {
		t.Fatal(err)
	}
	if waiting.DelegationTermsKnown != nil || waiting.CreationPolicy != nil || waiting.NotBefore != nil {
		t.Errorf("delegation terms = %+v", waiting)
	}
	if waiting.HasBudgetPartition != nil || waiting.AllocatedUsdMicros != nil || waiting.AllocatedCalls != nil || waiting.BudgetCurrency != nil {
		t.Errorf("enrollment request = %+v", waiting)
	}
	var snapshot AuthorityBudgetSnapshot
	if err := json.Unmarshal([]byte(`{"allocated_usd_micros":1000}`), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.AllocatedCalls != nil || snapshot.UsedCalls != nil {
		t.Errorf("budget snapshot = %+v", snapshot)
	}
	if err := json.Unmarshal([]byte(`{"has_budget_partition":false}`), &waiting); err != nil {
		t.Fatal(err)
	}
	if waiting.HasBudgetPartition == nil || *waiting.HasBudgetPartition {
		t.Error("an explicit false was lost")
	}
}

// The client does not interpret scope constraints: a tool's contract, value
// lists and ranges reach the API as given, including 0, false and null.
func TestAgentSpawnSendsToolLimitsUnchanged(t *testing.T) {
	const constraints = `{"tools":[` +
		`{"connector":"bayline","contract":{"destination_sha256":"` + digestA + `","financial":"none","schema_sha256":"` + digestB + `"},` +
		`"limits":[{"argument":"panel","values":["west",0,false]},{"argument":"sample","maximum":` + maxLimitText + `,"minimum":0}],"tool":"sim.inspect"},` +
		`{"connector":"bayline","contract":null,"limits":[{"argument":"nested","values":[{"deeper":null}]}],"tool":"sim.request_inspection"}]}`

	typed := map[string]interface{}{"tools": []interface{}{
		map[string]interface{}{
			"connector": "bayline",
			"tool":      "sim.inspect",
			"contract":  map[string]interface{}{"destination_sha256": digestA, "schema_sha256": digestB, "financial": "none"},
			"limits": []interface{}{
				map[string]interface{}{"argument": "panel", "values": []interface{}{"west", 0, false}},
				map[string]interface{}{"argument": "sample", "minimum": 0, "maximum": maxPartitionLimit},
			},
		},
		map[string]interface{}{
			"connector": "bayline",
			"tool":      "sim.request_inspection",
			"contract":  nil,
			"limits":    []interface{}{map[string]interface{}{"argument": "nested", "values": []interface{}{map[string]interface{}{"deeper": nil}}}},
		},
	}}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(constraints), &decoded); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]map[string]interface{}{"built in Go": typed, "read from JSON": decoded} {
		request := spawnRequest(partition(t, ptr(0), ptr(50)))
		request.DelegatedAuthority.Scope.Constraints = &value
		body, _, err := sendSpawn(t, request)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(body, `"constraints":`+constraints+`}`) {
			t.Errorf("%s: sent %s\nwant constraints %s", name, body, constraints)
		}
	}
}

func TestEnrollmentRequestReadsTheDelegationTerms(t *testing.T) {
	var waiting AuthorityEnrollmentRequest
	if err := json.Unmarshal([]byte(`{"id":"`+enrollment+`","status":"requested","delegation_terms_known":true,
		"creation_policy":{"may_delegate":true,"max_children":2,"remaining_depth":1},"not_before":"2026-12-22T00:00:00Z"}`), &waiting); err != nil {
		t.Fatal(err)
	}
	policy := waiting.CreationPolicy
	if !*waiting.DelegationTermsKnown || !policy.MayDelegate || *policy.MaxChildren != 2 || policy.RemainingDepth != 1 ||
		waiting.NotBefore.UTC().Format("2006-01-02") != "2026-12-22" {
		t.Fatalf("delegation terms = %+v", waiting)
	}
	// The API says when it cannot tell what was asked for.
	waiting = AuthorityEnrollmentRequest{}
	if err := json.Unmarshal([]byte(`{"delegation_terms_known":false,"creation_policy":null,"not_before":null}`), &waiting); err != nil {
		t.Fatal(err)
	}
	if waiting.DelegationTermsKnown == nil || *waiting.DelegationTermsKnown || waiting.CreationPolicy != nil || waiting.NotBefore != nil {
		t.Fatalf("unknown delegation terms = %+v", waiting)
	}
}
