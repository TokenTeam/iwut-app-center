package mongo

import (
	"context"
	"errors"
	"time"

	oauth "iwut-app-center/internal/oauthclient/domain"
	oauthport "iwut-app-center/internal/oauthclient/port"
	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
)

var _ port.ScriptExecutionReader = (*ScriptDistributionRepository)(nil)

func (r *ScriptDistributionRepository) GetScriptExecutionContent(ctx context.Context, authorization port.ScriptExecutionAuthorization, at time.Time) (domain.ApplicationScriptContent, error) {
	return withScriptTransaction(ctx, r.db, func(tx context.Context) (domain.ApplicationScriptContent, error) {
		var empty domain.ApplicationScriptContent
		target := authorization.Target
		provider := NewOAuthProviderRepository(r.db, nil)
		id, channel := oauth.ClientID(authorization.ClientID), oauth.Channel(target.Channel)
		client, err := provider.clientConfiguration(tx, id, true)
		if err != nil {
			return empty, executionRuntimeError(err)
		}
		if client.ApplicationID != target.ApplicationID || client.AuthorizationEpoch != authorization.ClientEpoch {
			return empty, domain.ErrScriptContentUnavailable
		}
		runtime, err := provider.resolveRuntimeSnapshot(tx, id, channel, target.RPCAPIMajor, client.RegistrationRevision, at)
		if err != nil {
			return empty, executionRuntimeError(err)
		}
		if runtime.VersionID != target.ApplicationVersionID || runtime.PublicationRevision != target.PublicationRevision ||
			runtime.Display.ProfileRevisionID != authorization.ProfileRevisionID {
			return empty, domain.ErrScriptContentUnavailable
		}
		if _, err := provider.authorizeRuntimeSubject(tx, runtime, authorization.Subject); err != nil {
			return empty, executionRuntimeError(err)
		}
		review, err := loadApplicationScriptReview(tx, r.db, target.ApplicationID.String(), target.ApplicationVersionID)
		if err != nil {
			return empty, err
		}
		scripts, err := runtimeApplicationScripts(tx, r.db, review)
		if err != nil {
			return empty, err
		}
		for _, item := range scripts {
			if item.unavailable || item.descriptor != authorization.Descriptor || item.source.ConfirmedRevision != authorization.SourceRevision ||
				item.source.ConfirmedDigest != authorization.SourceDigest {
				continue
			}
			content := domain.ScriptContent{Descriptor: item.descriptor, Text: item.text, AsOf: at}
			if err := content.Validate(); err != nil {
				return empty, err
			}
			return domain.ApplicationScriptContent{Target: target, Content: content}, nil
		}
		return empty, domain.ErrScriptContentUnavailable
	})
}

func executionRuntimeError(err error) error {
	switch {
	case errors.Is(err, oauthport.ErrRuntimeUnavailable), errors.Is(err, oauthport.ErrRuntimeVersionChanged), errors.Is(err, oauthport.ErrClientNotFound):
		return domain.ErrScriptContentUnavailable
	case errors.Is(err, oauthport.ErrStateInconsistent):
		return domain.ErrDistributionStateInconsistent
	default:
		return scriptDistributionError(err)
	}
}
