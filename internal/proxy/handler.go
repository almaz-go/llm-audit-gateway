package proxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// EventStorage abstracts the database layer, allowing for easy mocking during unit tests.
type EventStorage interface {
	SaveEvent(ctx context.Context, event map[string]interface{}) error
	GetEvent(ctx context.Context, id string) (map[string]interface{}, error)
}

// RetryTransport implements a custom http.RoundTripper.
// It intercepts the outgoing request to provide safe retries and timeout handling.
type RetryTransport struct {
	Base       http.RoundTripper
	MaxRetries int
}

func (t *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var resp *http.Response
	var err error

	for i := 0; i <= t.MaxRetries; i++ {
		// Restore the request body for retry attempts
		if req.GetBody != nil {
			req.Body, _ = req.GetBody()
		}

		resp, err = t.Base.RoundTrip(req)
		// Return immediately if successful or if it's a client error (4xx)
		if err == nil && resp.StatusCode < 500 {
			return resp, nil
		}

		time.Sleep(time.Millisecond * 200) // Exponential backoff should be implemented here for prod
	}
	return resp, err
}

// responseInterceptor wraps the standard http.ResponseWriter.
// It allows us to compute the SHA-256 hash of the response payload on the fly.
type responseInterceptor struct {
	http.ResponseWriter
	statusCode int
	respHash   hash.Hash
}

func (w *responseInterceptor) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseInterceptor) Write(b []byte) (int, error) {
	w.respHash.Write(b) // Update the hash with the current chunk
	return w.ResponseWriter.Write(b) // Pass the chunk to the client immediately
}

// Flush implements the http.Flusher interface.
// This is critical for LLM integrations to support Server-Sent Events (Streaming) properly.
func (w *responseInterceptor) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Gateway orchestrates the reverse proxy, logging, and metrics.
type Gateway struct {
	proxy   *httputil.ReverseProxy
	storage EventStorage
	logger  *slog.Logger
}

// NewGateway initializes the proxy with our custom RetryTransport.
func NewGateway(target string, storage EventStorage, logger *slog.Logger) (*Gateway, error) {
	targetURL, _ := url.Parse(target)
	proxy := httputil.NewSingleHostReverseProxy(targetURL)

	proxy.Transport = &RetryTransport{
		Base:       http.DefaultTransport,
		MaxRetries: 2,
	}

	return &Gateway{
		proxy:   proxy,
		storage: storage,
		logger:  logger,
	}, nil
}

// HandleChat proxies the /v1/chat/completions endpoint, generating audit trails.
func (g *Gateway) HandleChat(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	eventID := fmt.Sprintf("evt_%d", time.Now().UnixNano())

	// Read and buffer the request body to generate the request_hash
	bodyBytes, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
	reqHash := fmt.Sprintf("%x", sha256.Sum256(bodyBytes))

	interceptor := &responseInterceptor{
		ResponseWriter: w,
		statusCode:     http.StatusOK,
		respHash:       sha256.New(),
	}

	g.logger.Info("proxying request", "event_id", eventID)

	// Forward the request to the upstream LLM provider
	g.proxy.ServeHTTP(interceptor, r)

	latency := time.Since(start).Milliseconds()
	finalRespHash := fmt.Sprintf("%x", interceptor.respHash.Sum(nil))

	// Persist the Evidence Pack asynchronously to maintain near-zero latency overhead
	go func() {
		event := map[string]interface{}{
			"event_id":      eventID,
			"timestamp":     time.Now().UTC(),
			"latency_ms":    latency,
			"request_hash":  reqHash,
			"response_hash": finalRespHash,
			"status":        interceptor.statusCode,
		}
		if err := g.storage.SaveEvent(context.Background(), event); err != nil {
			g.logger.Error("failed to save event", "error", err)
		}
	}()
}

// HandleExport retrieves and serves the generated Evidence Pack as JSON.
func (g *Gateway) HandleExport(w http.ResponseWriter, r *http.Request) {
	eventID := r.URL.Query().Get("id")
	event, err := g.storage.GetEvent(context.Background(), eventID)
	if err != nil {
		http.Error(w, "Event not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"evidence_pack": event})
}