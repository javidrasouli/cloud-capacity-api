package usecase

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const (
	maxAttempts = 3
	baseBackoff = 20 * time.Millisecond
	maxBackoff  = 200 * time.Millisecond
)

func isRetryable(err error) bool {
	return errors.Is(err, ports.ErrBusy) ||
		errors.Is(err, ports.ErrClientRequestTaken) ||
		errors.Is(err, ports.ErrRetryableTx)
}

func retry[T any](
	ctx context.Context,
	fn func() (T, error),
) (T, error) {

	var zero T

	for attempt := range maxAttempts {

		if err := ctx.Err(); err != nil {
			return zero, err
		}

		result, err := fn()

		if err == nil {
			return result, nil
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}

		if !isRetryable(err) ||
			attempt == maxAttempts-1 {

			return zero, err
		}

		delay := min(
			baseBackoff*(1<<attempt),
			maxBackoff,
		)

		// Full jitter.
		delay = time.Duration(
			rand.Int64N(int64(delay) + 1),
		)

		if err := waitContext(ctx, delay); err != nil {
			return zero, err
		}
	}

	return zero, ports.ErrBusy
}

func waitContext(
	ctx context.Context,
	delay time.Duration,
) error {

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()

	case <-timer.C:
		return nil
	}
}
