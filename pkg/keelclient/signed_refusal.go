package keelclient

import "encoding/json"

// SignedRefusal returns the server's refusal artifact for offline verification.
// It is nil when the response has no signed refusal.
func (r *CreatePermitV1PermitsPostResponse) SignedRefusal() json.RawMessage {
	return signedRefusal(r.Body)
}

// SignedRefusal returns the same artifact for a blocked managed MCP call.
func (r *PostMcpToolCallV1McpServersServerRefToolsToolNameCallPostResponse) SignedRefusal() json.RawMessage {
	return signedRefusal(r.Body)
}

func signedRefusal(body []byte) json.RawMessage {
	var response struct {
		SignedRefusal json.RawMessage `json:"signed_refusal"`
	}
	if json.Unmarshal(body, &response) != nil {
		return nil
	}
	if len(response.SignedRefusal) == 0 || response.SignedRefusal[0] != '{' {
		return nil
	}
	return response.SignedRefusal
}
