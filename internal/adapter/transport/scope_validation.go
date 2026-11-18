package transport

import (
	v1 "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/application_version"

	"iwut-app-center/internal/shared"
)

func scopeValidationResponse(evidence []shared.ScopeValidationItem) *v1.ApplicationScopeValidation {
	if evidence == nil {
		return nil
	}
	result := &v1.ApplicationScopeValidation{Items: make([]*v1.ApplicationScopeValidationItem, 0, len(evidence))}
	for _, item := range evidence {
		projection := &v1.ApplicationScopeValidationItem{Name: item.Name, Requestable: item.Requestable,
			Available: item.Available, LocalScriptProof: item.LocalScriptProof}
		if !item.LocalScriptProof {
			projection.Revision = &item.Revision
		}
		if item.SourceRevision != 0 {
			projection.SourceRevision, projection.SourceDigest = &item.SourceRevision, &item.SourceDigest
		}
		result.Items = append(result.Items, projection)
	}
	return result
}
