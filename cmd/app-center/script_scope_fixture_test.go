package main

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	catalog "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/scope_catalog"
	scope "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope"
	source "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope_source"
	"go.mongodb.org/mongo-driver/v2/bson"
	mongo "go.mongodb.org/mongo-driver/v2/mongo"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"iwut-app-center/internal/adapter/auth"
	"iwut-app-center/internal/script/port"
)

type e2eScriptScopeAuthority struct {
	source.UnimplementedScriptScopeSourceServiceServer
	mu        sync.Mutex
	receipts  map[string]*source.ScopeSourceOperation
	resources map[string]*scope.ScopeItemDefinition
}

func newE2EScriptScopeAuthority() *e2eScriptScopeAuthority {
	return &e2eScriptScopeAuthority{receipts: make(map[string]*source.ScopeSourceOperation), resources: make(map[string]*scope.ScopeItemDefinition)}
}

func (a *e2eScriptScopeAuthority) appendRequestable(snapshot *catalog.GetScopeCatalogSnapshotResponse) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for name := range a.resources {
		snapshot.Scopes = append(snapshot.Scopes, &catalog.ScopeDefinition{Name: name, Requestable: true})
	}
	snapshot.Revision += int64(len(a.receipts))
	sort.Slice(snapshot.Scopes, func(i, j int) bool { return snapshot.Scopes[i].Name < snapshot.Scopes[j].Name })
}

func (a *e2eScriptScopeAuthority) GetScopeSourceOperation(_ context.Context, request *source.GetScopeSourceOperationRequest) (*source.ScopeSourceOperation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if receipt := a.receipts[request.GetOperationId()]; receipt != nil {
		return receipt, nil
	}
	return nil, status.Error(codes.NotFound, "source operation not found")
}

func (a *e2eScriptScopeAuthority) ApplyScopeSourceState(_ context.Context, request *source.ApplyScopeSourceStateRequest) (*source.ScopeSourceOperation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if receipt := a.receipts[request.GetOperationId()]; receipt != nil {
		return receipt, nil
	}
	var t port.ScopeSourceTarget
	switch item := request.GetItem().(type) {
	case *source.ApplyScopeSourceStateRequest_ResourceState:
		x := item.ResourceState
		t = port.ScopeSourceTarget{Kind: port.ResourceState, ScopeName: x.GetScopeName(), ResourceID: x.GetResourceRef().GetScriptResource().GetResourceId(),
			SourceRevision: x.GetSourceRevision(), DisplayName: x.GetDisplayName(), Description: x.GetDescription(), SourceRequestable: x.GetSourceRequestable(), SourceAvailable: x.GetSourceAvailable()}

	case *source.ApplyScopeSourceStateRequest_ContentRegistration:
		x := item.ContentRegistration
		t = port.ScopeSourceTarget{Kind: port.ContentRegistration, ScopeName: x.GetScopeName(), ResourceID: x.GetResourceRef().GetScriptResource().GetResourceId(),
			SourceRevision: x.GetSourceRevision(), Format: x.GetContentFormat(), Digest: x.GetDigest(), ByteLength: x.GetByteLength(),
			FirstApprovedVersionID: x.GetProvenance().GetFirstApprovedVersionId(), ApprovedReviewID: x.GetProvenance().GetApprovedReviewId(), ApprovedDecisionID: x.GetProvenance().GetApprovedDecisionId()}
		if a.resources[t.ScopeName] == nil {
			return nil, status.Error(codes.FailedPrecondition, "await resource registration")
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown source item")
	}
	var codec auth.GRPCScriptScopeSource
	digest, target, err := codec.Digests(port.ScopeSourceOperation{ID: request.GetOperationId(), Target: t})
	if err != nil {
		return nil, err
	}
	receipt := &source.ScopeSourceOperation{
		OperationId: request.GetOperationId(), RequestDigest: digest, SourceServiceId: "iwut-app-center",
		CommittedAt: timestamppb.New(time.Now()), AggregateKey: t.AggregateKey(), RequestedSourceRevision: t.SourceRevision,
		RequestedTargetDigest: target, Outcome: source.ScopeSourceOutcome_SCOPE_SOURCE_OUTCOME_APPLIED,
		SourceRevision: t.SourceRevision, TargetDigest: target, ResultRevision: t.SourceRevision,
	}
	if t.Kind == port.ResourceState {
		a.resources[t.ScopeName] = &scope.ScopeItemDefinition{Name: t.ScopeName, Revision: t.SourceRevision, UpdatedAt: receipt.CommittedAt,
			Requestable: t.SourceRequestable, Available: t.SourceAvailable, PlatformEnabled: true,
			ResourceRef: request.GetResourceState().GetResourceRef(),
			Source:      &scope.ScopeSource{ServiceId: "iwut-app-center", SourceRevision: t.SourceRevision, TargetDigest: target, SourceRequestable: t.SourceRequestable, SourceAvailable: t.SourceAvailable},
		}
	}
	a.receipts[request.GetOperationId()] = receipt
	return receipt, nil
}

func (a *e2eScriptScopeAuthority) scopeItem(name string) *scope.ScopeItemDefinition {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.resources[name]
}

func e2eWaitForScriptScopeConfirmation(t *testing.T, ctx context.Context, db *mongo.Database, key string) {
	t.Helper()
	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		err := db.Collection("script_scope_sources").FindOne(wait, bson.M{"_id": key, "$expr": bson.M{"$eq": bson.A{"$operationId", "$confirmedOperationId"}}}).Err()
		if err == nil {
			return
		}
		if err != mongo.ErrNoDocuments {
			t.Fatal(err)
		}
		select {
		case <-tick.C:
		case <-wait.Done():
			t.Fatalf("scope source not confirmed for %s: %v", key, wait.Err())
		}
	}
}
