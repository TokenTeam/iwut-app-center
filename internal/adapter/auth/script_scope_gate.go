package auth

import (
	"context"
	"strings"
	"time"

	catalog "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/scope_catalog"

	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
)

var _ port.ScriptScopeGateAuthority = (*GRPCDraftScopeCatalog)(nil)

func (a *GRPCDraftScopeCatalog) ScopeGate(ctx context.Context, local domain.ScopeSync) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result, err := a.client.BatchGetScopeDefinitions(ctx, &catalog.BatchGetScopeDefinitionsRequest{Names: []string{local.ScopeName}})
	if err != nil || len(result.GetResults()) != 1 || result.GetObservedAt() == nil || result.GetObservedAt().CheckValid() != nil {
		return domain.ScopeGateAuthorityUnavailable
	}
	item := result.GetResults()[0]
	if item.GetName() != local.ScopeName {
		return domain.ScopeGateAuthorityUnavailable
	}
	if item.GetNotFound() != nil {
		return domain.ScopeGateNotReady
	}
	definition := item.GetFound()
	resourceID := definition.GetResourceRef().GetScriptResource().GetResourceId()
	source := definition.GetSource()
	if definition.GetName() != local.ScopeName || definition.GetRevision() < 1 ||
		definition.GetUpdatedAt() == nil || definition.GetUpdatedAt().CheckValid() != nil || resourceID == "" ||
		strings.TrimPrefix(local.ScopeName, "script.") != resourceID || source.GetServiceId() != "iwut-app-center" {
		return domain.ScopeGateAuthorityUnavailable
	}
	if source.GetSourceRevision() != local.ConfirmedRevision || source.GetTargetDigest() != local.ConfirmedDigest {
		return domain.ScopeGateNotReady
	}
	if !definition.GetPlatformEnabled() {
		if definition.GetRequestable() || definition.GetAvailable() {
			return domain.ScopeGateAuthorityUnavailable
		}
		return domain.ScopeGatePlatformDisabled
	}
	if !source.GetSourceAvailable() || !definition.GetRequestable() || !definition.GetAvailable() {
		return domain.ScopeGateNotReady
	}
	return domain.ScopeGateReady
}
