package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	catalog "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/scope_catalog"
	scope "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	publicationdomain "iwut-app-center/internal/publication/domain"
	publicationport "iwut-app-center/internal/publication/port"
	reviewdomain "iwut-app-center/internal/review/domain"
)

type exactScopeFixture struct {
	catalog.ScopeCatalogClient
	names       []string
	definitions map[string]*scope.ScopeItemDefinition
	err         error
}

func (f *exactScopeFixture) BatchGetScopeDefinitions(_ context.Context, request *catalog.BatchGetScopeDefinitionsRequest, _ ...grpc.CallOption) (*catalog.BatchGetScopeDefinitionsResponse, error) {
	f.names = request.GetNames()
	result := &catalog.BatchGetScopeDefinitionsResponse{ObservedAt: timestamppb.Now()}
	for _, name := range f.names {
		item := &catalog.ScopeDefinitionResult{Name: name, Result: &catalog.ScopeDefinitionResult_Found{Found: f.definitions[name]}}
		if f.definitions[name] == nil {
			item.Result = &catalog.ScopeDefinitionResult_NotFound{NotFound: &catalog.ScopeDefinitionNotFound{}}
		}
		result.Results = append(result.Results, item)
	}
	return result, f.err
}

func TestPublicationScopeCatalog_BRSCR028_BRPUB008ByNameEvidence(t *testing.T) {
	const resource = "01921211-0000-7000-8000-000000000001"
	const scriptName = "script." + resource
	ordinary := &scope.ScopeItemDefinition{Name: "read", Revision: 19, Requestable: true, Available: true, UpdatedAt: timestamppb.Now()}
	script := &scope.ScopeItemDefinition{Name: scriptName, Revision: 7, Requestable: true, UpdatedAt: timestamppb.Now(),
		ResourceRef: &scope.ResourceRef{Resource: &scope.ResourceRef_ScriptResource{ScriptResource: &scope.ScriptResourceRef{ResourceId: resource}}},
		Source:      &scope.ScopeSource{ServiceId: "iwut-app-center", SourceRevision: 2, TargetDigest: strings.Repeat("a", 64)}}
	source := &exactScopeFixture{definitions: map[string]*scope.ScopeItemDefinition{"read": ordinary, scriptName: script}}
	items := &GRPCDraftScopeCatalog{client: source}
	review, publish := NewReviewScopeCatalog(items), NewPublicationScopeCatalog(items)
	evidence, err := review.ValidateScopeEvidence(t.Context(), []reviewdomain.ScopeName{scriptName, "read"})
	if err != nil || !slices.Equal(source.names, []string{"read", scriptName}) || len(evidence) != 2 || evidence[0].Revision != 19 ||
		evidence[1].Revision != 7 || evidence[1].SourceRevision != 2 || evidence[1].Available {
		t.Fatalf("review did not preserve distinct item revisions and readiness: %v, %v", evidence, err)
	}
	if _, err := publish.ValidateScopeEvidence(t.Context(), []publicationdomain.ScopeName{scriptName, "read"}); !errors.Is(err, publicationport.ErrScopeNotRequestable) {
		t.Fatalf("publication accepted an unavailable item: %v", err)
	}
	if _, err := publish.ValidateScopeEvidence(t.Context(), []publicationdomain.ScopeName{"missing"}); !errors.Is(err, publicationport.ErrScopeNotRequestable) {
		t.Fatalf("publication accepted a missing item: %v", err)
	}
	source.err = errors.New("provider unavailable")
	if _, err := publish.ValidateScopeEvidence(t.Context(), []publicationdomain.ScopeName{"read"}); !errors.Is(err, publicationport.ErrScopeCatalogUnavailable) {
		t.Fatalf("stale item used: %v", err)
	}
}
