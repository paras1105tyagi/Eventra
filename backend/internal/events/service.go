package events

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
)

const maxIdempotencyKeyLength = 255

var eventNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)

var (
	ErrNotFound            = errors.New("event not found")
	ErrIdempotencyConflict = errors.New("idempotency key was already used with a different request")
)

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

type Event struct {
	ID             uuid.UUID
	EventName      string
	Payload        json.RawMessage
	IdempotencyKey *string
	ReceivedAt     time.Time
}

type IngestInput struct {
	OrganizationID uuid.UUID
	APIKeyID       uuid.UUID
	EventName      string
	Payload        json.RawMessage
	IdempotencyKey string
}

type ListParams struct {
	EventName string
	Before    *uuid.UUID
	Limit     int
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) Ingest(ctx context.Context, in IngestInput) (Event, bool, error) {
	payload, err := validateIngest(in)
	if err != nil {
		return Event{}, false, err
	}

	var idempotencyKey *string
	if in.IdempotencyKey != "" {
		idempotencyKey = &in.IdempotencyKey
	}
	requestHash := hashRequest(in.EventName, payload)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Event{}, false, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	row, err := queries.InsertEvent(ctx, db.InsertEventParams{
		OrganizationID: in.OrganizationID,
		ApiKeyID:       &in.APIKeyID,
		EventName:      in.EventName,
		Payload:        payload,
		IdempotencyKey: idempotencyKey,
		RequestHash:    requestHash,
	})
	if errors.Is(err, pgx.ErrNoRows) && idempotencyKey != nil {
		return s.replay(ctx, queries, in.OrganizationID, *idempotencyKey, requestHash)
	}
	if isUnstorableJSON(err) {
		return Event{}, false, &ValidationError{Field: "payload", Message: "contains characters that cannot be stored, such as \\u0000 or unpaired surrogates"}
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("insert event: %w", err)
	}

	if err := queries.InsertOutbox(ctx, row.ID); err != nil {
		return Event{}, false, fmt.Errorf("insert outbox: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Event{}, false, fmt.Errorf("commit transaction: %w", err)
	}

	return Event{
		ID:             row.ID,
		EventName:      row.EventName,
		IdempotencyKey: idempotencyKey,
		ReceivedAt:     row.ReceivedAt,
	}, true, nil
}

func (s *Service) replay(ctx context.Context, queries *db.Queries, orgID uuid.UUID, key string, requestHash []byte) (Event, bool, error) {
	existing, err := queries.GetEventByIdempotencyKey(ctx, db.GetEventByIdempotencyKeyParams{
		OrganizationID: orgID,
		IdempotencyKey: &key,
	})
	if err != nil {
		return Event{}, false, fmt.Errorf("get event by idempotency key: %w", err)
	}

	if !bytes.Equal(existing.RequestHash, requestHash) {
		return Event{}, false, ErrIdempotencyConflict
	}

	return Event{
		ID:             existing.ID,
		EventName:      existing.EventName,
		IdempotencyKey: &key,
		ReceivedAt:     existing.ReceivedAt,
	}, false, nil
}

func (s *Service) List(ctx context.Context, orgID uuid.UUID, params ListParams) ([]Event, error) {
	var eventName *string
	if params.EventName != "" {
		eventName = &params.EventName
	}

	rows, err := db.New(s.pool).ListEvents(ctx, db.ListEventsParams{
		OrganizationID: orgID,
		EventName:      eventName,
		Before:         params.Before,
		RowLimit:       int32(params.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	events := make([]Event, 0, len(rows))
	for _, row := range rows {
		events = append(events, Event{ID: row.ID, EventName: row.EventName, IdempotencyKey: row.IdempotencyKey, ReceivedAt: row.ReceivedAt})
	}
	return events, nil
}

func (s *Service) Get(ctx context.Context, orgID, eventID uuid.UUID) (Event, error) {
	row, err := db.New(s.pool).GetEvent(ctx, db.GetEventParams{OrganizationID: orgID, ID: eventID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	if err != nil {
		return Event{}, fmt.Errorf("get event: %w", err)
	}

	return Event{
		ID:             row.ID,
		EventName:      row.EventName,
		Payload:        row.Payload,
		IdempotencyKey: row.IdempotencyKey,
		ReceivedAt:     row.ReceivedAt,
	}, nil
}

func ValidEventName(name string) bool {
	return eventNamePattern.MatchString(name)
}

func validateIngest(in IngestInput) ([]byte, error) {
	if !ValidEventName(in.EventName) {
		return nil, &ValidationError{Field: "event_name", Message: "must be 1-100 characters of lowercase letters, digits, '.', '_' or '-', starting with a letter or digit"}
	}

	trimmed := bytes.TrimSpace(in.Payload)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, &ValidationError{Field: "payload", Message: "must be a JSON object"}
	}

	var compacted bytes.Buffer
	if err := json.Compact(&compacted, trimmed); err != nil {
		return nil, &ValidationError{Field: "payload", Message: "must be a JSON object"}
	}

	if len(in.IdempotencyKey) > maxIdempotencyKeyLength || !isVisibleASCII(in.IdempotencyKey) {
		return nil, &ValidationError{Field: "Idempotency-Key", Message: "must be at most 255 printable ASCII characters"}
	}

	return compacted.Bytes(), nil
}

func isVisibleASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '!' || s[i] > '~' {
			return false
		}
	}
	return true
}

func isUnstorableJSON(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "22P05" || pgErr.Code == "22P02" || pgErr.Code == "22021"
}

func hashRequest(eventName string, payload []byte) []byte {
	h := sha256.New()
	h.Write([]byte(eventName))
	h.Write([]byte{0})
	h.Write(payload)
	return h.Sum(nil)
}
