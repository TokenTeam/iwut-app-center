package auth

import (
	"context"
	"errors"

	reviewdomain "iwut-app-center/internal/review/domain"
	reviewport "iwut-app-center/internal/review/port"
	"iwut-app-center/internal/shared"
	versiondomain "iwut-app-center/internal/version/domain"
	versionport "iwut-app-center/internal/version/port"
)

type ReviewScopeCatalog struct {
	items *GRPCDraftScopeCatalog
}

func NewReviewScopeCatalog(items *GRPCDraftScopeCatalog) *ReviewScopeCatalog {
	return &ReviewScopeCatalog{items: items}
}

var _ reviewport.ScopeCatalog = (*ReviewScopeCatalog)(nil)

func (catalog *ReviewScopeCatalog) ValidateScopeEvidence(ctx context.Context, scopes []reviewdomain.ScopeName) ([]shared.ScopeValidationItem, error) {
	values := make([]versiondomain.ScopeName, len(scopes))
	for i, scope := range scopes {
		values[i] = versiondomain.ScopeName(scope)
	}
	items, err := catalog.items.validateItems(ctx, values, false)
	switch {
	case errors.Is(err, versionport.ErrScopeNotRequestable):
		return nil, reviewport.ErrScopeNotRequestable
	case errors.Is(err, versionport.ErrScopeCatalogUnavailable):
		return nil, errors.Join(reviewport.ErrScopeCatalogUnavailable, err)
	default:
		return items, err
	}
}
