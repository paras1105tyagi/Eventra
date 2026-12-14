package executions

import (
	"context"
	"time"
)

const (
	retryBatchSize    = maxParallelActions
	retryPollInterval = time.Second
)

func (p *Processor) RunRetries(ctx, work context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		n, err := p.RunDue(work, retryBatchSize)
		if err != nil && work.Err() == nil {
			p.logger.Error("running due actions failed", "error", err)
		}

		next := retryPollInterval
		if err == nil && n == retryBatchSize {
			next = 0
		}
		timer.Reset(next)
	}
}
