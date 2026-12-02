package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// streamingResponseWriter adapts a synchronous HTTP forwarder to a response body.
// The unbuffered pipe applies backpressure instead of retaining the generated
// response. Only the producer accesses headers; consumers receive a snapshot.
type streamingResponseWriter struct {
	header http.Header
	body   *io.PipeWriter
	ready  chan *http.Response
	wrote  bool
}

func (w *streamingResponseWriter) Header() http.Header { return w.header }

func (w *streamingResponseWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.ready <- &http.Response{StatusCode: status, Header: w.header.Clone()}
}

func (w *streamingResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(p)
}

func (w *streamingResponseWriter) Flush() { w.WriteHeader(http.StatusOK) }

// bridgeStreamingResponse keeps client writes in the caller and isolates the
// forwarder's Gin writer. Returning from consume (including disconnects) closes
// the pipe and cancels upstream I/O before joining the producer. Forwarders must
// honor the supplied context, as net/http requests do.
func bridgeStreamingResponse(
	ctx context.Context,
	c *gin.Context,
	forward func(context.Context, *gin.Context) (*ForwardResult, error),
	consume func(*http.Response) error,
) (*ForwardResult, error) {
	forwardCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if c.Request != nil {
		stop := context.AfterFunc(c.Request.Context(), cancel)
		defer stop()
	}
	reader, writer := io.Pipe()
	ready := make(chan *http.Response, 1)
	bridge := &streamingResponseWriter{header: make(http.Header), body: writer, ready: ready}
	captureBase, _ := gin.CreateTestContext(bridge)
	captureCtx := c.Copy()
	captureCtx.Writer = captureBase.Writer
	if c.Request != nil {
		captureCtx.Request = c.Request.Clone(forwardCtx)
	}

	stopClose := context.AfterFunc(forwardCtx, func() {
		_ = reader.CloseWithError(forwardCtx.Err())
		_ = writer.CloseWithError(forwardCtx.Err())
	})
	defer stopClose()

	var result *ForwardResult
	var forwardErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		result, forwardErr = forward(forwardCtx, captureCtx)
		// Never turn an interrupted upstream stream into a successful EOF/DONE.
		_ = writer.CloseWithError(forwardErr)
		close(ready)
	}()
	defer func() {
		cancel()
		_ = reader.Close()
		<-done
		// Copy observations only after the producer stops. A captured response
		// is not a client commit, so do not copy ResponseCommittedKey.
		for key, value := range captureCtx.Keys {
			if strings.HasPrefix(key, "ops_") {
				c.Set(key, value)
			}
		}
	}()

	var consumeErr error
	select {
	case resp := <-ready:
		if err := forwardCtx.Err(); err != nil {
			consumeErr = err
		} else if resp != nil {
			resp.Body = reader
			consumeErr = consume(resp)
		}
	case <-forwardCtx.Done():
		consumeErr = forwardCtx.Err()
	}
	// Release a producer blocked on Write, or an upstream read after an early
	// consumer return. Join before inspecting the result/telemetry.
	_ = reader.Close()
	cancel()
	<-done
	clientCanceled := ctx.Err() != nil || (c.Request != nil && c.Request.Context().Err() != nil)
	if result != nil && clientCanceled {
		result.ClientDisconnect = true
	}
	if forwardErr != nil {
		if result != nil && clientCanceled {
			return result, nil
		}
		return result, forwardErr
	}
	if consumeErr != nil {
		if result != nil && clientCanceled {
			// Preserve the native forwarder's observed usage for accounting
			// when the client leaves; this is not a successful client response.
			return result, nil
		}
		return result, consumeErr
	}
	if result == nil {
		return nil, fmt.Errorf("stream forwarder returned no result")
	}
	return result, nil
}
