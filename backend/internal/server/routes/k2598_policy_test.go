package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func TestK2598GatewayPolicy(t *testing.T) {
	t.Setenv("K2598_MODEL_POLICY", "1")
	cfg := &config.Config{}
	cfg.Gateway.MaxBodySize = 1 << 20
	cfg.Gateway.TextMaxBodySize = 1 << 20
	r := newGatewayRoutesTestRouterWithConfig(cfg)
	for _, tc := range []struct{ path, body string }{
		{"/v1/chat/completions", `{"model":"gpt-6.1-sol"}`},
		{"/chat/completions", `{"model":"gemini-4-hydrogen-sonar"}`},
		{"/v1/messages", `{"model":"claude-opus-4-6"}`},
		{"/v1/responses/compact", `{"model":"gpt-6.1-sol"}`},
		{"/backend-api/codex/responses", `{"model":"gpt-6.1-sol"}`},
		{"/v1/embeddings", `{}`},
		{"/v1/images/generations", `{}`},
		{"/v1/responses", `{"model":"gpt-6.2-sol","tools":[{"type":"image_generation"}]}`},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "model_not_found") && !strings.Contains(w.Body.String(), "Model not available") {
			t.Errorf("%s: got %d %s", tc.path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	var catalog struct{ Data []struct{ ID string } }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &catalog) != nil || len(catalog.Data) != 4 {
		t.Fatalf("unexpected catalog: %d %s", w.Code, w.Body.String())
	}
	want := []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gemini-4-hydrogen"}
	for i, model := range catalog.Data {
		if model.ID != want[i] {
			t.Errorf("model %d: got %q; want %q", i, model.ID, want[i])
		}
	}
}
