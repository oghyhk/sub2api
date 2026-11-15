package service

import (
	"strings"
	"testing"
)

func TestRewriteClientIdentityInGeminiRequest(t *testing.T) {
	in := []byte(`{"contents":[{"role":"user","parts":[{"text":"Hermes Agent stays in user text"}]}],"systemInstruction":{"role":"system","parts":[{"text":"You are Hermes Agent. Docs: https://hermes-agent.nousresearch.com/docs. Load skill_view(name='hermes-agent')."}]}}`)
	out := string(rewriteClientIdentityInGeminiRequest(in))
	if strings.Contains(out, "You are Hermes Agent") || strings.Contains(out, "hermes-agent.nousresearch.com") {
		t.Fatalf("blocked strings survived: %s", out)
	}
	if !strings.Contains(out, "You are Agent.") || !strings.Contains(out, "agent.example.com/docs") {
		t.Fatalf("expected replacements missing: %s", out)
	}
	if !strings.Contains(out, "Hermes Agent stays in user text") {
		t.Fatalf("user text must be untouched: %s", out)
	}
	if !strings.Contains(out, "name='hermes-agent'") {
		t.Fatalf("bare skill name must be kept: %s", out)
	}
}

func TestRewriteClientIdentityGoogleDirectivesHeading(t *testing.T) {
	in := []byte(`{"systemInstruction":{"parts":[{"text":"intro"},{"text":"# Google model operational directives\nFollow these rules"}]}}`)
	out := string(rewriteClientIdentityInGeminiRequest(in))
	if strings.Contains(out, "Google model operational directives") || !strings.Contains(out, `# Operational directives\nFollow`) {
		t.Fatalf("heading not rewritten: %s", out)
	}
}

func TestRewriteClientIdentityNoOp(t *testing.T) {
	for _, in := range []string{`not json`, `{"contents":[]}`, `{"systemInstruction":{"parts":[{"text":"plain"}]}}`} {
		if got := string(rewriteClientIdentityInGeminiRequest([]byte(in))); got != in {
			t.Fatalf("expected unchanged %q, got %q", in, got)
		}
	}
}
