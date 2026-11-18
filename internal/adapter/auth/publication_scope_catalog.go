package auth

import (
	"context"
	"errors"

	publicationdomain "iwut-app-center/internal/publication/domain"
	publicationport "iwut-app-center/internal/publication/port"
	"iwut-app-center/internal/shared"
	versiondomain "iwut-app-center/internal/version/domain"
	versionport "iwut-app-center/internal/version/port"
)

type PublicationScopeCatalog struct {
	items *GRPCDraftScopeCatalog
}

func NewPublicationScopeCatalog(items *GRPCDraftScopeCatalog) *PublicationScopeCatalog {
	return &PublicationScopeCatalog{items: items}
}

var _ publicationport.ScopeCatalog = (*PublicationScopeCatalog)(nil)

func (catalog *PublicationScopeCatalog) ValidateScopeEvidence(ctx context.Context, scopes []publicationdomain.ScopeName) ([]shared.ScopeValidationItem, error) {
	values := make([]versiondomain.ScopeName, len(scopes))
	for i, scope := range scopes {
		values[i] = versiondomain.ScopeName(scope)
	}
	items, err := catalog.items.validateItems(ctx, values, true)
	switch {
	case errors.Is(err, versionport.ErrScopeNotRequestable):
		return nil, publicationport.ErrScopeNotRequestable
	case errors.Is(err, versionport.ErrScopeCatalogUnavailable):
		return nil, errors.Join(publicationport.ErrScopeCatalogUnavailable, err)
	default:
		return items, err
	}
}
