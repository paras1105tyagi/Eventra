package worker

import (
	"context"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/paras1105tyagi/eventra/backend/internal/queue"
)

type Outcome int

const (
	Ack Outcome = iota
	Requeue
	DeadLetter
)

type eventProcessor interface {
	ProcessEvent(ctx context.Context, eventID uuid.UUID) error
}

type Consumer struct {
	processor eventProcessor
	logger    *slog.Logger
}

func NewConsumer(processor eventProcessor, logger *slog.Logger) *Consumer {
	return &Consumer{processor: processor, logger: logger}
}

func (c *Consumer) Decide(ctx context.Context, body []byte, redelivered bool) Outcome {
	eventID, err := queue.DecodeEventMessage(body)
	if err != nil {
		c.logger.Error("malformed message, dead-lettering", "error", err)
		return DeadLetter
	}

	if err := c.processor.ProcessEvent(ctx, eventID); err != nil {
		if ctx.Err() != nil {
			return Requeue
		}
		if redelivered {
			c.logger.Error("event processing failed again, dead-lettering", "event_id", eventID, "error", err)
			return DeadLetter
		}
		c.logger.Warn("event processing failed, requeueing once", "event_id", eventID, "error", err)
		return Requeue
	}
	return Ack
}

func (c *Consumer) Run(ctx context.Context, deliveries <-chan amqp.Delivery, workers int) {
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range deliveries {
				c.settle(d, c.Decide(ctx, d.Body, d.Redelivered))
			}
		}()
	}
	wg.Wait()
}

func (c *Consumer) settle(d amqp.Delivery, outcome Outcome) {
	var err error
	switch outcome {
	case Ack:
		err = d.Ack(false)
	case Requeue:
		err = d.Nack(false, true)
	case DeadLetter:
		err = d.Nack(false, false)
	}
	if err != nil {
		c.logger.Error("settle message failed", "error", err)
	}
}
