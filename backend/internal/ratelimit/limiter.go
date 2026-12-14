package ratelimit

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

type Limiter interface {
	Allow(ctx context.Context, key string) (Decision, error)
}

type Rule struct {
	PerSecond float64
	Burst     int
}

const redisTimeout = 200 * time.Millisecond

var tokenBucket = redis.NewScript(`
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local now = redis.call('TIME')
local now_ms = tonumber(now[1]) * 1000 + math.floor(tonumber(now[2]) / 1000)

local state = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(state[1])
local ts = tonumber(state[2])
if tokens == nil or ts == nil then
  tokens = burst
  ts = now_ms
end

tokens = math.min(burst, tokens + math.max(0, now_ms - ts) * rate / 1000)

local allowed = 0
local retry_ms = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
else
  retry_ms = math.ceil((1 - tokens) * 1000 / rate)
end

redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', now_ms)
redis.call('PEXPIRE', KEYS[1], math.ceil(burst * 1000 / rate) + 1000)
return {allowed, math.floor(tokens), retry_ms}
`)

type Redis struct {
	client *redis.Client
	rule   Rule
}

func NewRedis(client *redis.Client, rule Rule) *Redis {
	return &Redis{client: client, rule: rule}
}

func (l *Redis) Allow(ctx context.Context, key string) (Decision, error) {
	ctx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()

	result, err := tokenBucket.Run(ctx, l.client, []string{"ratelimit:" + key}, l.rule.PerSecond, l.rule.Burst).Int64Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("run token bucket script: %w", err)
	}
	if len(result) != 3 {
		return Decision{}, fmt.Errorf("token bucket script returned %d values", len(result))
	}
	return Decision{
		Allowed:    result[0] == 1,
		Limit:      l.rule.Burst,
		Remaining:  int(result[1]),
		RetryAfter: time.Duration(result[2]) * time.Millisecond,
	}, nil
}

type bucket struct {
	tokens float64
	last   time.Time
}

type Memory struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rule    Rule
	now     func() time.Time
}

func NewMemory(rule Rule) *Memory {
	return &Memory{buckets: map[string]*bucket{}, rule: rule, now: time.Now}
}

func (l *Memory) Allow(ctx context.Context, key string) (Decision, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: float64(l.rule.Burst), last: now}
		l.buckets[key] = b
	}
	elapsed := max(0, now.Sub(b.last).Seconds())
	b.tokens = math.Min(float64(l.rule.Burst), b.tokens+elapsed*l.rule.PerSecond)
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		return Decision{Allowed: true, Limit: l.rule.Burst, Remaining: int(b.tokens)}, nil
	}
	wait := time.Duration(math.Ceil((1 - b.tokens) / l.rule.PerSecond * float64(time.Second)))
	return Decision{Allowed: false, Limit: l.rule.Burst, RetryAfter: wait}, nil
}

type Fallback struct {
	primary  Limiter
	backup   Limiter
	logger   *slog.Logger
	degraded atomic.Bool
}

func NewFallback(primary, backup Limiter, logger *slog.Logger) *Fallback {
	return &Fallback{primary: primary, backup: backup, logger: logger}
}

func (l *Fallback) Allow(ctx context.Context, key string) (Decision, error) {
	decision, err := l.primary.Allow(ctx, key)
	if err != nil {
		if !l.degraded.Swap(true) {
			l.logger.Warn("redis rate limiter unavailable, using in-memory limits", "error", err)
		}
		return l.backup.Allow(ctx, key)
	}
	if l.degraded.Swap(false) {
		l.logger.Info("redis rate limiter recovered")
	}
	return decision, nil
}
