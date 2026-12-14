package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paras1105tyagi/eventra/backend/internal/database/db"
	"github.com/paras1105tyagi/eventra/backend/internal/events"
)

const (
	maxNameLength = 100
	maxActions    = 10
)

var (
	ErrNotFound        = errors.New("workflow not found")
	ErrVersionNotFound = errors.New("workflow version not found")
)

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}

type Action struct {
	Type   string          `json:"type"`
	Config json.RawMessage `json:"config"`
}

type Version struct {
	ID        uuid.UUID
	Number    int
	EventName string
	Actions   []Action
	CreatedBy *uuid.UUID
	CreatedAt time.Time
}

type Workflow struct {
	ID            uuid.UUID
	Name          string
	Enabled       bool
	ActiveVersion Version
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Input struct {
	Name      string
	EventName string
	Actions   []Action
}

type actionValidator interface {
	ValidateConfig(actionType string, raw json.RawMessage) (json.RawMessage, error)
}

type Service struct {
	pool      *pgxpool.Pool
	validator actionValidator
}

func NewService(pool *pgxpool.Pool, validator actionValidator) *Service {
	return &Service{pool: pool, validator: validator}
}

func (s *Service) Create(ctx context.Context, orgID, userID uuid.UUID, in Input) (Workflow, error) {
	name, actionsJSON, err := s.validate(in)
	if err != nil {
		return Workflow{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Workflow{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	workflowID, err := queries.CreateWorkflow(ctx, db.CreateWorkflowParams{OrganizationID: orgID, Name: name})
	if err != nil {
		return Workflow{}, fmt.Errorf("create workflow: %w", err)
	}
	if err := addVersion(ctx, queries, workflowID, 1, userID, in.EventName, actionsJSON); err != nil {
		return Workflow{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Workflow{}, fmt.Errorf("commit transaction: %w", err)
	}
	return s.Get(ctx, orgID, workflowID)
}

func (s *Service) Update(ctx context.Context, orgID, userID, workflowID uuid.UUID, in Input) (Workflow, error) {
	name, actionsJSON, err := s.validate(in)
	if err != nil {
		return Workflow{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Workflow{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	if err := lockWorkflow(ctx, queries, orgID, workflowID); err != nil {
		return Workflow{}, err
	}

	next, err := queries.NextWorkflowVersion(ctx, workflowID)
	if err != nil {
		return Workflow{}, fmt.Errorf("next workflow version: %w", err)
	}
	if err := addVersion(ctx, queries, workflowID, next, userID, in.EventName, actionsJSON); err != nil {
		return Workflow{}, err
	}
	if err := queries.SetWorkflowName(ctx, db.SetWorkflowNameParams{ID: workflowID, Name: name}); err != nil {
		return Workflow{}, fmt.Errorf("set workflow name: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Workflow{}, fmt.Errorf("commit transaction: %w", err)
	}
	return s.Get(ctx, orgID, workflowID)
}

func (s *Service) Activate(ctx context.Context, orgID, workflowID uuid.UUID, version int) (Workflow, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Workflow{}, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	queries := db.New(tx)

	if err := lockWorkflow(ctx, queries, orgID, workflowID); err != nil {
		return Workflow{}, err
	}

	versionID, err := queries.GetWorkflowVersionID(ctx, db.GetWorkflowVersionIDParams{WorkflowID: workflowID, Version: int32(version)})
	if errors.Is(err, pgx.ErrNoRows) {
		return Workflow{}, ErrVersionNotFound
	}
	if err != nil {
		return Workflow{}, fmt.Errorf("get workflow version: %w", err)
	}

	if err := queries.SetActiveVersion(ctx, db.SetActiveVersionParams{ID: workflowID, ActiveVersionID: &versionID}); err != nil {
		return Workflow{}, fmt.Errorf("set active version: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Workflow{}, fmt.Errorf("commit transaction: %w", err)
	}
	return s.Get(ctx, orgID, workflowID)
}

func (s *Service) Get(ctx context.Context, orgID, workflowID uuid.UUID) (Workflow, error) {
	row, err := db.New(s.pool).GetWorkflow(ctx, db.GetWorkflowParams{OrganizationID: orgID, ID: workflowID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Workflow{}, ErrNotFound
	}
	if err != nil {
		return Workflow{}, fmt.Errorf("get workflow: %w", err)
	}
	return toWorkflow(row)
}

func (s *Service) List(ctx context.Context, orgID uuid.UUID) ([]Workflow, error) {
	rows, err := db.New(s.pool).ListWorkflows(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list workflows: %w", err)
	}

	workflows := make([]Workflow, 0, len(rows))
	for _, row := range rows {
		workflow, err := toWorkflow(db.GetWorkflowRow(row))
		if err != nil {
			return nil, err
		}
		workflows = append(workflows, workflow)
	}
	return workflows, nil
}

func (s *Service) ListVersions(ctx context.Context, orgID, workflowID uuid.UUID) ([]Version, error) {
	if _, err := s.Get(ctx, orgID, workflowID); err != nil {
		return nil, err
	}

	rows, err := db.New(s.pool).ListWorkflowVersions(ctx, workflowID)
	if err != nil {
		return nil, fmt.Errorf("list workflow versions: %w", err)
	}

	versions := make([]Version, 0, len(rows))
	for _, row := range rows {
		version, err := toVersion(row.ID, row.Version, row.EventName, row.Actions, row.CreatedBy, row.CreatedAt)
		if err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, nil
}

func (s *Service) SetEnabled(ctx context.Context, orgID, workflowID uuid.UUID, enabled bool) (Workflow, error) {
	affected, err := db.New(s.pool).SetWorkflowEnabled(ctx, db.SetWorkflowEnabledParams{
		OrganizationID: orgID,
		ID:             workflowID,
		Enabled:        enabled,
	})
	if err != nil {
		return Workflow{}, fmt.Errorf("set workflow enabled: %w", err)
	}
	if affected == 0 {
		return Workflow{}, ErrNotFound
	}
	return s.Get(ctx, orgID, workflowID)
}

func (s *Service) Archive(ctx context.Context, orgID, workflowID uuid.UUID) error {
	affected, err := db.New(s.pool).ArchiveWorkflow(ctx, db.ArchiveWorkflowParams{OrganizationID: orgID, ID: workflowID})
	if err != nil {
		return fmt.Errorf("archive workflow: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) validate(in Input) (string, []byte, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		return "", nil, &ValidationError{Field: "name", Message: "must be 1-100 characters with no control characters"}
	}

	if !events.ValidEventName(in.EventName) {
		return "", nil, &ValidationError{Field: "event_name", Message: "must be 1-100 characters of lowercase letters, digits, '.', '_' or '-', starting with a letter or digit"}
	}

	if len(in.Actions) == 0 || len(in.Actions) > maxActions {
		return "", nil, &ValidationError{Field: "actions", Message: fmt.Sprintf("must contain between 1 and %d actions", maxActions)}
	}

	normalized := make([]Action, 0, len(in.Actions))
	for i, action := range in.Actions {
		config, err := s.validator.ValidateConfig(action.Type, action.Config)
		if err != nil {
			return "", nil, &ValidationError{Field: fmt.Sprintf("actions[%d]", i), Message: err.Error()}
		}
		normalized = append(normalized, Action{Type: action.Type, Config: config})
	}

	actionsJSON, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, fmt.Errorf("encode actions: %w", err)
	}
	return name, actionsJSON, nil
}

func lockWorkflow(ctx context.Context, queries *db.Queries, orgID, workflowID uuid.UUID) error {
	_, err := queries.LockWorkflow(ctx, db.LockWorkflowParams{OrganizationID: orgID, ID: workflowID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock workflow: %w", err)
	}
	return nil
}

func addVersion(ctx context.Context, queries *db.Queries, workflowID uuid.UUID, version int32, userID uuid.UUID, eventName string, actionsJSON []byte) error {
	versionID, err := queries.CreateWorkflowVersion(ctx, db.CreateWorkflowVersionParams{
		WorkflowID: workflowID,
		Version:    version,
		EventName:  eventName,
		Actions:    actionsJSON,
		CreatedBy:  &userID,
	})
	if err != nil {
		return fmt.Errorf("create workflow version: %w", err)
	}

	if err := queries.SetActiveVersion(ctx, db.SetActiveVersionParams{ID: workflowID, ActiveVersionID: &versionID}); err != nil {
		return fmt.Errorf("set active version: %w", err)
	}
	return nil
}

func toWorkflow(row db.GetWorkflowRow) (Workflow, error) {
	version, err := toVersion(row.VersionID, row.Version, row.EventName, row.Actions, row.VersionCreatedBy, row.VersionCreatedAt)
	if err != nil {
		return Workflow{}, err
	}
	return Workflow{
		ID:            row.ID,
		Name:          row.Name,
		Enabled:       row.Enabled,
		ActiveVersion: version,
		CreatedAt:     row.CreatedAt,
		UpdatedAt:     row.UpdatedAt,
	}, nil
}

func toVersion(id uuid.UUID, number int32, eventName string, actionsJSON []byte, createdBy *uuid.UUID, createdAt time.Time) (Version, error) {
	var actions []Action
	if err := json.Unmarshal(actionsJSON, &actions); err != nil {
		return Version{}, fmt.Errorf("decode workflow actions: %w", err)
	}
	return Version{
		ID:        id,
		Number:    int(number),
		EventName: eventName,
		Actions:   actions,
		CreatedBy: createdBy,
		CreatedAt: createdAt,
	}, nil
}
