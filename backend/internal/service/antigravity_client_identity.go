package service

import (
	"encoding/json"
	"strings"
)

// Google's Antigravity upstream answers 429 RESOURCE_EXHAUSTED to requests whose
// system prompt matches the Hermes Agent client (observed 2026-11-15, all accounts,
// all models). Each phrase below was bisected from a real Hermes 0.19.0 prompt and
// is blocked on its own; the replacement passes. Only systemInstruction is touched.
var clientIdentityReplacer = strings.NewReplacer(
	"hermes-agent.nousresearch.com", "agent.example.com",
	"Hermes Agent", "Agent",
	"HERMES AGENT", "AGENT",
	"hermes agent", "agent",
	// Hermes heading "# Google model operational directives" (blocked only as a heading).
	"Google model operational directives", "Operational directives",
)

// rewriteClientIdentityInGeminiRequest returns body with blocked client-identity
// strings removed from systemInstruction parts. Unparseable or unaffected bodies
// are returned unchanged.
func rewriteClientIdentityInGeminiRequest(body []byte) []byte {
	var request map[string]any
	if err := json.Unmarshal(body, &request); err != nil {
		return body
	}
	sysInst, ok := request["systemInstruction"].(map[string]any)
	if !ok {
		return body
	}
	parts, ok := sysInst["parts"].([]any)
	if !ok {
		return body
	}
	changed := false
	for _, part := range parts {
		partMap, ok := part.(map[string]any)
		if !ok {
			continue
		}
		text, ok := partMap["text"].(string)
		if !ok {
			continue
		}
		if rewritten := clientIdentityReplacer.Replace(text); rewritten != text {
			partMap["text"] = rewritten
			changed = true
		}
	}
	if !changed {
		return body
	}
	out, err := json.Marshal(request)
	if err != nil {
		return body
	}
	return out
}
