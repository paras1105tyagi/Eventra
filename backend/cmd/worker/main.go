package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/paras1105tyagi/eventra/backend/internal/actions"
	"github.com/paras1105tyagi/eventra/backend/internal/config"
	"github.com/paras1105tyagi/eventra/backend/internal/database"
	"github.com/paras1105tyagi/eventra/backend/internal/executions"
	"github.com/paras1105tyagi/eventra/backend/internal/metrics"
	"github.com/paras1105tyagi/eventra/backend/internal/outbox"
	"github.com/paras1105tyagi/eventra/backend/internal/queue"
	"github.com/paras1105tyagi/eventra/backend/internal/retention"
	"github.com/paras1105tyagi/eventra/backend/internal/worker"
)

const (
	consumerWorkers = 10
	shutdownTimeout = 30 * time.Second
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadWorker()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	logger := newLogger(cfg.Config)

	pool, err := database.NewPool(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	mq, err := queue.Connect(cfg.RabbitMQURL)
	if err != nil {
		return err
	}
	defer mq.Close()
	connClosed := mq.NotifyClose()

	webhookClient := actions.NewWebhookClient()
	if cfg.IsProduction() {
		webhookClient = actions.NewPublicWebhookClient(cfg.WebhookAllowedHosts)
	}
	registry := actions.NewRegistry(
		actions.Webhook{Client: webhookClient},
		actions.Email{SMTPAddr: cfg.SMTPAddr, From: cfg.EmailFrom},
	)
	processor := executions.NewProcessor(pool, registry, logger)
	consumer := worker.NewConsumer(processor, logger)

	tag := "eventra-worker-" + uuid.NewString()
	consumerChannel, deliveries, err := mq.Consume(tag, consumerWorkers)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	workCtx, cancelWork := context.WithCancel(context.Background())
	defer cancelWork()

	publisherDone := make(chan struct{})
	go func() {
		outbox.NewPublisher(pool, mq, logger).Run(ctx)
		close(publisherDone)
	}()

	consumerDone := make(chan struct{})
	go func() {
		consumer.Run(workCtx, deliveries, consumerWorkers)
		close(consumerDone)
	}()

	retriesDone := make(chan struct{})
	go func() {
		processor.RunRetries(ctx, workCtx)
		close(retriesDone)
	}()

	metricsDone := make(chan struct{})
	go func() {
		metrics.Serve(ctx, cfg.MetricsAddr, logger)
		close(metricsDone)
	}()

	retentionDone := make(chan struct{})
	go func() {
		retention.NewCleaner(pool, logger, cfg.EventRetention).Run(ctx)
		close(retentionDone)
	}()

	workDone := make(chan struct{})
	go func() {
		<-consumerDone
		<-retriesDone
		close(workDone)
	}()

	logger.Info("Eventra worker started", "workers", consumerWorkers, "env", cfg.AppEnv, "event_retention", cfg.EventRetention)

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received, finishing in-flight work")
	case amqpErr := <-connClosed:
		runErr = fmt.Errorf("rabbitmq connection closed: %v", amqpErr)
		logger.Error("rabbitmq connection lost", "error", amqpErr)
	}

	stop()
	if runErr == nil {
		if err := consumerChannel.Cancel(tag, false); err != nil {
			logger.Warn("cancel consumer failed", "error", err)
		}
	}
	<-publisherDone
	<-retentionDone
	<-metricsDone

	select {
	case <-workDone:
	case <-time.After(shutdownTimeout):
		logger.Warn("in-flight work did not finish in time, cancelling it")
		cancelWork()
		<-workDone
	}

	if runErr != nil {
		return runErr
	}
	logger.Info("Eventra worker stopped cleanly")
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
