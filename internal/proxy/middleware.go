package proxy

import (
	"net/http"
	"strings"

	"golang.org/x/time/rate"
)

// tenants represents a mock database of valid API keys and their rate limits.
// In a production environment, this would be fetched from Redis or PostgreSQL.
// We use the Token Bucket algorithm (golang.org/x/time/rate) for efficient rate limiting.
var tenants = map[string]*rate.Limiter{
	"sk-tenant-123": rate.NewLimiter(rate.Limit(5), 10), // 5 req/sec, burst of 10
	"sk-tenant-456": rate.NewLimiter(rate.Limit(2), 5),  // 2 req/sec, burst of 5
}

// AuthAndRateLimit is a middleware that validates the Tenant API key and applies rate limits.
func AuthAndRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		apiKey := strings.TrimPrefix(authHeader, "Bearer ")

		limiter, exists := tenants[apiKey]
		if !exists {
			http.Error(w, `{"error": "Unauthorized: invalid API key"}`, http.StatusUnauthorized)
			return
		}

		// Check if the current tenant has exceeded their allowed quota
		if !limiter.Allow() {
			http.Error(w, `{"error": "Too Many Requests: rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}

		next(w, r)
	}
}