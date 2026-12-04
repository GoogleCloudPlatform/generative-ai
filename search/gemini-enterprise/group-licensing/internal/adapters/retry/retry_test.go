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
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models"
)

func TestDo_ImmediateSuccess(t *testing.T) {
	calls := 0
	err := Do(context.Background(), TestConfig(), "test.Op", func() error {
		calls++
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, 1, calls)
}

func TestDo_TransientUnavailable_RecoversOnThirdAttempt(t *testing.T) {
	calls := 0
	err := Do(context.Background(), TestConfig(), "test.Op", func() error {
		calls++
		if calls < 3 {
			return fmt.Errorf("attempt %d: %w", calls, models.ErrAPIUnavailable)
		}
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, 3, calls)
}

func TestDo_TransientRateLimited_ExhaustsRetries(t *testing.T) {
	cfg := TestConfig()
	calls := 0
	err := Do(context.Background(), cfg, "test.Op", func() error {
		calls++
		return fmt.Errorf("attempt %d: %w", calls, models.ErrAPIRateLimited)
	})

	require.Error(t, err)
	assert.ErrorIs(t, err, models.ErrAPIRateLimited)
	assert.Equal(t, 1+cfg.MaxRetries, calls)
}

func TestDo_NonRetryableErrors_FailImmediately(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "ErrInvalidMemberKey", err: models.ErrInvalidMemberKey},
		{name: "ErrLicensesExhausted", err: models.ErrLicensesExhausted},
		{name: "ErrAPIUnauthorized", err: models.ErrAPIUnauthorized},
		{name: "ErrAPINotFound", err: models.ErrAPINotFound},
		{name: "arbitrary error", err: errors.New("unexpected failure")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := Do(context.Background(), TestConfig(), "test.Op", func() error {
				calls++
				return fmt.Errorf("wrapped: %w", tc.err)
			})

			require.Error(t, err)
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, 1, calls, "non-retryable error must not be retried")
		})
	}
}

func TestDo_ContextCancelledDuringBackoff_AbortsImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := Config{
		MaxRetries: 4,
		BaseDelay:  10 * time.Second,
		MaxDelay:   30 * time.Second,
		Jitter:     false,
	}

	calls := 0
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	err := Do(ctx, cfg, "test.Op", func() error {
		calls++
		return models.ErrAPIUnavailable
	})
	elapsed := time.Since(start)

	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, calls, "must abort during first backoff without running remaining attempts")
	assert.Less(t, elapsed, 2*time.Second, "must abort promptly on context cancellation")
}

func TestComputeDelay(t *testing.T) {
	t.Run("exponential doubling and MaxDelay cap without jitter", func(t *testing.T) {
		cfg := Config{
			BaseDelay: 1 * time.Second,
			MaxDelay:  6 * time.Second,
			Jitter:    false,
		}
		tests := []struct {
			attempt int
			want    time.Duration
		}{
			{attempt: 0, want: 1 * time.Second},
			{attempt: 1, want: 2 * time.Second},
			{attempt: 2, want: 4 * time.Second},
			{attempt: 3, want: 6 * time.Second},
			{attempt: 10, want: 6 * time.Second},
		}
		for _, tc := range tests {
			assert.Equal(t, tc.want, computeDelay(cfg, tc.attempt), "attempt %d", tc.attempt)
		}
	})

	t.Run("jitter stays within [0.5*delay, 1.0*delay]", func(t *testing.T) {
		cfg := Config{
			BaseDelay: 1 * time.Second,
			MaxDelay:  30 * time.Second,
			Jitter:    true,
		}
		for attempt := 0; attempt < 4; attempt++ {
			base := (1 * time.Second) << attempt
			minBound := base / 2
			maxBound := base
			for i := 0; i < 200; i++ {
				got := computeDelay(cfg, attempt)
				assert.GreaterOrEqual(t, got, minBound, "attempt %d", attempt)
				assert.LessOrEqual(t, got, maxBound, "attempt %d", attempt)
			}
		}
	})

	t.Run("zero base delay returns zero", func(t *testing.T) {
		assert.Equal(t, time.Duration(0), computeDelay(TestConfig(), 0))
		assert.Equal(t, time.Duration(0), computeDelay(TestConfig(), 3))
	})
}

func TestIsRetryable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil error", err: nil, want: false},
		{name: "context.Canceled", err: context.Canceled, want: false},
		{name: "wrapped context.DeadlineExceeded", err: fmt.Errorf("x: %w", context.DeadlineExceeded), want: false},
		{name: "ErrAPINotFound", err: models.ErrAPINotFound, want: false},
		{name: "wrapped ErrAPIRateLimited", err: fmt.Errorf("rate limit: %w", models.ErrAPIRateLimited), want: true},
		{name: "wrapped ErrAPIUnavailable", err: fmt.Errorf("unavailable: %w", models.ErrAPIUnavailable), want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsRetryable(tc.err))
		})
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	assert.Equal(t, 4, cfg.MaxRetries)
	assert.Equal(t, 1*time.Second, cfg.BaseDelay)
	assert.Equal(t, 30*time.Second, cfg.MaxDelay)
	assert.True(t, cfg.Jitter)
}
