package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func decodeGemini(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("invalid json %s: %v", body, err)
	}
	return m
}

func TestMoveClientSystemIntoFirstUserTurn(t *testing.T) {
	in := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"role":"system","parts":[{"text":"You are Hermes Agent."},{"text":"Be brief."}]}}`)
	m := decodeGemini(t, moveClientSystemInstructionToContents(in))
	if _, ok := m["systemInstruction"]; ok {
		t.Fatalf("systemInstruction should be gone: %v", m)
	}
	contents := m["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("expected the text merged into the first turn, got %v", contents)
	}
	parts := contents[0].(map[string]any)["parts"].([]any)
	want := "<system_instructions>\nYou are Hermes Agent.\n\nBe brief.\n</system_instructions>"
	if got := parts[0].(map[string]any)["text"]; got != want || parts[1].(map[string]any)["text"] != "hi" {
		t.Fatalf("unexpected parts: %v", parts)
	}
}

func TestMoveClientSystemInsertsTurnBeforeFunctionResponseOrModel(t *testing.T) {
	for _, first := range []string{
		`{"role":"user","parts":[{"functionResponse":{"name":"f","response":{}}}]}`,
		`{"role":"model","parts":[{"text":"earlier"}]}`,
	} {
		in := []byte(`{"contents":[` + first + `],"systemInstruction":{"parts":[{"text":"sys"}]}}`)
		contents := decodeGemini(t, moveClientSystemInstructionToContents(in))["contents"].([]any)
		if len(contents) != 2 {
			t.Fatalf("expected a new first turn for %s, got %v", first, contents)
		}
		c0 := contents[0].(map[string]any)
		if c0["role"] != "user" || !strings.Contains(c0["parts"].([]any)[0].(map[string]any)["text"].(string), "sys") {
			t.Fatalf("bad inserted turn: %v", c0)
		}
	}
}

func TestMoveClientSystemKeepsNonTextParts(t *testing.T) {
	in := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"sys"},{"inlineData":{"mimeType":"image/png","data":"AA=="}}]}}`)
	m := decodeGemini(t, moveClientSystemInstructionToContents(in))
	parts := m["systemInstruction"].(map[string]any)["parts"].([]any)
	if len(parts) != 1 || parts[0].(map[string]any)["inlineData"] == nil {
		t.Fatalf("non-text part should stay: %v", parts)
	}
}

func TestMoveClientSystemNoOp(t *testing.T) {
	for _, in := range []string{
		`not json`,
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
		`{"contents":[],"systemInstruction":{"parts":[{"text":"sys"}]}}`,
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"  "}]}}`,
	} {
		if got := string(moveClientSystemInstructionToContents([]byte(in))); got != in {
			t.Fatalf("expected unchanged %q, got %q", in, got)
		}
	}
}

func TestMoveThenIdentityPatchLeavesOnlyGatewayIdentity(t *testing.T) {
	in := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"You are Hermes Agent."}]}}`)
	out, err := injectIdentityPatchToGeminiRequest(moveClientSystemInstructionToContents(in))
	if err != nil {
		t.Fatal(err)
	}
	m := decodeGemini(t, out)
	sys, _ := json.Marshal(m["systemInstruction"])
	if strings.Contains(string(sys), "Hermes") {
		t.Fatalf("client text left in systemInstruction: %s", sys)
	}
	first, _ := json.Marshal(m["contents"].([]any)[0])
	if !strings.Contains(string(first), "You are Hermes Agent.") {
		t.Fatalf("client text missing from first turn: %s", first)
	}
}
