package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Apply after body limits and authentication. Preserve the original bytes for
// downstream dispatch, request signing, and cache affinity.
func k2598Policy() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.FullPath()
		native := strings.Contains(path, "/v1beta/models/")
		if native {
			model := c.Param("model")
			if c.Request.Method == http.MethodPost {
				model, _, _ = strings.Cut(strings.TrimPrefix(c.Param("modelAction"), "/"), ":")
				model, _, _ = strings.Cut(model, "/")
			}
			if model != domain.K2598Hydrogen {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": gin.H{"code": 404, "status": "NOT_FOUND", "message": "Model not available on this gateway"}})
			}
			return
		}
		if c.Request.Method != http.MethodPost {
			return
		}
		if (strings.Contains(path, "/images/") && !strings.HasSuffix(path, "/cancel")) || strings.Contains(path, "/videos/") || strings.HasSuffix(path, "/embeddings") || strings.HasSuffix(path, "/alpha/search") {
			k2598Reject(c, 404, "model_not_found", "Endpoint does not serve an allowed model")
			return
		}
		if !strings.Contains(path, "/responses") && !strings.HasSuffix(path, "/chat/completions") && !strings.Contains(path, "/messages") {
			return
		}
		body := c.Request.Body
		if body == nil {
			k2598Reject(c, 400, "invalid_request_error", "Request body is required")
			return
		}
		buf, err := io.ReadAll(body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				k2598Reject(c, 413, "invalid_request_error", "Request body too large")
			} else {
				k2598Reject(c, 400, "invalid_request_error", "Failed to read request body")
			}
			return
		}
		c.Request.Body = replayRequestBody{Reader: bytes.NewReader(buf), Closer: body}
		if !json.Valid(buf) {
			k2598Reject(c, 400, "invalid_request_error", "Invalid JSON request body")
			return
		}
		// Reject duplicate model fields rather than allowing two downstream
		// parsers to select different values from the same request.
		dec := json.NewDecoder(bytes.NewReader(buf))
		tok, _ := dec.Token()
		if tok != json.Delim('{') {
			k2598Reject(c, 400, "invalid_request_error", "Expected a JSON object")
			return
		}
		var model string
		seen := false
		for dec.More() {
			key, _ := dec.Token()
			if name, ok := key.(string); ok && strings.EqualFold(name, "model") {
				if seen || dec.Decode(&model) != nil {
					k2598Reject(c, 400, "invalid_request_error", "Expected a single model field")
					return
				}
				seen = true
			} else {
				var skip json.RawMessage
				if dec.Decode(&skip) != nil {
					k2598Reject(c, 400, "invalid_request_error", "Invalid JSON request body")
					return
				}
			}
		}
		if !domain.K2598ModelAllowed(model) || service.IsExplicitImageGenerationIntent(path, model, buf) {
			k2598Reject(c, 404, "model_not_found", "Model not available on this gateway")
		}
	}
}

func k2598Reject(c *gin.Context, status int, code, message string) {
	e := gin.H{"type": code, "message": message}
	if strings.Contains(c.FullPath(), "/messages") {
		c.AbortWithStatusJSON(status, gin.H{"type": "error", "error": e})
		return
	}
	e["code"] = code
	c.AbortWithStatusJSON(status, gin.H{"error": e})
}
