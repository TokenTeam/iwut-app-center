package domain

import "time"

// ScopeSync describes the current persisted source operation. Confirmation
// describes synchronization only, independently of platform enablement.
type ScopeSync struct {
	ScopeName         string
	SourceRevision    int64
	ConfirmedRevision int64
	ConfirmedDigest   string
	Status            string
	LastAttemptAt     time.Time
	FailureClass      string
	SourceAvailable   bool
	GateReason        string
}

const (
	ScopePending   = "PENDING"
	ScopeConfirmed = "CONFIRMED"
	ScopeBlocked   = "BLOCKED"

	ScopeGateReady                = "READY"
	ScopeGateNotReady             = "NOT_READY"
	ScopeGateSuspended            = "DISTRIBUTION_SUSPENDED"
	ScopeGateNotPublished         = "NOT_PUBLISHED"
	ScopeGatePlatformDisabled     = "PLATFORM_DISABLED"
	ScopeGateAuthorityUnavailable = "AUTHORITY_UNAVAILABLE"
)
