package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
)

type fakeProcessor struct {
	err    error
	gotID  uuid.UUID
	called bool
}

func (f *fakeProcessor) ProcessEvent(ctx context.Context, eventID uuid.UUID) error {
	f.called = true
	f.gotID = eventID
	return f.err
}

func TestDecide(t *testing.T) {
	eventID := uuid.New()
	validBody := []byte(`{"event_id":"` + eventID.String() + `"}`)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name        string
		ctx         context.Context
		body        []byte
		redelivered bool
		err         error
		want        Outcome
	}{
		{name: "processed", ctx: context.Background(), body: validBody, want: Ack},
		{name: "first failure is requeued", ctx: context.Background(), body: validBody, err: errors.New("db down"), want: Requeue},
		{name: "second failure is dead-lettered", ctx: context.Background(), body: validBody, redelivered: true, err: errors.New("db down"), want: DeadLetter},
		{name: "shutdown requeues even when redelivered", ctx: cancelled, body: validBody, redelivered: true, err: context.Canceled, want: Requeue},
		{name: "malformed json", ctx: context.Background(), body: []byte(`not json`), want: DeadLetter},
		{name: "missing event id", ctx: context.Background(), body: []byte(`{}`), want: DeadLetter},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			processor := &fakeProcessor{err: tc.err}
			consumer := NewConsumer(processor, slog.New(slog.NewTextHandler(io.Discard, nil)))

			if got := consumer.Decide(tc.ctx, tc.body, tc.redelivered); got != tc.want {
				t.Errorf("Decide() = %v, want %v", got, tc.want)
			}
			if tc.want == Ack && processor.gotID != eventID {
				t.Errorf("processed event %v, want %v", processor.gotID, eventID)
			}
			if tc.want == DeadLetter && tc.err == nil && processor.called {
				t.Error("a malformed message reached the processor")
			}
		})
	}
}
