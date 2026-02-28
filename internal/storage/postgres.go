package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStorage manages the database connection pool.
type PostgresStorage struct {
	pool *pgxpool.Pool
}

// NewPostgresStorage initializes a new pgx connection pool.
// We use a pool instead of a single connection to handle high concurrent throughput.
func NewPostgresStorage(ctx context.Context, connString string) (*PostgresStorage, error) {
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		return nil, fmt.Errorf("unable to connect to database: %w", err)
	}

	// Ping to ensure the database is reachable before starting the server
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("database ping failed: %w", err)
	}

	return &PostgresStorage{pool: pool}, nil
}

// SaveEvent inserts an audit record asynchronously.
// It is designed to be called in a goroutine to prevent blocking the main HTTP thread.
func (s *PostgresStorage) SaveEvent(ctx context.Context, event map[string]interface{}) error {
	query := `
		INSERT INTO audit_logs (event_id, timestamp, latency_ms, request_hash)
		VALUES ($1, $2, $3, $4)
	`
	_, err := s.pool.Exec(ctx, query,
		event["event_id"],
		event["timestamp"],
		event["latency_ms"],
		event["request_hash"],
	)
	return err
}

// GetEvent retrieves a specific evidence pack by its event ID.
func (s *PostgresStorage) GetEvent(ctx context.Context, id string) (map[string]interface{}, error) {
	query := `SELECT event_id, timestamp, latency_ms, request_hash FROM audit_logs WHERE event_id = $1`

	var eventID, reqHash string
	var timestamp time.Time
	var latencyMs int64

	err := s.pool.QueryRow(ctx, query, id).Scan(&eventID, &timestamp, &latencyMs, &reqHash)
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"event_id":     eventID,
		"timestamp":    timestamp,
		"latency_ms":   latencyMs,
		"request_hash": reqHash,
	}, nil
}