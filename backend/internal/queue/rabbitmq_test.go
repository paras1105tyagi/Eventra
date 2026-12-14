package queue

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/rabbitmq"
)

func newRabbitMQ(t *testing.T) *Client {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	ctx := context.Background()

	container, err := rabbitmq.Run(ctx, "rabbitmq:4-management-alpine")
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start rabbitmq: %v", err)
	}
	url, err := container.AmqpURL(ctx)
	if err != nil {
		t.Fatalf("amqp url: %v", err)
	}

	client, err := Connect(url)
	if err != nil {
		t.Fatalf("Connect() returned error: %v", err)
	}
	t.Cleanup(func() { client.Close() })
	return client
}

func receive(t *testing.T, deliveries <-chan amqp.Delivery) amqp.Delivery {
	t.Helper()
	select {
	case d := <-deliveries:
		return d
	case <-time.After(10 * time.Second):
		t.Fatal("no message received within 10s")
		return amqp.Delivery{}
	}
}

func TestPublishConsumeAndDeadLetter(t *testing.T) {
	client := newRabbitMQ(t)
	ctx := context.Background()

	_, deliveries, err := client.Consume("test-consumer", 10)
	if err != nil {
		t.Fatalf("Consume() returned error: %v", err)
	}

	eventID := uuid.New()
	if err := client.PublishEvent(ctx, eventID); err != nil {
		t.Fatalf("PublishEvent() returned error: %v", err)
	}

	d := receive(t, deliveries)
	got, err := DecodeEventMessage(d.Body)
	if err != nil || got != eventID {
		t.Fatalf("DecodeEventMessage() = %v, %v; want %v", got, err, eventID)
	}
	if d.DeliveryMode != amqp.Persistent {
		t.Errorf("delivery mode = %d, want persistent", d.DeliveryMode)
	}

	if err := d.Nack(false, true); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	again := receive(t, deliveries)
	if !again.Redelivered {
		t.Error("requeued message is not marked redelivered")
	}

	if err := again.Nack(false, false); err != nil {
		t.Fatalf("dead-letter: %v", err)
	}

	inspect, err := client.conn.Channel()
	if err != nil {
		t.Fatalf("open channel: %v", err)
	}
	defer inspect.Close()

	deadline := time.Now().Add(10 * time.Second)
	for {
		dead, ok, err := inspect.Get(DeadLetterQueue, true)
		if err != nil {
			t.Fatalf("get from dead-letter queue: %v", err)
		}
		if ok {
			if id, _ := DecodeEventMessage(dead.Body); id != eventID {
				t.Errorf("dead-lettered %v, want %v", id, eventID)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("message never reached the dead-letter queue")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestConnectIsIdempotent(t *testing.T) {
	client := newRabbitMQ(t)

	ch, err := client.conn.Channel()
	if err != nil {
		t.Fatalf("open channel: %v", err)
	}
	defer ch.Close()
	if err := declareTopology(ch); err != nil {
		t.Errorf("declaring the topology a second time failed: %v", err)
	}
}
