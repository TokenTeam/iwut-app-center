package usecase

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"iwut-app-center/internal/script/port"
	"iwut-app-center/internal/shared"
)

type ScopeSourceWorker struct {
	repository port.ScopeSourceRepository
	authority  port.ScopeSourceAuthority
	digests    port.ScopeSourceDigests
}

func NewScopeSourceWorker(repository port.ScopeSourceRepository, authority port.ScopeSourceAuthority, digests port.ScopeSourceDigests) *ScopeSourceWorker {
	return &ScopeSourceWorker{repository: repository, authority: authority, digests: digests}
}

// RunOne processes one persisted operation. The remote timeout is shorter than the
// lease, and all local acknowledgements still compare the lease token.
func (w *ScopeSourceWorker) RunOne(ctx context.Context, now time.Time) (bool, error) {
	lease, err := w.repository.ClaimScopeSource(ctx, now)
	if err != nil || lease == nil {
		return false, err
	}
	requestDigest, targetDigest, err := w.digests.Digests(lease.Operation)
	if err != nil {
		return true, w.repository.FailScopeSource(ctx, *lease, "INVALID_LOCAL_TARGET", now, now, true)
	}
	remote, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	receipt, err := w.authority.GetScopeSourceOperation(remote, lease.Operation.ID)
	if errors.Is(err, port.ErrScopeSourceReceiptNotFound) {
		receipt, err = w.authority.ApplyScopeSourceState(remote, lease.Operation)
	}
	if errors.Is(err, port.ErrScopeSourceConflict) {
		return true, w.repository.FailScopeSource(ctx, *lease, "SOURCE_CONFLICT", now, now, true)
	}
	if err != nil {
		return true, w.repository.FailScopeSource(ctx, *lease, "AUTH_UNAVAILABLE", now, now.Add(scopeSourceRetry(lease.Attempts)), false)
	}
	if !validScopeSourceReceipt(lease.Operation, requestDigest, targetDigest, receipt) {
		return true, w.repository.FailScopeSource(ctx, *lease, "INVALID_RECEIPT", now, now, true)
	}
	return true, w.repository.CompleteScopeSource(ctx, *lease, receipt, now)
}

// ReconcileConfirmed checks bounded, keyset-ordered pages without rewriting Auth
// from a read result. The exact original operation is the evidence for each item.
func (w *ScopeSourceWorker) ReconcileConfirmed(ctx context.Context, after string, now time.Time) (string, error) {
	const pageSize = 16
	page, err := w.repository.ListConfirmedScopeSources(ctx, after, pageSize)
	if err != nil {
		return after, err
	}
	for _, operation := range page {
		requestDigest, targetDigest, err := w.digests.Digests(operation)
		if err != nil {
			return after, err
		}
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		receipt, err := w.authority.GetScopeSourceOperation(attempt, operation.ID)
		cancel()
		switch {
		case errors.Is(err, port.ErrScopeSourceReceiptNotFound):
			err = w.repository.InvalidateScopeSource(ctx, operation, "RECEIPT_LOST", now)
		case errors.Is(err, port.ErrScopeSourceConflict):
			err = w.repository.InvalidateScopeSource(ctx, operation, "SOURCE_CONFLICT", now)
		case err == nil:
			if receipt.Outcome == port.ScopeSourceSuperseded || !validScopeSourceReceipt(operation, requestDigest, targetDigest, receipt) {
				err = w.repository.InvalidateScopeSource(ctx, operation, "INVALID_RECEIPT", now)
			}
		}
		if err != nil {
			return after, err
		}
		after = operation.Target.AggregateKey()
	}
	if len(page) < pageSize {
		return "", nil
	}
	return after, nil
}

func validScopeSourceReceipt(operation port.ScopeSourceOperation, requestDigest, targetDigest string, receipt port.ScopeSourceReceipt) bool {
	target := operation.Target
	if receipt.OperationID != operation.ID || receipt.RequestDigest != requestDigest ||
		receipt.AggregateKey != target.AggregateKey() ||
		receipt.RequestedSourceRevision != target.SourceRevision ||
		receipt.RequestedTargetDigest != targetDigest ||
		!shared.ValidScriptDigest(requestDigest) || !shared.ValidScriptDigest(targetDigest) ||
		receipt.ResultRevision < 1 {
		return false
	}
	switch receipt.Outcome {
	case port.ScopeSourceApplied, port.ScopeSourceNoChange:
		return receipt.SourceRevision == target.SourceRevision && receipt.TargetDigest == targetDigest
	case port.ScopeSourceSuperseded:
		return target.Kind == port.ResourceState && receipt.SourceRevision > target.SourceRevision && shared.ValidScriptDigest(receipt.TargetDigest)
	default:
		return false
	}
}

func scopeSourceRetry(attempts int64) time.Duration {
	delay := time.Second << min(max(attempts-1, 0), 8)
	return min(5*time.Minute, delay+time.Duration(rand.Int64N(int64(delay))))
}
