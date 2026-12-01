package worker

import (
	"context"
	"errors"
	"time"

	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/model"
	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const (
	walletNoticeInterval   = time.Second
	walletNoticeTimeout    = 30 * time.Second
	walletNoticeBatch      = 20
	walletNoticeItemBudget = 10 * time.Second
	walletNoticeBackoff    = time.Second
	walletNoticeBackoffMax = time.Minute
)

func (w *Workers) RunWallet(ctx context.Context, log *zap.Logger) {
	ticker := time.NewTicker(walletNoticeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, walletNoticeTimeout)
			n, err := w.DeliverWalletNotices(runCtx)
			cancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				log.Error("wallet notices", zap.Error(err), zap.Int("delivered", n))
			} else if n > 0 {
				log.Info("wallet notices", zap.Int("delivered", n))
			}
		}
	}
}

func (w *Workers) DeliverWalletNotices(ctx context.Context) (int, error) {
	ctx, span := tracer.Start(ctx, "wallet.notices")
	defer span.End()

	due, err := w.notices.ListDue(ctx, walletNoticeBatch)
	if err != nil {
		return 0, err
	}

	delivered := 0
	var failures []error
	for _, notice := range due {
		if err := ctx.Err(); err != nil {
			return delivered, errors.Join(append(failures, err)...)
		}
		itemCtx, cancel := context.WithTimeout(ctx, walletNoticeItemBudget)
		err := w.deliverWalletNotice(itemCtx, notice)
		cancel()
		if err != nil {
			failures = append(failures, err)
			continue
		}
		delivered++
	}
	return delivered, errors.Join(failures...)
}

func (w *Workers) deliverWalletNotice(ctx context.Context, notice ports.DueWalletNotice) error {
	outcome := notice.Outcome
	attempt := notice.Attempt
	if notice.Outcome == ports.WalletOutcomeRolledBack && walletSettled(notice.Status) {
		attempt = notice.WalletAttempt
		if attempt < 1 {
			attempt = notice.Attempt
		}
		if err := w.notices.PromoteCommitted(ctx, notice.AllocationID, attempt); err != nil {
			return err
		}
		outcome = ports.WalletOutcomeCommitted
	}

	err := w.wallet.Notify(ctx, ports.WalletOutcome{
		AllocationID: notice.AllocationID,
		Outcome:      outcome,
		Attempt:      attempt,
	})
	if err != nil {
		nextAttempts := notice.Attempts + 1
		if outcome != notice.Outcome || attempt != notice.Attempt {
			nextAttempts = 1
		}
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		deferErr := w.notices.Defer(writeCtx, notice.AllocationID, outcome, attempt, nextAttempts, time.Now().Add(walletBackoff(nextAttempts)))
		if deferErr != nil {
			return deferErr
		}
		return err
	}
	return w.notices.MarkDelivered(ctx, notice.AllocationID, outcome, attempt)
}

func walletSettled(status model.Status) bool {
	return status == model.StatusCommitted || status == model.StatusAllocated || status == model.StatusReleased
}

func walletBackoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	shift := attempts - 1
	if shift > 6 {
		shift = 6
	}
	delay := walletNoticeBackoff * time.Duration(1<<shift)
	if delay <= 0 || delay > walletNoticeBackoffMax {
		return walletNoticeBackoffMax
	}
	return delay
}
