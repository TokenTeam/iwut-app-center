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
	_, err := a.validateItems(ctx, names, false)
	return err
}

func (a *GRPCDraftScopeCatalog) validateItems(ctx context.Context, names []domain.ScopeName, requireAvailable bool) ([]shared.ScopeValidationItem, error) {
	if len(names) == 0 {
		return []shared.ScopeValidationItem{}, nil
	}
	if len(names) > 32 {
		return nil, port.ErrScopeNotRequestable
	}
	if a == nil {
		return nil, port.ErrScopeCatalogUnavailable
	}
	keys := make([]string, len(names))
	for i, name := range names {
		keys[i] = string(name)
	}
	slices.Sort(keys)
	response, err := a.client.BatchGetScopeDefinitions(ctx, &catalog.BatchGetScopeDefinitionsRequest{Names: keys})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", port.ErrScopeCatalogUnavailable, err)
	}
	observed := response.GetObservedAt()
	if observed == nil || observed.CheckValid() != nil || len(response.GetResults()) != len(keys) {
		return nil, port.ErrScopeCatalogUnavailable
	}
	denied := false
	evidence := make([]shared.ScopeValidationItem, 0, len(keys))
	for i, item := range response.GetResults() {
		if item.GetName() != keys[i] {
			return nil, port.ErrScopeCatalogUnavailable
		}
		switch result := item.GetResult().(type) {
		case *catalog.ScopeDefinitionResult_Found:
			definition := result.Found
			if definition.GetName() != keys[i] || definition.GetRevision() < 1 || definition.GetUpdatedAt() == nil || definition.GetUpdatedAt().CheckValid() != nil {
				return nil, port.ErrScopeCatalogUnavailable
			}
			if strings.HasPrefix(keys[i], "script.") {
				resource := definition.GetResourceRef().GetScriptResource().GetResourceId()
				source := definition.GetSource()
				if resource == "" || keys[i] != "script."+resource || source.GetServiceId() != "iwut-app-center" || source.GetSourceRevision() < 1 || !shared.ValidScriptDigest(source.GetTargetDigest()) {
					return nil, port.ErrScopeCatalogUnavailable
				}
			} else if definition.GetResourceRef() != nil || definition.GetSource() != nil {
				return nil, port.ErrScopeCatalogUnavailable
			}
			denied = denied || !definition.GetRequestable() || requireAvailable && !definition.GetAvailable()
			evidence = append(evidence, shared.ScopeValidationItem{Name: keys[i], Revision: definition.GetRevision(),
				Requestable: definition.GetRequestable(), Available: definition.GetAvailable(),
				SourceRevision: definition.GetSource().GetSourceRevision(), SourceDigest: definition.GetSource().GetTargetDigest()})
		case *catalog.ScopeDefinitionResult_NotFound:
			if result.NotFound == nil {
				return nil, port.ErrScopeCatalogUnavailable
			}
			denied = true
		default:
			return nil, port.ErrScopeCatalogUnavailable
		}
	}
	if denied {
		return nil, port.ErrScopeNotRequestable
	}
	return evidence, nil
}

var _ port.DraftScopeCatalog = (*GRPCDraftScopeCatalog)(nil)
