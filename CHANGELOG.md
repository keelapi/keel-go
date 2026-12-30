# Changelog

keel-go follows Go module versioning. While the major version is 0, a minor release (v0.x.0) can contain breaking changes.

## v0.12.0 (2026-12-29)

The generated client follows the current Keel API: 28 new operations, none removed.

### Added

- Security keys for an account: `/v1/account/security-keys/*` (status, register, touch, and changing the rule).
- Notifications: read and set your notification choices, list recent ones, send a test, and unsubscribe.
- Organization invitations: list and cancel them for an organization; list, accept and decline your own.
- Approver groups: list the members of a group and remove one.
- `POST /v1/permits/{permit_id}/confirm`.
- `POST /v1/dashboard/projects/{project_id}/execution/stop`.
- `GET /v1/ready/controls`.
- Operator operations under `/v1/admin`: suspend a project and lift the suspension, restore status and reconcile, report a compromised key, and list and revoke operator credentials.
- New optional fields and parameters on existing operations, among them `mode` (`online` or `offline`) on the Permit list.

### Changed (breaking)

- Adding a member to an organization now answers `202`. Read `JSON202` on the response; `JSON201` and its type `CreateOrganizationMemberEndpointV1OrganizationsOrgIdMembersPost201JSONResponseBody` are gone.
- The helpers `AsOrganizationMemberResponse`, `FromOrganizationMemberResponse`, `MergeOrganizationMemberResponse` and the three `…DashboardOrganizationMemberResponse` ones are gone, with the union they belonged to.
- `ComplianceExportVantaWebhook` is gone. The API no longer accepts Vanta webhook fields in a compliance export request.
- Adding methods to the generated client interfaces requires custom interface implementations and mocks to implement the new operations.

## v0.11.0 (2026-12-26)

### Security

- **An `allow` must be usable for the call you make.** `AuthorizesOnline` and the `Authorizes()` methods refuse an allow that:
  - is not the answer's own top-level decision, names no Permit, disagrees with a nested record or cannot be read (`ErrDecisionNotAllowed`, `ErrMalformedRecord`);
  - has another status than `evaluated` or `attested`, for example a completed or revoked Permit returned for a reused idempotency key (`ErrNotExecutable`);
  - has expired, with 30 seconds allowed for a local clock ahead of Keel's (`ErrPermitExpired`). A Permit without `expires_at` has no expiry;
  - still needs a signed approval, until Keel says in `approvals_satisfied` that it verified every required signature (`ErrApprovalOutstanding`). A signature shown in the answer or an approved review status does not count, so a Permit that requires a signature needs a Keel version that sends this field;
  - carries a constraint that neither Keel nor the caller applies (`ErrConstraintNotApplied`);
  - is for another project than the one asked for (`ErrProjectMismatch`). `Authorizes()` and `AuthorizesFor` read the project from the request they answer; for `AuthorizesOnlineFor`, set `PermitCaller.ProjectID`. With a project to compare, an answer that names none is refused too (`ErrMalformedRecord`).

  The Python, JavaScript and Go SDKs share the sample answers and decide each the same way.
- `Authorizes()` and `AuthorizesFor` on the Permit create and successor responses refuse an allow that states another action, resource type or resource id than the request, with the new `ErrPermitMismatch`. Keel answers a repeated idempotency key with the first Permit, so code that reuses a key for a different target now gets this error. If you pass a custom `io.Reader` as the request body, they cannot read it again and refuse: set `PermitCaller.Request`, or call the new `AuthorizesRequest(responseBody, requestBody)`.
- The client never follows an HTTP redirect. It returns the new `ErrRedirectRefused`, also with your own `*http.Client`, which is copied and whose redirect policy is not used for Keel requests. If your server URL relied on a redirect (for example `http` to `https`), set the final URL.

### Added

- `AuthorizesOnlineFor`, `AuthorizesFor` and `PermitCaller`, for callers that apply `max_output_tokens`, `allowed_models` or `usage_limits` themselves, and `MaxOutputTokens`.
- `AuthorizationError.Reason`, with the same reason codes as the other SDKs.

### Changed (breaking)

- Every generated `float32` field, including all money amounts, is now `float64`. Code that assigns these fields to `float32` variables, or `float32` values to them, no longer compiles.
- `AuthorizesOnline` refuses a signed binding envelope, whose decision is only in the nested payload. After `Verify`, pass `binding.Payload.Raw()`.

### Tooling

- CI workflows pin every action to a full commit; a test checks this.

## v0.10.0 (2026-12-22)

Backports five schemas from keel-api `62c39b6b50851dd48ed00174ad4e32a845b12262`, recorded in `SPEC_SOURCE`, for grants that carry calls and no money and for the terms a reviewer sees. No operation is added or removed.

### Fixed

- `AgentSpawnBudgetPartitionInput` turned a missing or null `allocated_usd_micros` into `0`. Together with `allocated_calls`, that is a valid request for a child with no money at all. The client now refuses it with `ErrInvalidBudgetPartition` and sends nothing. The same applies to other limits Keel refuses: 0 money without calls, values out of range, and, when decoding JSON, fractions, strings, booleans, unknown fields and duplicate fields.

### Added

- `HasBudgetPartition`, `AllocatedUsdMicros`, `BudgetCurrency` and `AllocatedCalls` on `AuthorityEnrollmentRequest`, so a reviewer sees the budget a held grant asks for. All are pointers; nil means the API did not say.
- `CreationPolicy`, `NotBefore` and `DelegationTermsKnown` on `AuthorityEnrollmentRequest`, so a reviewer sees whether the new agent may create agents of its own, how many and how deep, and when the grant starts. When `DelegationTermsKnown` is not true, the API could not say what was asked for: show the terms as unknown, never as absent.
- `AllocatedCalls` and `UsedCalls` on `AuthorityBudgetSnapshot`.
- The `tools` value of `AuthorityActionLimit.OtherConstraints`.

### Changed (breaking)

- `AgentSpawnBudgetPartitionInput.AllocatedUsdMicros` is now `*int`, because an `int` cannot tell a forgotten value from an explicit 0. Pass a pointer: `AllocatedUsdMicros: &micros`. The bytes sent for a partition with money and no call limit are unchanged.

### Tooling

- `make backport-schemas` copies named schemas from a keel-api commit into the vendored spec. `api/oapi-codegen-overlay.yaml` overrides the Go type of single fields.

## v0.9.0 (2026-12-18)

A regeneration from keel-api `3a565f2e` (`SPEC_SOURCE`), the merged keel-api#916; offline enforcement ships off there. The client adds no operations and removes none; it adds 13 types (`OfflineObservationEnvelope` and its enums, and a `Mode` enum on the cost, MCP tool, model call and workflow permit envelopes). It also adds helpers for binding v10 and offline observations. Nothing is removed, so code written against v0.8.0 still compiles. Released together with keel-sdk (Python) 0.6.0 and keel-sdk-js 0.6.0.

### Added

- `AuthorizesOnline` and `Authorizes()` on the Permit create, action Permit, successor and attestation responses. They return nil only for an online Permit whose decision is allow, and fail closed otherwise. A record with status `offline_observed`, purpose or `record_purpose` `offline_observation`, or decision context mode `offline` is refused with `ErrOfflineObservation`: an offline observation records a site's decision and never authorizes an online action. Unknown binding versions (`ErrUnsupportedBindingVersion`), unknown or non-online decision contexts (`ErrUnsupportedDecisionContext`) and other decisions (`ErrDecisionNotAllowed`) are refused too; all match `ErrNotAuthorized`.
- `ParseSignedBinding`, `ParseBindingPayload`, `SignedBinding.Verify` and `SignedBinding()` on the action Permit response. They read bindings v1 to v10 from the raw body, keep the payload's exact bytes and v10's signed `decision_context` block (keel-permit `permit-decision-context-v2`), and verify the canonical hash (RFC 8785 for v5 and later) and Ed25519 signature.
- `CapCalls`, `SpentCalls` and `RemainingCalls` on agent budget allocations.

## v0.8.0 (2026-12-16)

A regeneration from keel-api `23e03073` (`SPEC_SOURCE`), the revision being deployed on 2026-12-16. The client adds 2 operations and removes none. **This release breaks code written against v0.7.0** in one field; see [Migrating from v0.7.0](#migrating-from-v070).

### Added

- `SignedRefusal()` on the Permit create response (`CreatePermitV1PermitsPostResponse`) and the managed MCP tool-call response (`PostMcpToolCallV1McpServersServerRefToolsToolNameCallPostResponse`). It returns the top-level `signed_refusal` object as raw JSON when Keel refuses a request before evaluation (for example a 403, 429 or 503), and `nil` otherwise. Save it and verify it offline with `keel-verify refusal.json --public-key ...`; the client does not verify it. A signed refusal grants no authority.
- 2 operations to export Permit decision records: `GET /v1/permits/decision-records` and the dashboard route `GET /v1/dashboard/projects/{project_id}/permit-decision-records`.
- `ExecutionDispatchOwnerAttestation` and `ExecutionDispatchProviderLookup` on `ExecutionDispatchReconcileRequest`, as other ways to settle a dispatch besides a signed provider receipt.
- `ExecutionTimelineDispatch` with its dispatch state, final outcome and outcome evidence, and `AuditExportHeldPermit` with its outcome, fault and reason code.

### Changed

- **Breaking:** `ExecutionDispatchReconcileRequest.ProviderReceipt` is now `*ExecutionDispatchSignedProviderReceipt` with `omitempty`, because a reconcile request can carry an owner attestation or a provider lookup instead.

### Migrating from v0.7.0

1. Run `go get github.com/keelapi/keel-go@v0.8.0`, then build your application. The compiler lists each call site.
2. Where you set `ProviderReceipt` on a reconcile request, pass a pointer: `ProviderReceipt: &receipt`.

## v0.7.0 (2026-12-09)

A regeneration from keel-api `823a2c3d` (`SPEC_SOURCE`), the revision live in production on 2026-12-09. The client adds 23 operations and removes none. **This release breaks code written against v0.6.0**; see [Migrating from v0.6.0](#migrating-from-v060).

### Added

- 23 operations: agent enrollment settings and decisions, policy-agent assignments, project changes, waiting items, Keel rules, unknown-tool settings, tool descriptions, and policy suggestions (list, accept, dismiss, undo a decision).
- `JSON202 *AuthorityEnrollmentRequest` on the signed grant (`POST /v1/authority/grants`) and dashboard agent grant (`POST /v1/dashboard/projects/{project_id}/authority/agents/{principal_id}/grant`) responses. keel-api answers 202 when the project needs an authorizer to enroll an agent.
- `Outcome()` on both grant responses. It returns the grant on 201 or the enrollment request on 202, and `ErrUnexpectedGrantResponse` for any other status or for a body without its identifiers. A 202 enrollment approved before keel-api answered has status `approved_applied` and may carry `GrantId`; the agent is then authorized.
- `CanDelete` on each project in the dashboard project list, and `ProjectCount` on `AuthSessionResponse`.
- `PolicyScopeSelection` on policy list, record and mutation responses: which scope keel-api evaluated (`project`, `org`, `none`, `depends_on_project` or `unknown`) and whether organization policies were consulted.
- `NotEnforced` on `AgentBudgetAllocationRecord` and `R5ActionClassEnforcementInfo`.
- Usage-verification status values `caller_asserted` and `caller_reconciled`, for usage that the caller reported rather than Keel observed.

### Changed (breaking)

- `AuthorityGrantAuthorityRequest.Scope` is now `*AuthorityGrantScopeInput`. Omit it on the dashboard grant route, where keel-api sets the scope.
- The organization and project pending-change approval request bodies are now `PendingChangeApprovalRequest`, with optional `Reason` and `ReviewedPermitId`. Rejection still uses `PendingChangeDecisionRequest`.
- The dashboard project list `JSON200` is now `*[]DashboardProjectListItem` instead of `*[]SessionProject`.
- `GetAssessmentV1AssessmentsAssessmentIdGetParams.Email` (query `email`) is now `XAssessmentEmail`, sent as the `X-Assessment-Email` header, so the address no longer appears in URLs.
- The usage-verification `Method` fields (`PermitUsageVerificationOut`, `PermitUsageVerificationSummary`, and `UsageVerificationMethod` on Permit log, audit, receipt-cost and audit-export items) are now union types. They add the caller-submitted values `caller_submitted_receipt`, `caller_submitted_callback` and `caller_manual_reconciliation`; read them with the generated `As…` methods.
- `ClientInterface` and `ClientWithResponsesInterface` each gain 28 methods, counting body overloads.
- Several existing structs gained fields, including agent spawn, session responses, pending-change items, organization list and summary, connector and MCP server patch types.

### Fixed

- `NewRuntimeClient` sets a 30-second timeout and sends a fresh nonce and timestamp on every operation attempt.

### Migrating from v0.6.0

1. Run `go get` for the new version, then build your application. The compiler lists each call site below.
2. Handle a grant call by its status. `Outcome()` does this:

   ```go
   grant, enrollment, err := response.Outcome()
   switch {
   case err != nil:
       return err
   case grant != nil:
       return saveGrant(grant.Id)
   default:
       return saveEnrollment(enrollment.Id, enrollment.Status)
   }
   ```

3. Set `Scope: &scope` where you set the grant scope, or leave it out on the dashboard grant route.
4. Use `PendingChangeApprovalRequest` for approvals and `[]DashboardProjectListItem` for the project list.
5. Set `XAssessmentEmail` instead of `Email` when reading an assessment, and read usage-verification methods with the `As…` methods.
6. Use keyed struct literals for the structs that gained fields.
7. Update custom generated-client interface implementations and mocks.

## v0.6.0 (2026-12-01)

A full regeneration from keel-api `4c3e4692` (`SPEC_SOURCE`), the revision live in production on 2026-12-01. It replaces the hand-applied management-authority spec from #11. The client adds 84 operations and removes 12. **This release breaks code written against v0.5.x**; see [Migrating from v0.5.x](#migrating-from-v05x).

### Added

- Standing approvals: create, list, get, activate, suspend, resume, reconfirm and revoke, plus the step-up challenges and group choices they use (`/v1/projects/{project_id}/standing-approvals…`).
- Reviews: `GET /v1/reviews` and `GET /v1/reviews/{review_id}`, project review settings, review window and review sheet, reviewer identities on a Permit or review decision, and security-key step-up on a Permit approval (`approve-step-up/options`, `approve-step-up/verify`).
- Organization review verification: the review-verification floor (get, set, preview, cancel a pending version, step-up challenge) and review identity sources (create, list, update, disable).
- Management authority: the account authority-root ceremony (`/v1/account/authority-root…`), `GET /v1/authority/verifier-keys`, agents awaiting confirmation and confirming one, and dashboard identity links.
- `governance_read` values on every API key scope enum (`ApiKeyCreateRequestScopeGovernanceRead`, the record and response scopes, the project key scopes and the `scope` list filters).
- `JSON202 *OperationalPendingChangeResponse` on the webhook create and update responses, and `JSON202 *PendingDashboardProjectPolicyResponse` on the dashboard Splunk connect, filter update and disconnect responses.
- Policies: authoring validation, change impact (per policy and per project) and customer signatures. Permits: `POST /v1/permits/{permit_id}/successor`.
- Organization webhooks (`/v1/organizations/{org_id}/webhooks…`, including deliveries), organization and project evidence-privacy settings, approver-group privacy and project-creation controls.
- Agent window caps (`/v1/control-plane/agent-window-caps`), the project platform baseline, Permit groups by agent, session events and the session action ledger.
- Voice: session admission and reconciliation, pricing profiles, gateway profiles and MCP server voice adapters.
- Also: `GET /v1/mcp/runtime-tools`, `GET /v1/billing/organizations`, `GET /v1/public/status/artifact`, `GET /v1/dashboard/projects/cards`, compliance export proof packs, and deleting a Permit's disclosure material.

### Removed (breaking)

These operations are no longer in the API, so their methods, request builders, parameter and body types, and response types are gone:

- Permit co-signatures and co-signer passkeys: `POST /v1/permits/{permit_id}/co-signature`, `POST /v1/dashboard/projects/{project_id}/permit-co-signer-keys/registration/options` and `/complete`. The `PermitCoSignatureClaimInput…`, `PermitCoSignatureClaimOutput…`, `PermitCoSignatureResponse` and `PermitCoSignerRegistration…` types go with them.
- The guest review session: `POST /v1/review-invitations/accept`, `GET /v1/review-session/context`, `POST /v1/review-session/co-signature`, and `POST /v1/review-session/passkey/registration/options` and `/complete`, with the `PermitReviewGuest…` and `PermitReviewInvitationAccept…` types.
- Provider tool runs: `POST`/`GET /v1/sessions/{session_id}/openai-responses-tool-runs…` and `/google-gemini-tool-runs…`, with the `OpenAIResponsesToolRun…` and `GoogleGeminiToolRun…` types.

### Changed (breaking)

- Governance events: `GovernanceEventListResponse.Items`, `AuditSubjectRecordsResponse.Items`, `WorkbenchLookupResponse.Event` and `.RelatedEvents`, and the single-event `JSON200` responses now use `GovernanceEventListItem` instead of `GovernanceEventItem`.
- Webhooks and Splunk: `CreateWebhookV1WebhooksPostResponse.JSON201` and `PatchWebhookV1WebhooksSubscriptionIdPatchResponse.JSON200` are now `*WebhookSubscriptionResponse`, and the Splunk upsert `JSON200` is `*DashboardSplunkIntegrationStatusResponse`; a pending change arrives in `JSON202`. The union body types `CreateWebhookV1WebhooksPost201JSONResponseBody`, `PatchWebhookV1WebhooksSubscriptionIdPatch200JSONResponseBody` and `UpsertDashboardProjectSplunkIntegrationV1DashboardProjectsProjectIdIntegrationsSplunkPost200JSONResponseBody` and their `As…`/`From…`/`Merge…` methods are removed.
- Permit artifact download: `DownloadDashboardProjectPermitArtifactV1DashboardProjectsProjectIdPermitsPermitIdArtifactDownloadGet` and its `WithResponse` and request builder take a `*…ArtifactDownloadGetParams` (optional `Presentation`) after `permitId`.
- Compliance export downloads: `JSON200` is `*openapi_types.File` instead of `*interface{}`.
- `GetProjectVoiceComplianceConfigEndpoint…Response.JSON200` is `*ProjectVoiceComplianceStatusResponse`.
- `AccountSecurityPostureResponse.AuthorityActivationAvailable` is `*bool` and `.AuthorityActivationReason` is `*string`; their enum types and constants are removed.
- `PermitCoSignatureEvidence.Claim` is `PermitCoSignatureClaim`.
- `McpToolContractDiscoverRequest.ConnectorVersion` is optional (`*string`); the API ignores runtime-supplied connector versions.
- Adding methods to the generated client interfaces requires custom interface implementations and mocks to implement the new operations.

### Migrating from v0.5.x

1. Run `go get github.com/keelapi/keel-go@v0.6.0`, then build your application. The compiler lists each call site below.
2. Remove calls to the co-signature, guest review session and provider tool-run operations listed above. They are not in the API any more.
3. Use `GovernanceEventListItem` instead of `GovernanceEventItem` for values read from the governance event fields above. `GovernanceEventItem` still exists but those fields no longer return it.
4. For webhook create and update and Splunk connect, read the result from `JSON201`/`JSON200` directly, and check `JSON202` for a change that is waiting for approval.
5. Pass `nil` as the new params argument to the Permit artifact download, or `&…ArtifactDownloadGetParams{Presentation: …}` to choose a presentation.
6. Update custom generated-client interface implementations and mocks.

## v0.5.0 (2026-10-02)

Updates the generated/reference client to the current published structural contract. **This release changes the existing Anthropic proxy call signatures**; see [Migrating from v0.4.x](#migrating-from-v04x).

### Added

- Generated bindings for `POST /v1/proxy/anthropic/v1/messages` and dashboard connector deletion.
- `permit-exact.v4` and `mcp-review-journey.v1` audit bundle profile values.
- Connector workspace and validation-error fields from the published contract.

### Changed (breaking)

- The `/v1/proxy/anthropic` methods, response methods, interfaces, and request builders now accept `*ProxyAnthropicV1ProxyAnthropicPostParams` before the body arguments. The optional `XAPIKey` field sends a Keel project key in `X-API-Key` on this compatibility path. Pass `nil` to retain existing Bearer-header behavior.
- Adding methods to the generated client interfaces requires custom interface implementations and mocks to implement the new operations.

### Fixed

- Scheduled regeneration can push its branch using the repository-scoped token and open the PR with a separate API token. Updates to an existing regeneration PR explicitly dispatch CI on its new commit.

### Migrating from v0.4.x

1. Run `go get github.com/keelapi/keel-go@v0.5.0`, then build your application.
2. Insert `nil` before the body arguments in existing Anthropic calls and request builders. For example:

   ```go
   // v0.4.x
   response, err := client.ProxyAnthropicV1ProxyAnthropicPost(ctx, body)
   // v0.5.0; keep the existing Bearer request editor.
   response, err := client.ProxyAnthropicV1ProxyAnthropicPost(ctx, nil, body)
   ```

   With arbitrary bodies, use `client.ProxyAnthropicV1ProxyAnthropicPostWithBody(ctx, nil, contentType, reader)`. With parsed responses, use `client.ProxyAnthropicV1ProxyAnthropicPostWithResponse(ctx, nil, body)` or `client.ProxyAnthropicV1ProxyAnthropicPostWithBodyWithResponse(ctx, nil, contentType, reader)`. Request builders likewise take `nil` after `server`.
3. If you use the documented `X-API-Key` compatibility path, pass `&keelclient.ProxyAnthropicV1ProxyAnthropicPostParams{XAPIKey: &key}` instead of `nil`. `key` is the Keel project key, not an Anthropic provider credential.
4. Update custom generated-client interface implementations and mocks. The client remains generated; it does not add provider wrappers or automatic retries.

## v0.4.0 (2026-09-23)

Regenerates the client from Keel's current OpenAPI document and fixes the generator pipeline. **This release breaks code written against v0.3.x**; see [Migrating from v0.3.x](#migrating-from-v03x).

The client is generated from `docs/public-artifacts/openapi.json` in keelapi/keel-api at `bb391aecd0896185c069a35904cecfa0d7d6aed9` (SHA-256 `84aeabc1c5013023dac5188ad411ad64f97145d50eec7815c723aeb5f0d92ad7`) with oapi-codegen v2.7.0, as recorded in `pkg/keelclient/SPEC_SOURCE`. v0.3.x was generated from the document as of 2026-05-20.

### Added

- **451 operations**, up from 289. New runtime operations include:
  - Permits: `POST /v1/permits/{permit_id}/revoke`, `/close`, `/co-signature`, `/counter-signature`, `/operator-approval` and `/audit-attestation`; `GET /v1/permits/{permit_id}/timeline`, `/receipt`, `/proof-pack`, `/artifact`, `/artifact/download` and `/mcp-tool-calls`; `/v1/cost-permits`; `/v1/permit-v2/*-keys`.
  - Execution and work: `POST /v1/execute/{execution_id}/resume`, `/v1/executions/{execution_id}/provider-attestation`, `/v1/executions/{execution_id}/reconcile`, `/v1/work/actions` and `/v1/work/actions/{permit_id}/resume`.
  - MCP: `GET /v1/mcp/decision-records/{decision_id}`, connector and tool contracts, and tool-contract discovery.
  - Verification: `GET /v1/verification-profile`, compliance export proof packs, and integrity checkpoint consistency and lookup.
  - Sessions and voice (`/v1/sessions`, `/v1/voice`), authority grants and graph (`/v1/authority`), `POST /v1/agents/spawn`, `/v1/agent-credentials`, `/v1/principals`, `GET /v1/identity/whoami` and `GET /v1/authoring-context`.
- **Typed refusals.** Permit create and dry-run parse 403 into `JSON403 *PermitStructuralRefusalResponse`. MCP `:call` parses 200 into `*McpCallPermittedResponse`, 403 into a union of `McpCallActionReviewResponse`, `McpCallTerminalDenyResponse` and `McpCallPreconditionRefusalResponse`, 409 into `*McpCallStructuralHoldResponse` and 429 into `*McpCallThrottledResponse`.
- **New fields on existing types**, for example `PermitResponse.IssuedAt`, `ExpiresAt`, `Record` and `GovernanceRecordId`, and `UnifiedExecuteRequest.ActionVerb` and `BudgetEnvelopeId`. v0.3.x silently dropped these on decode.
- **Published schemas no operation references** (for example `AuditExportRecord`, `ChainEntry`, `ReplayEvidenceSummary` and `PermitCoSignatureEvidenceV2`) are generated instead of pruned.

### Changed (breaking)

- **Optional values are plain pointers.** Optional or nullable fields that were union wrapper types (for example `*PermitRequest_ParentPermitId`, read with `AsPermitRequestParentPermitId0()`) are now `*T` (here `*openapi_types.UUID`). The wrapper types, their numbered branch types and their `As…`, `From…` and `Merge…` methods are removed. A field that is required but may be `null` and refers to another schema, such as `PermitResponse.Record`, is a plain struct, and `null` decodes to its zero value. Fields whose value can be more than one non-null type, such as `ResourceAttributes.Operation`, are still unions.
- **Optional parameters can be set.** Optional header and query parameters such as `X-API-Key` were anonymous `*struct{ union json.RawMessage }` values that code outside the package could not construct. They are now plain pointers such as `*string`.
- **Enum constants are always named `<TypeName><Value>`.** v0.3.x used bare names such as `Agent` while they were unique. Examples: `Agent` is now `IdentitySubjectTypeAgent`, `Text` is `PermitInputTypeText`, `Pending` is `PermitUsageVerificationSummaryStatusPending`, `AttestationDrift` is `ReplayResultDriftTypeAttestationDrift`, and `ResourceAttributesOperationGenerateText` is `ResourceAttributesOperation0GenerateText`. Enum types that were branches of a nullable union lose their numeric suffix: `IdentitySubjectType0` is now `IdentitySubjectType`.
- **Decisions are `allow`, `deny`, `review` and `throttle`.** The API no longer returns `challenge` in permit, envelope, dry-run and replay decision fields or accepts it as a permit list filter. The 19 `…Challenge` constants on those enums and the `Challenge` counts on `PermitDecisionCounts` and `PermitDecisionByProjectItem` are removed. `review` means approval is required; `throttle` means retry later. MCP decision records (`MCPDecisionRecord.Decision`) still use `allow`, `deny` and `challenge`.
- **`PermitDryRunResponse` and `PermitAuditBundle` are `map[string]interface{}`**, because the OpenAPI document now publishes both as untyped objects. Their typed fields and enums (`PermitDryRunResponseDecision`, `PermitAuditBundleFormat` and others) are removed. `GET /v1/permits/{permit_id}/bundle` returns a union: use `AsPermitAuditBundle`, `AsWorkChainPackV1`, `AsWorkChainPackV2` or `AsSelfAttestingEvidenceBundle`.
- **MCP `:call` and `:prepare` take no `params` argument.** `POST /v1/mcp/servers/{server_ref}/tools/{tool_name}:call` and `:prepare` no longer accept an `X-API-Key` header, so the `PostMcpToolCall…Params` and `PostMcpToolPrepare…Params` types are removed. Both authenticate only with `Authorization: Bearer <client API key bound to a live agent principal>`. The API answers 401 `unauthorized` without a Bearer key, 403 `insufficient_scope` for an admin key and 403 `execution_principal_required` for a client key that is not bound to a live agent principal.
- **MCP request and decision fields are typed.** `RequestedAction` on `McpDecisionRequest`, `McpExecutionCallRequest` and `McpExecutionPrepareRequest` is an enum; the only value `:call` and `:prepare` accept is `mcp.tool.call`. `MatchedPolicyIds` must be null or empty. `Decision` on `McpDecisionResponse`, `MCPServerDecisionItem`, `RequestInspectorDecisionInfo` and `SessionTrailRequestItem` is an enum type instead of `string`.
- **Other type changes:**
  - `LatestCheckpointResponse.PublishedAt` is `*time.Time`.
  - `ListProjectPermits…Response.JSON200` is a union of `PermitsListResponse` and `UnifiedPermitEnvelopeListResponse`.
  - `WorkflowCompleteResponse`, `WorkflowDashboardDetailResponse`, `WorkflowDeclarationResponse` and `WorkflowListResponse` are structs instead of maps.
  - Request body types such as `CreatePermitV1PermitsPostJSONBody` are defined types instead of aliases.

### Removed

- The 12 dashboard Drata and Vanta integration operations and their types. They are no longer part of the API.
- Hand-written code in `pkg/keelclient`, which was merged to main after v0.3.1 but never released: `permit_lifecycle.gen.go` and hand edits inside `client.gen.go` (#4). The generator now emits the timeline operation with the same names and field types, and adds `PermitLifecycleResponse.Record` and `RecordChildren`.

### Fixed

- `make generate` against the current OpenAPI document produced a client that did not compile.
- The normalizer collapsed only one of the document's 2,417 nullable unions. Every other optional value became a union wrapper, including parameters that callers could not set.
- The README example calls `keelclient.NewClient` and leads with managed execution (`POST /v1/execute`) (#5). The v0.3.1 README called `keelclient.NewKeelHTTPClient`, which does not exist.

### Tooling

- `pkg/keelclient/SPEC_SOURCE` records the keel-api commit, the OpenAPI document's SHA-256, the oapi-codegen version and the generator settings. `make regenerate` regenerates from a keel-api checkout and updates it.
- `api/openapi.json` is a prose-redacted structural copy of the OpenAPI document the client is generated from. `SPEC_SOURCE` records both its SHA-256 and the source document's SHA-256. `make check-generated`, which CI runs, checks the redaction, regenerates from the vendored copy and fails if `client.gen.go` or `SPEC_SOURCE` differs from the result.
- oapi-codegen settings: `output-options.skip-prune` and `compatibility.always-prefix-enum-values`.
- The normalizer converts numeric `exclusiveMinimum` and `exclusiveMaximum` for the OpenAPI 3.0 parser (#4).
- CI compiles the README example (`make check-readme`).
- The regeneration workflow has not run successfully since it was added: the default `GITHUB_TOKEN` cannot read the private keel-api repository. It now reads the spec with a `KEEL_API_READ_TOKEN` secret and skips with a notice without it. It verifies the regenerated client before proposing it, and opens the pull request with a `KEEL_GO_PR_TOKEN` secret so that CI runs on it.

### Migrating from v0.3.x

1. Run `go get github.com/keelapi/keel-go@v0.4.0`, then `go build ./...`. The compiler lists every renamed or removed identifier you use.
2. Replace union accessors with pointer checks: `v.AsPermitRequestParentPermitId0()` becomes `*v` after a nil check, and `From…` setters become plain assignments of a pointer.
3. Rename enum constants to `<TypeName><Value>`. The type name is the one in the compile error.
4. Handle `review` and `throttle` wherever you handled `challenge`.
5. Read dry-run results and audit bundles from the map, or unmarshal `resp.Body` into your own struct.
6. For MCP `:call` and `:prepare`, drop the `params` argument and send an agent-bound client key as a Bearer token, for example with `keelclient.WithRequestEditorFn`.

## v0.3.1 (2026-05-21)

The same client as v0.3.0, plus CI (build, race tests, gofmt and vet on the Go version in `go.mod`).

- Reconciled main, where workflow_intent helpers had been merged after v0.2.1 (#1, #2, #3), by removing them under the Tier 4 doctrine. They were never in a tagged release.
- The README example calls `keelclient.NewKeelHTTPClient`, which does not exist. Use `keelclient.NewClient`.
- The release notes said CI opens a regeneration pull request when the OpenAPI spec changes. The workflow could not run; see v0.4.0.

## v0.3.0 (2026-05-21)

**Breaking.** keel-go becomes the official generated/reference client (Tier 4); the first-class runtime SDKs are Python and TypeScript.

- The API is the oapi-codegen client in `pkg/keelclient/client.gen.go`, generated from Keel's OpenAPI document as of 2026-05-20 (289 operations). The root `keel` package is documentation-only.
- `make generate` and the `cmd/normalize-openapi` normalizer regenerate the client, and a scheduled workflow was added to open regeneration pull requests.
- Removed the hand-maintained client: the root-package clients, provider wrappers (`providers/openai`, `anthropic`, `google`, `xai`, `meta`), streaming helpers, retry and backoff, custom error types, compatibility shims and examples. Hand-maintained features merged after v0.2.1 but never tagged, including `ThrottledError` and the reason-code constants, were removed with them.

## v0.2.1 (2026-04-07)

- README: removed the request pipeline line.

## v0.2.0 (2026-04-07)

- Tagged on the same commit as v0.1.0.

## v0.1.0 (2026-04-07)

Initial release: a hand-written Go SDK with no dependencies outside the standard library.

- `keel.NewClient` with clients for permits (create, dry-run, list, attest, evidence, lineage), executions (including streaming), execute, proxy, jobs, API keys and request timelines, with retries and typed errors.
- Drop-in provider wrappers for OpenAI, Anthropic, Google, xAI and Meta, and examples.
