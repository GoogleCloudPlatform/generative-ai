/*
Copyright © 2026 Google LLC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package retry

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand/v2"
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/middleware"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models"
)

// Config controls the retry behavior for transient API errors in the adapter layer.
type Config struct {
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
	Jitter     bool
}

// DefaultConfig returns the production exponential backoff configuration:
// 1 initial attempt + up to 4 retries (5 total attempts), 1s base delay
// (1s, 2s, 4s, 8s), 30s cap, with jitter enabled.
func DefaultConfig() Config {
	return Config{
		MaxRetries: 4,
		BaseDelay:  1 * time.Second,
		MaxDelay:   30 * time.Second,
		Jitter:     true,
	}
}

// TestConfig returns a zero-delay retry configuration for unit tests so that
// adapter retry paths execute deterministically with 0ms sleep.
func TestConfig() Config {
	return Config{
		MaxRetries: 4,
		BaseDelay:  0,
		MaxDelay:   0,
		Jitter:     false,
	}
}

// IsRetryable reports whether err represents a transient API error (429 rate
// limit or 5xx/unavailable server error) that should be retried with backoff.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return errors.Is(err, models.ErrAPIRateLimited) || errors.Is(err, models.ErrAPIUnavailable)
}

// Do executes fn and retries on transient API errors according to cfg.
// It checks ctx.Err() before every attempt and honors ctx.Done() during backoff
// sleeps, aborting immediately on cancellation. Each retry logs a structured
// WARN message without PII.
func Do(ctx context.Context, cfg Config, operation string, fn func() error) error {
	maxRetries := cfg.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err

		if !IsRetryable(err) || attempt == maxRetries {
			return err
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		delay := computeDelay(cfg, attempt)
		middleware.LoggerFromContext(ctx).WarnContext(ctx,
			"transient API error, retrying with exponential backoff",
			slog.String("operation", operation),
			slog.Int("attempt", attempt+1),
			slog.Int("max_retries", maxRetries),
			slog.Int64("backoff_ms", delay.Milliseconds()),
			slog.Any("error", err),
		)

		if delay <= 0 {
			continue
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	return lastErr
}

// computeDelay calculates the backoff duration for the given 0-based retry
// index using exponential doubling, capped at cfg.MaxDelay. When cfg.Jitter is
// true, the delay is randomized uniformly within [0.5*delay, 1.0*delay].
func computeDelay(cfg Config, attempt int) time.Duration {
	if cfg.BaseDelay <= 0 {
		return 0
	}
	if attempt < 0 {
		attempt = 0
	}

	delay := cfg.BaseDelay
	for i := 0; i < attempt; i++ {
		if cfg.MaxDelay > 0 && delay >= cfg.MaxDelay {
			delay = cfg.MaxDelay
			break
		}
		if delay > math.MaxInt64/2 {
			delay = time.Duration(math.MaxInt64)
			break
		}
		delay *= 2
	}

	if cfg.MaxDelay > 0 && delay > cfg.MaxDelay {
		delay = cfg.MaxDelay
	}

	if cfg.Jitter && delay > 0 {
		minDelay := (delay + 1) / 2
		span := delay - minDelay
		if span > 0 {
			delay = minDelay + time.Duration(rand.Int64N(int64(span)+1))
		}
	}

	return delay
}
