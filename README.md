# keel-go

## Surface position

> The OpenAPI specification is the canonical integration contract for all Keel surfaces.
>
> **First-class runtime SDKs:** Python and TypeScript. Release-gated and kept in semantic lockstep with the runtime.
>
> **Infrastructure surfaces:** Terraform is the official policy-as-code surface. MCP governance is exposed through `/v1/mcp/*`. Keel should not be described as a generic MCP server or submitted to MCP registries.
>
> **Generated/reference client:** Go is published as an official generated/reference client for infrastructure teams. It is not a first-class runtime SDK.
>
> **Other languages:** Clients can be generated from the OpenAPI specification. They are not maintained as official Keel SDKs.

The official generated/reference client for [Keel](https://keelapi.com).

Keel is built and published by Keel API, Inc.

> **Keel is live with self-serve access.** Create an account and project API key in the dashboard. Production deployment assistance is available from Keel.
> [Get started](https://dashboard.keelapi.com/signup)

## Installation

```bash
go get github.com/keelapi/keel-go
```

## Package

The generated OpenAPI client lives in:

```go
import keelclient "github.com/keelapi/keel-go/pkg/keelclient"
```

The repository root package is documentation-only. Runtime API calls should use `pkg/keelclient`.

## Basic Usage

```go
package main

import (
    "context"
    "fmt"
    "log"
    "net/http"
    "os"

    keelclient "github.com/keelapi/keel-go/pkg/keelclient"
)

func main() {
    client, err := keelclient.NewRuntimeClient(
        os.Getenv("KEEL_BASE_URL"),
        keelclient.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
            req.Header.Set("Authorization", "Bearer "+os.Getenv("KEEL_API_KEY"))
            return nil
        }),
    )
    if err != nil {
        log.Fatal(err)
    }

    resp, err := client.ExecuteV1ExecutePost(
        context.Background(),
        keelclient.UnifiedExecuteRequest{
            Model: "gpt-4o-mini",
            Input: map[string]interface{}{
                "messages": []map[string]string{
                    {"role": "user", "content": "Reply with exactly: keel works"},
                },
            },
        },
    )
    if err != nil {
        log.Fatal(err)
    }
    defer resp.Body.Close()

    fmt.Println(resp.Status)
}
```

The unreleased `NewRuntimeClient` wrapper sets a 30-second HTTP timeout and generates freshness headers for each operation attempt. For typed responses, pass `keelclient.WithRequestDefaults()` to `NewClientWithResponses`.

The generated client returns standard `*http.Response` values. Callers own status handling, response decoding, retry policy, and transport configuration.

The client refuses HTTP redirects with `ErrRedirectRefused`, so your key and request go only to the server URL you set. This also covers an `*http.Client` you pass with `WithHTTPClient` (it is copied, not changed, and its own redirect policy is not used for Keel requests). An `HttpRequestDoer` of another type must itself not follow redirects.

## Credentials

Each generated operation sends whatever key you pass in `XAPIKey` or your request editor. As of keel-api's management-authority release:

- Webhook create, update, delete and test (`/v1/webhooks`), execution metrics, Permit window export, compliance exports, the authority graph and the principal management operations need a project **admin** key.
- Governance event list, detail and stream (`/v1/governance/events`) need an admin key or a `governance_read` monitoring key. Mint one with an admin key: `ApiKeyCreateRequest{Scope: &scope}` where `scope := keelclient.ApiKeyCreateRequestScopeGovernanceRead`.
- A client key bound to an agent lists only that agent's Permits and reviews; an unbound shared client key gets 403 on those lists.
- With dual control on, webhook create, update, disable and delete can answer 202. Check `JSON202` (an `OperationalPendingChangeResponse`) before `JSON201` or the empty 204.

## Regeneration

The client is generated from `api/openapi.json`, a structural copy of Keel's OpenAPI document (`docs/public-artifacts/openapi.json` in the keel-api repository). The vendored copy omits descriptions, summaries, examples, tags, contact details, terms and the API license metadata; it retains paths, parameters, responses and schemas required to generate the client. The API's commercial license remains distinct from this repository's MIT license. `make generate` regenerates the client from the structural copy, and `make check-generated`, which CI runs, fails if the committed client does not match it. With a keel-api checkout next to this repository, update the copy and regenerate with:

```bash
make regenerate
```

`make regenerate` redacts the spec committed at the checkout's `HEAD` into `api/openapi.json`, regenerates from it, and records both the original source SHA-256 and the redacted spec SHA-256 in `pkg/keelclient/SPEC_SOURCE`; the recorded commit changes only when the source spec does. Use `KEEL_API_DIR=/path/to/keel-api make regenerate` for a checkout elsewhere. To try another spec file without recording a source:

```bash
OPENAPI_SPEC=/path/to/openapi.json make generate
```

To take only some newer schemas from a keel-api commit and leave the rest of the vendored spec alone:

```bash
make backport-schemas KEEL_API_REF=<commit> SCHEMAS="AgentSpawnBudgetPartitionInput AuthorityBudgetSnapshot"
```

`SPEC_SOURCE` then also records the backport's commit, source SHA-256 and schema names. It holds one backport, so list every backported schema each time, all from one commit. The next `make regenerate` replaces the whole spec and drops that record.

The `Regenerate OpenAPI client` workflow runs `make regenerate` weekly against keel-api's default branch, checks that the vendored spec remains redacted, runs the build, vet, race tests, gofmt and README checks on the result, and opens a pull request when the generated output changes. It needs the two repository secrets described in `.github/workflows/regenerate.yml`: without the keel-api read token it skips with a notice, and without the pull request token it regenerates and verifies but opens no pull request. The generated code still exposes the API's structural operations and schemas; the redaction only removes the extra prose and metadata from the vendored document.

Generation writes `pkg/keelclient/client.gen.go`. The Makefile first runs a local normalizer (`cmd/normalize-openapi`) that adapts the OpenAPI 3.1 document for oapi-codegen's OpenAPI 3.0 parser without modifying the source specification. `api/oapi-codegen-overlay.yaml` then overrides the Go type of single fields where Go's zero value would change what a request or response means. Last, `cmd/finish-client` routes every request through the redirect check.

## Generated Surface

`pkg/keelclient/client.gen.go` contains the generated operations. The hand-written request defaults live in `request_defaults.go`. `agent_spawn_budget.go` adds strict JSON encoding to `AgentSpawnBudgetPartitionInput`; see [Agent spawn limits](#agent-spawn-limits).

Hand-written helpers read Permits safely:

- `AuthorizesOnline(body)` and the `Authorizes()` methods on Permit issue and attestation responses return nil only for an online Permit that allows the action. They fail closed: an offline observation (status `offline_observed`, purpose `offline_observation`, or decision context mode `offline`) is history and never authorizes an online action, and an unknown binding version, an unknown decision context or any decision other than allow is refused. A Permit that still needs a signature, or carries a constraint nobody applies, is refused too. If your code applies a constraint, say so with `AuthorizesOnlineFor` or `AuthorizesFor`, and read the output limit with `MaxOutputTokens`. They refuse a Permit that has expired, or that is for another project than the one the request names (or `PermitCaller.ProjectID`), so call them just before the action. For 30 seconds after `expires_at` a Permit is still accepted, because the local clock may be ahead of Keel's. They do not check signatures or revocation.
- `AuthorizesRequest(responseBody, requestBody)`, or `PermitCaller.Request`, also compares the Permit with what you asked for, and `Authorizes()` and `AuthorizesFor` on the Permit create and successor responses do so with the request they answer. Keel answers a repeated idempotency key with the Permit it issued first, so a Permit that states another `action.name`, `resource.type` or `resource.id` is refused with `ErrPermitMismatch`; use a new idempotency key for each new request. A member Keel leaves out states nothing, so an allow that names no target is judged by its decision alone.
- `ParseSignedBinding(body)` reads a Permit binding (v1 to v10, including v10's signed `decision_context`) from the raw response body, keeps the payload's exact bytes, and `Verify` checks its canonical hash and Ed25519 signature against a key you trust. Read bindings from `Body`: the generated models decode the payload into a map and drop members the spec does not list, so marshalling them again does not reproduce the signed bytes. `pkg/keelclient/SPEC_SOURCE` records what the client was generated from: the keel-api commit, the SHA-256 of the source and redacted OpenAPI documents, the oapi-codegen version, and the generator settings.

Beyond these and the small response helpers above, this repository does not maintain provider-specific wrappers, permit-chain helpers, streaming helpers or custom retry/backoff. Any other language-specific surface beyond generated OpenAPI bindings is out of scope for this Tier 4 client.

## Agent spawn limits

`AgentSpawnBudgetPartitionInput` carries what a spawned child may use. An explicit `0` in `AllocatedUsdMicros` means no money at all and needs `AllocatedCalls`:

```go
noMoney, calls := 0, 50
partition := keelclient.AgentSpawnBudgetPartitionInput{
    BudgetEnvelopeId:       childEnvelope,
    ParentBudgetEnvelopeId: parentEnvelope,
    AllocatedUsdMicros:     &noMoney,
    AllocatedCalls:         &calls,
}
```

The client refuses a partition with `ErrInvalidBudgetPartition`, and sends nothing, when `AllocatedUsdMicros` is nil, when it is 0 without `AllocatedCalls`, or when a limit is out of range (money 0 to 2^53-1, calls 1 to 2^53-1). Decoding a partition from JSON is equally strict and also refuses unknown and duplicate fields. A nil `AllocatedCalls` is left out of the request and means no call limit.

These checks cover the typed request. The `…WithBody` methods send your bytes as they are, and Keel validates them. `Scope.Constraints` is sent as given, too.

When a spawn response carries `DelegatedAuthorityRequestId`, the child's grant waits for a different person to approve it. `AuthorityEnrollmentRequest` shows the budget that grant asks for. On that type, a nil `HasBudgetPartition` means the API is too old to say; only an explicit false means no budget was asked for.

## License

MIT
