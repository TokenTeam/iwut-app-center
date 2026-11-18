package auth

import (
	"context"
	"fmt"
	"slices"
	"strings"

	catalog "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/scope_catalog"
	"google.golang.org/grpc"

	"iwut-app-center/internal/shared"
	"iwut-app-center/internal/version/domain"
	"iwut-app-center/internal/version/port"
)

// GRPCDraftScopeCatalog validates author-declared ordinary scopes using the
// bounded item API. Script declarations use exact local version facts.
type GRPCDraftScopeCatalog struct {
	client catalog.ScopeCatalogClient
}

func NewGRPCDraftScopeCatalog(conn *grpc.ClientConn) *GRPCDraftScopeCatalog {
	return &GRPCDraftScopeCatalog{client: catalog.NewScopeCatalogClient(conn)}
}

func (a *GRPCDraftScopeCatalog) ValidateDraftScopes(ctx context.Context, names []domain.ScopeName) error {
	return a.validateItems(ctx, names, false)
}

func (a *GRPCDraftScopeCatalog) validateItems(ctx context.Context, names []domain.ScopeName, requireAvailable bool) error {
	if len(names) == 0 {
		return nil
	}
	if len(names) > 32 {
		return port.ErrScopeNotRequestable
	}
	keys := make([]string, len(names))
	for i, name := range names {
		keys[i] = string(name)
	}
	slices.Sort(keys)
	response, err := a.client.BatchGetScopeDefinitions(ctx, &catalog.BatchGetScopeDefinitionsRequest{Names: keys})
	if err != nil {
		return fmt.Errorf("%w: %w", port.ErrScopeCatalogUnavailable, err)
	}
	observed := response.GetObservedAt()
	if observed == nil || observed.CheckValid() != nil || len(response.GetResults()) != len(keys) {
		return port.ErrScopeCatalogUnavailable
	}
	denied := false
	for i, item := range response.GetResults() {
		if item.GetName() != keys[i] {
			return port.ErrScopeCatalogUnavailable
		}
		switch result := item.GetResult().(type) {
		case *catalog.ScopeDefinitionResult_Found:
			definition := result.Found
			if definition.GetName() != keys[i] || definition.GetRevision() < 1 || definition.GetUpdatedAt() == nil || definition.GetUpdatedAt().CheckValid() != nil {
				return port.ErrScopeCatalogUnavailable
			}
			if strings.HasPrefix(keys[i], "script.") {
				resource := definition.GetResourceRef().GetScriptResource().GetResourceId()
				source := definition.GetSource()
				if resource == "" || keys[i] != "script."+resource || source.GetServiceId() != "iwut-app-center" || source.GetSourceRevision() < 1 || !shared.ValidScriptDigest(source.GetTargetDigest()) {
					return port.ErrScopeCatalogUnavailable
				}
				denied = denied || requireAvailable && !definition.GetAvailable()
			} else if definition.GetResourceRef() != nil || definition.GetSource() != nil {
				return port.ErrScopeCatalogUnavailable
			}
			denied = denied || !definition.GetRequestable()
		case *catalog.ScopeDefinitionResult_NotFound:
			if result.NotFound == nil {
				return port.ErrScopeCatalogUnavailable
			}
			denied = true
		default:
			return port.ErrScopeCatalogUnavailable
		}
	}
	if denied {
		return port.ErrScopeNotRequestable
	}
	return nil
}

var _ port.DraftScopeCatalog = (*GRPCDraftScopeCatalog)(nil)

func (a *GRPCDraftScopeCatalog) validateScriptItems(ctx context.Context, scopes []domain.ScopeName, requireAvailable bool) ([]domain.ScopeName, error) {
	ordinary := make([]domain.ScopeName, 0, len(scopes))
	script := make([]domain.ScopeName, 0, len(scopes))
	for _, name := range scopes {
		if strings.HasPrefix(string(name), "script.") {
			script = append(script, name)
		} else {
			ordinary = append(ordinary, name)
		}
	}
	if len(script) == 0 {
		return ordinary, nil
	}
	if a == nil {
		return nil, port.ErrScopeCatalogUnavailable
	}
	return ordinary, a.validateItems(ctx, script, requireAvailable)
}
