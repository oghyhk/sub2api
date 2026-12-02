//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type chatContentSignalWriter struct {
	*httptest.ResponseRecorder
	first chan struct{}
	once  sync.Once
}

func (w *chatContentSignalWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(p)
	if bytes.Contains(p, []byte(`"content":"hello"`)) {
		w.once.Do(func() { close(w.first) })
	}
	return n, err
}

func (w *chatContentSignalWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func TestAntigravityChatStreamsContentBeforeUpstreamCompletes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	source, sink := io.Pipe()
	defer source.Close()
	defer sink.Close()
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: source}}}
	cfg := &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}
	gateway := &AntigravityGatewayService{settingService: NewSettingService(&antigravitySettingRepoStub{}, cfg), tokenProvider: &AntigravityTokenProvider{}, httpUpstream: upstream}
	svc := &GeminiMessagesCompatService{antigravityGatewayService: gateway, cfg: cfg}
	account := &Account{ID: 907, Name: "stream-test", Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Concurrency: 1, Credentials: map[string]any{"access_token": "test-token", "project_id": "test-project", "model_mapping": map[string]any{"gemini-2.5-flash": "gemini-2.5-flash"}}}
	writer := &chatContentSignalWriter{ResponseRecorder: httptest.NewRecorder(), first: make(chan struct{})}
	c, _ := gin.CreateTestContext(writer)
	body := []byte(`{"model":"gemini-2.5-flash","messages":[{"role":"user","content":"test"}],"stream":true,"stream_options":{"include_usage":true}}`)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body)).WithContext(ctx)
	release := make(chan struct{})
	defer close(release)
	producerDone := make(chan struct{})
	go func() {
		defer close(producerDone)
		defer sink.Close()
		if _, err := io.WriteString(sink, "data: {\"response\":{\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"hello\"}]}}]}}\n\n"); err != nil {
			return
		}
		select {
		case <-release:
		case <-ctx.Done():
			return
		}
		_, _ = io.WriteString(sink, "data: {\"response\":{\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\" world\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":11,\"candidatesTokenCount\":7,\"totalTokenCount\":18}}}\n\n")
	}()
	type outcome struct {
		result *ForwardResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "stream-session")
		done <- outcome{result, err}
	}()
	select {
	case <-writer.first:
	case out := <-done:
		t.Fatalf("stream ended before first content: %v", out.err)
	case <-ctx.Done():
		t.Fatal("first content remained buffered until upstream completion")
	}
	select {
	case <-producerDone:
		t.Fatal("upstream completed before release")
	default:
	}
	select {
	case <-done:
		t.Fatal("forward completed before upstream release")
	default:
	}
	release <- struct{}{}
	var out outcome
	select {
	case out = <-done:
	case <-ctx.Done():
		t.Fatal("stream failed to finish")
	}
	require.NoError(t, out.err)
	require.NotNil(t, out.result)
	require.Equal(t, 11, out.result.Usage.InputTokens)
	require.Equal(t, 7, out.result.Usage.OutputTokens)
	require.NotNil(t, out.result.FirstTokenMs)
	require.Contains(t, writer.Body.String(), `"content":"hello"`)
	require.Contains(t, writer.Body.String(), `"content":" world"`)
	require.Contains(t, writer.Body.String(), `"prompt_tokens":11`)
	require.Contains(t, writer.Body.String(), "data: [DONE]")
	require.Equal(t, 1, upstream.callCount)
}

func TestChatStreamBridgeEarlyTypedErrorDoesNotCommit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
	expected := newAntigravityModelCapacityError(nil, nil)
	consumed := false
	result, err := bridgeStreamingResponse(context.Background(), c, func(context.Context, *gin.Context) (*ForwardResult, error) { return nil, expected }, func(*http.Response) error { consumed = true; return nil })
	require.Nil(t, result)
	require.ErrorIs(t, err, expected)
	require.False(t, consumed)
	require.False(t, c.Writer.Written())
}

func TestChatStreamBridgeCancellationJoinsBlockedProducer(t *testing.T) {
	for _, phase := range []string{"read", "write"} {
		t.Run(phase, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/test", nil).WithContext(ctx)
			started := make(chan struct{})
			finished := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, err := bridgeStreamingResponse(ctx, c, func(forwardCtx context.Context, capture *gin.Context) (*ForwardResult, error) {
					defer close(finished)
					if phase == "read" {
						close(started)
						<-forwardCtx.Done()
						return nil, forwardCtx.Err()
					}
					capture.Writer.WriteHeader(http.StatusOK)
					capture.Writer.Flush()
					close(started)
					_, err := capture.Writer.Write([]byte("blocked"))
					return nil, err
				}, func(resp *http.Response) error { <-ctx.Done(); return ctx.Err() })
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("producer did not start")
			}
			cancel()
			select {
			case err := <-done:
				require.Error(t, err)
			case <-time.After(time.Second):
				t.Fatal("bridge leaked blocked producer")
			}
			select {
			case <-finished:
			default:
				t.Fatal("bridge did not join producer")
			}
		})
	}
}

func TestChatStreamBridgeReadErrorNeverEmitsDone(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
	expected := errors.New("upstream interrupted")
	svc := &GeminiMessagesCompatService{}
	_, err := bridgeStreamingResponse(context.Background(), c, func(_ context.Context, capture *gin.Context) (*ForwardResult, error) {
		_, err := io.WriteString(capture.Writer, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hello\"}]}}]}\n\n")
		if err != nil {
			return nil, err
		}
		return nil, expected
	}, func(resp *http.Response) error {
		_, err := svc.handleChatCompletionsStreamingResponseFromGemini(c, resp, time.Now(), "gemini-test", false, true)
		return err
	})
	require.ErrorIs(t, err, expected)
	require.Contains(t, w.Body.String(), "hello")
	require.NotContains(t, w.Body.String(), "[DONE]")
}

func TestChatStreamBridgePreservesResultAndOps(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
	expected := &ForwardResult{Usage: ClaudeUsage{InputTokens: 14, OutputTokens: 9}, ClientDisconnect: true, ImageCount: 2}
	result, err := bridgeStreamingResponse(context.Background(), c, func(_ context.Context, capture *gin.Context) (*ForwardResult, error) {
		capture.Set("ops_test_observation", "recorded")
		_, err := io.WriteString(capture.Writer, "data")
		return expected, err
	}, func(resp *http.Response) error { _, err := io.Copy(io.Discard, resp.Body); return err })
	require.NoError(t, err)
	require.Same(t, expected, result)
	require.Equal(t, "recorded", c.GetString("ops_test_observation"))
	require.False(t, c.Writer.Written())
}

func TestChatStreamBridgeHTTPErrorIsNotConvertedToSSE(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil)
	expected := errors.New("model unavailable")
	_, err := bridgeStreamingResponse(context.Background(), c, func(_ context.Context, capture *gin.Context) (*ForwardResult, error) {
		capture.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return nil, expected
	}, func(resp *http.Response) error {
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
		_, err := io.Copy(io.Discard, resp.Body)
		return err
	})
	require.ErrorIs(t, err, expected)
	require.False(t, c.Writer.Written())
}

func TestChatStrictStreamRejectsTruncatedEOFAndError(t *testing.T) {
	for _, body := range []string{
		`data: {"candidates":[{"content":{"parts":[{"text":"partial"}]}}]}

`,
		`event: error
data: {"error":"stream_read_error"}

`,
	} {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		svc := &GeminiMessagesCompatService{}
		resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(body))}
		_, err := svc.handleChatCompletionsStreamingResponseFromGemini(c, resp, time.Now(), "gemini-test", false, true, true)
		require.Error(t, err)
		require.NotContains(t, w.Body.String(), "[DONE]")
		if bytes.Contains([]byte(body), []byte("stream_read_error")) {
			require.False(t, c.Writer.Written())
		}
	}
}

func TestChatStrictStreamAcceptsProviderSafetyBlock(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body := `data: {"promptFeedback":{"blockReason":"SAFETY"}}

`
	svc := &GeminiMessagesCompatService{}
	resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(body))}
	_, err := svc.handleChatCompletionsStreamingResponseFromGemini(c, resp, time.Now(), "gemini-test", false, true, true)
	require.NoError(t, err)
	require.Contains(t, w.Body.String(), "[DONE]")
}

func TestChatStreamBridgeCanceledClientRetainsObservedUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/test", nil).WithContext(ctx)
	expected := &ForwardResult{Usage: ClaudeUsage{InputTokens: 13, OutputTokens: 5}}
	result, err := bridgeStreamingResponse(ctx, c, func(forwardCtx context.Context, _ *gin.Context) (*ForwardResult, error) {
		cancel()
		<-forwardCtx.Done()
		return expected, nil
	}, func(*http.Response) error { return nil })
	require.NoError(t, err)
	require.Same(t, expected, result)
	require.True(t, result.ClientDisconnect)
	require.Equal(t, 13, result.Usage.InputTokens)
	require.False(t, c.Writer.Written())
}
