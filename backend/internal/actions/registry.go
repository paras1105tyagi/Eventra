package actions

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type Action interface {
	Type() string
	ValidateConfig(raw json.RawMessage) (json.RawMessage, error)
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
