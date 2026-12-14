package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Delivery struct {
	ID         uuid.UUID
	EventID    uuid.UUID
	EventName  string
	Payload    json.RawMessage
	ReceivedAt time.Time
}

type Action interface {
	Type() string
	ValidateConfig(raw json.RawMessage) (json.RawMessage, error)
	Execute(ctx context.Context, config json.RawMessage, delivery Delivery) error
}

type Registry struct {
	actions map[string]Action
	types   []string
}

func NewRegistry(list ...Action) *Registry {
	r := &Registry{actions: make(map[string]Action, len(list))}
	for _, action := range list {
		r.actions[action.Type()] = action
		r.types = append(r.types, action.Type())
	}
	slices.Sort(r.types)
	return r
}

func DefaultRegistry() *Registry {
	return NewRegistry(Webhook{}, Email{})
}

func (r *Registry) ValidateConfig(actionType string, raw json.RawMessage) (json.RawMessage, error) {
	action, ok := r.actions[actionType]
	if !ok {
		return nil, fmt.Errorf("type must be one of: %s", strings.Join(r.types, ", "))
	}
	return action.ValidateConfig(raw)
}

func (r *Registry) Execute(ctx context.Context, actionType string, config json.RawMessage, delivery Delivery) error {
	action, ok := r.actions[actionType]
	if !ok {
		return Permanent(fmt.Errorf("unknown action type %q", actionType))
	}
	return action.Execute(ctx, config, delivery)
}

func decodeConfig[T any](raw json.RawMessage) (T, error) {
	var cfg T
	if len(bytes.TrimSpace(raw)) == 0 {
		return cfg, errors.New("config is required")
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, errors.New("config must be a JSON object with known fields")
	}
	return cfg, nil
}
