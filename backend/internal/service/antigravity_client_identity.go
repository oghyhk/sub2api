package service

import (
	"encoding/json"
	"strings"
)

// Google's Antigravity upstream answers 429 RESOURCE_EXHAUSTED to requests whose
// systemInstruction looks like a third-party agent prompt (Hermes Agent, first seen
// 2026-11-15; the set of blocked passages grew by 2026-11-21). The check is fuzzy:
// changing punctuation, case, spacing or line breaks, or inserting zero-width
// characters, does not get past it. It only covers systemInstruction, though: the same
// text passes as user content. So on the native Gemini path the client's system
// prompt moves into the first user turn, wrapped in <system_instructions> tags, before
// the gateway adds its own identity patch to systemInstruction.

const (
	clientSystemOpen  = "<system_instructions>\n"
	clientSystemClose = "\n</system_instructions>"
)

// moveClientSystemInstructionToContents moves the plain-text parts of the client's
// systemInstruction into the start of contents. Bodies that cannot be parsed, have no
// system text or have no contents are returned unchanged.
func moveClientSystemInstructionToContents(body []byte) []byte {
	var request map[string]any
	if err := json.Unmarshal(body, &request); err != nil {
		return body
	}
	sysInst, ok := request["systemInstruction"].(map[string]any)
	if !ok {
		return body
	}
	contents, _ := request["contents"].([]any)
	if len(contents) == 0 {
		return body
	}
	parts, _ := sysInst["parts"].([]any)
	var texts []string
	var kept []any
	for _, part := range parts {
		if partMap, ok := part.(map[string]any); ok && len(partMap) == 1 {
			if text, ok := partMap["text"].(string); ok {
				if strings.TrimSpace(text) != "" {
					texts = append(texts, text)
				}
				continue
			}
		}
		kept = append(kept, part)
	}
	if len(texts) == 0 {
		return body
	}

	wrapped := map[string]any{"text": clientSystemOpen + strings.Join(texts, "\n\n") + clientSystemClose}
	if first, ok := contents[0].(map[string]any); ok && isPlainUserContent(first) {
		firstParts, _ := first["parts"].([]any)
		first["parts"] = append([]any{wrapped}, firstParts...)
	} else {
		request["contents"] = append([]any{map[string]any{"role": "user", "parts": []any{wrapped}}}, contents...)
	}
	if len(kept) > 0 {
		sysInst["parts"] = kept
	} else {
		delete(request, "systemInstruction")
	}

	out, err := json.Marshal(request)
	if err != nil {
		return body
	}
	return out
}

// isPlainUserContent reports whether a content is a user turn without function
// responses, so a text part can be prepended to it without changing turn structure.
func isPlainUserContent(content map[string]any) bool {
	if role, _ := content["role"].(string); role != "" && role != "user" {
		return false
	}
	parts, _ := content["parts"].([]any)
	for _, part := range parts {
		if partMap, ok := part.(map[string]any); ok {
			if _, ok := partMap["functionResponse"]; ok {
				return false
			}
		}
	}
	return true
}
