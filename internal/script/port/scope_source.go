package port

import (
	"context"
	"errors"
	"time"
)

type ScopeSourceKind string

const (
	ResourceState       ScopeSourceKind = "RESOURCE_STATE"
	ContentRegistration ScopeSourceKind = "CONTENT_REGISTRATION"
)

type ScopeSourceTarget struct {
	Kind           ScopeSourceKind
	ScopeName      string
	ResourceID     string
	SourceRevision int64

	DisplayName       string
	Description       string
	SourceRequestable bool
	SourceAvailable   bool

	Format                 string
	Digest                 string
	ByteLength             int64
	FirstApprovedVersionID string
	ApprovedReviewID       string
	ApprovedDecisionID     string
}

func (target ScopeSourceTarget) AggregateKey() string {
	key := string(target.Kind) + ":" + target.ResourceID
	if target.Kind == ContentRegistration {
		return key + ":" + target.Format + ":" + target.Digest
	}
	return key
}

type ScopeSourceOperation struct {
	ID     string
	Target ScopeSourceTarget
}

type ScopeSourceOutcome string

const (
	ScopeSourceApplied    ScopeSourceOutcome = "APPLIED"
	ScopeSourceNoChange   ScopeSourceOutcome = "NO_CHANGE"
	ScopeSourceSuperseded ScopeSourceOutcome = "SUPERSEDED"
)

type ScopeSourceReceipt struct {
	OperationID             string
	RequestDigest           string
	AggregateKey            string
	RequestedSourceRevision int64
	RequestedTargetDigest   string
	Outcome                 ScopeSourceOutcome
	SourceRevision          int64
	TargetDigest            string
	ResultRevision          int64
}

var (
	ErrScopeSourceReceiptNotFound = errors.New("script scope operation receipt not found")
	ErrScopeSourceConflict        = errors.New("script scope source conflict")
)

type ScopeSourceAuthority interface {
	GetScopeSourceOperation(context.Context, string) (ScopeSourceReceipt, error)
	ApplyScopeSourceState(context.Context, ScopeSourceOperation) (ScopeSourceReceipt, error)
}

type ScopeSourceDigests interface {
	// Digests uses the same versioned encoding as the Auth source endpoint.
	Digests(ScopeSourceOperation) (request, target string, err error)
}

type ScopeSourceLease struct {
	Operation ScopeSourceOperation
	Token     string
	Attempts  int64
}

type ScopeSourceRepository interface {
	ClaimScopeSource(context.Context, time.Time) (*ScopeSourceLease, error)
	CompleteScopeSource(context.Context, ScopeSourceLease, ScopeSourceReceipt, time.Time) error
	FailScopeSource(context.Context, ScopeSourceLease, string, time.Time, time.Time, bool) error
	ListConfirmedScopeSources(context.Context, string, int64) ([]ScopeSourceOperation, error)
	InvalidateScopeSource(context.Context, ScopeSourceOperation, string, time.Time) error
}
