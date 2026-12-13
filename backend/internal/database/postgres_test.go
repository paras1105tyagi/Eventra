package database

import (
	"context"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func TestNewPoolRejectsInvalidURL(t *testing.T) {
	_, err := NewPool(context.Background(), "not a database url")
	if err == nil {
		t.Fatal("NewPool() returned nil error, want an error")
	}
}

func TestNewPoolFailsWhenDatabaseUnreachable(t *testing.T) {
	_, err := NewPool(context.Background(), "postgres://user:pass@127.0.0.1:1/db?sslmode=disable")
	if err == nil {
		t.Fatal("NewPool() returned nil error, want an error")
	}
}

func TestNewPoolConnectsToPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	ctx := context.Background()

	container, err := postgres.Run(ctx, "postgres:18-alpine",
		postgres.WithDatabase("eventra_test"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		postgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}

	databaseURL, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("get connection string: %v", err)
	}

	pool, err := NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatalf("NewPool() returned error: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Errorf("Ping() returned error: %v", err)
	}
}
