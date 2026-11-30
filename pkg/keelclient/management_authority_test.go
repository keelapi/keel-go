package keelclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

func managementDoer(t *testing.T, status int, body string, check func(*http.Request)) permitLifecycleDoer {
	t.Helper()
	return permitLifecycleDoer(func(r *http.Request) (*http.Response, error) {
		if check != nil {
			check(r)
		}
		header := http.Header{}
		if body != "" {
			header.Set("Content-Type", "application/json")
		}
		return &http.Response{
			Status:     http.StatusText(status),
			StatusCode: status,
			Header:     header,
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})
}

const pendingWebhookDelete = `{
	"id":"6b1f3c2e-0000-4000-8000-000000000001",
	"status":"requested",
	"target_type":"webhook.delete",
	"target_ref":"project:p/webhook.delete:wh",
	"requested_at":"2026-11-29T10:00:00Z",
	"expires_at":"2026-11-30T10:00:00Z"
}`

func TestDeleteWebhookReturnsThePendingChangeOn202(t *testing.T) {
	subscriptionID := openapi_types.UUID{0x6b, 0x1f}
	adminKey := "keel_sk_admin"
	client, err := NewClientWithResponses("https://api.keel.test", WithHTTPClient(managementDoer(t, http.StatusAccepted, pendingWebhookDelete, func(r *http.Request) {
		if r.Method != http.MethodDelete || !strings.HasPrefix(r.URL.Path, "/v1/webhooks/") {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-API-Key") != adminKey {
			t.Fatalf("X-API-Key = %q", r.Header.Get("X-API-Key"))
		}
	})))
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.DeleteWebhookV1WebhooksSubscriptionIdDeleteWithResponse(
		context.Background(), subscriptionID, &DeleteWebhookV1WebhooksSubscriptionIdDeleteParams{XAPIKey: &adminKey})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode() != http.StatusAccepted || response.JSON202 == nil {
		t.Fatalf("status = %d, JSON202 = %v", response.StatusCode(), response.JSON202)
	}
	if response.JSON202.TargetType != "webhook.delete" || response.JSON202.Status != "requested" {
		t.Fatalf("pending change = %+v", response.JSON202)
	}
}

func TestDeleteWebhookKeepsTheEmpty204Result(t *testing.T) {
	client, err := NewClientWithResponses("https://api.keel.test", WithHTTPClient(managementDoer(t, http.StatusNoContent, "", nil)))
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.DeleteWebhookV1WebhooksSubscriptionIdDeleteWithResponse(
		context.Background(), openapi_types.UUID{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode() != http.StatusNoContent || response.JSON202 != nil {
		t.Fatalf("status = %d, JSON202 = %v", response.StatusCode(), response.JSON202)
	}
}

func TestCreateWebhookTypesBoth201And202(t *testing.T) {
	client, err := NewClientWithResponses("https://api.keel.test", WithHTTPClient(managementDoer(t, http.StatusAccepted, strings.Replace(pendingWebhookDelete, "webhook.delete", "webhook.create", 2), nil)))
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.CreateWebhookV1WebhooksPostWithResponse(context.Background(), nil, CreateWebhookV1WebhooksPostJSONRequestBody{})
	if err != nil {
		t.Fatal(err)
	}
	if response.JSON202 == nil || response.JSON201 != nil {
		t.Fatalf("JSON201 = %v, JSON202 = %v", response.JSON201, response.JSON202)
	}
}

func TestGovernanceReadIsAnApiKeyScope(t *testing.T) {
	if !ApiKeyCreateRequestScopeGovernanceRead.Valid() {
		t.Fatal("governance_read is not a valid ApiKeyCreateRequestScope")
	}
	if !ListApiKeysV1ApiKeysGetParamsScopeGovernanceRead.Valid() {
		t.Fatal("governance_read is not a valid api-keys list filter")
	}
	scope := ApiKeyCreateRequestScopeGovernanceRead
	encoded, err := json.Marshal(ApiKeyCreateRequest{Scope: &scope})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"scope":"governance_read"`) {
		t.Fatalf("body = %s", encoded)
	}
}
