package auth

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"

	scope "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope"
	source "github.com/TokenTeam/iwut-api-proto/gen/go/auth_center/v1/script_scope_source"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"iwut-app-center/internal/script/port"
)

const scriptScopeSourceService = "iwut-app-center"

type GRPCScriptScopeSource struct {
	client source.ScriptScopeSourceServiceClient
}

func NewGRPCScriptScopeSource(conn *grpc.ClientConn) *GRPCScriptScopeSource {
	return &GRPCScriptScopeSource{client: source.NewScriptScopeSourceServiceClient(conn)}
}

func (a *GRPCScriptScopeSource) GetScopeSourceOperation(ctx context.Context, id string) (port.ScopeSourceReceipt, error) {
	result, err := a.client.GetScopeSourceOperation(ctx, &source.GetScopeSourceOperationRequest{OperationId: id})
	if status.Code(err) == codes.NotFound {
		return port.ScopeSourceReceipt{}, port.ErrScopeSourceReceiptNotFound
	}
	return scriptScopeReceipt(result, err)
}

func (a *GRPCScriptScopeSource) ApplyScopeSourceState(ctx context.Context, operation port.ScopeSourceOperation) (port.ScopeSourceReceipt, error) {
	t := operation.Target
	ref := &scope.ResourceRef{Resource: &scope.ResourceRef_ScriptResource{ScriptResource: &scope.ScriptResourceRef{ResourceId: t.ResourceID}}}
	request := &source.ApplyScopeSourceStateRequest{OperationId: operation.ID}
	switch t.Kind {
	case port.ResourceState:
		request.Item = &source.ApplyScopeSourceStateRequest_ResourceState{ResourceState: &source.ResourceSourceState{
			ScopeName: t.ScopeName, ResourceRef: ref, SourceRevision: t.SourceRevision,
			DisplayName: t.DisplayName, Description: t.Description, SourceRequestable: &t.SourceRequestable, SourceAvailable: &t.SourceAvailable,
		}}
	case port.ContentRegistration:
		request.Item = &source.ApplyScopeSourceStateRequest_ContentRegistration{ContentRegistration: &source.ScriptContentRegistration{
			ScopeName: t.ScopeName, ResourceRef: ref, SourceRevision: t.SourceRevision, ContentFormat: t.Format, Digest: t.Digest,
			ByteLength: t.ByteLength, Provenance: &source.ApprovedContentProvenance{
				FirstApprovedVersionId: t.FirstApprovedVersionID, ApprovedReviewId: t.ApprovedReviewID, ApprovedDecisionId: t.ApprovedDecisionID,
			},
		}}
	default:
		return port.ScopeSourceReceipt{}, port.ErrScopeSourceConflict
	}
	result, err := a.client.ApplyScopeSourceState(ctx, request)
	return scriptScopeReceipt(result, err)
}

func scriptScopeReceipt(result *source.ScopeSourceOperation, err error) (port.ScopeSourceReceipt, error) {
	switch status.Code(err) {
	case codes.AlreadyExists, codes.InvalidArgument, codes.PermissionDenied, codes.Unauthenticated, codes.OutOfRange:
		return port.ScopeSourceReceipt{}, port.ErrScopeSourceConflict
	}
	if err != nil {
		return port.ScopeSourceReceipt{}, err
	}
	if result == nil || result.GetSourceServiceId() != scriptScopeSourceService || result.GetCommittedAt() == nil || result.GetCommittedAt().CheckValid() != nil {
		return port.ScopeSourceReceipt{}, port.ErrScopeSourceConflict
	}
	var outcome port.ScopeSourceOutcome
	switch result.GetOutcome() {
	case source.ScopeSourceOutcome_SCOPE_SOURCE_OUTCOME_APPLIED:
		outcome = port.ScopeSourceApplied
	case source.ScopeSourceOutcome_SCOPE_SOURCE_OUTCOME_NO_CHANGE:
		outcome = port.ScopeSourceNoChange
	case source.ScopeSourceOutcome_SCOPE_SOURCE_OUTCOME_SUPERSEDED:
		outcome = port.ScopeSourceSuperseded
	}
	return port.ScopeSourceReceipt{
		OperationID: result.GetOperationId(), RequestDigest: result.GetRequestDigest(), AggregateKey: result.GetAggregateKey(),
		RequestedSourceRevision: result.GetRequestedSourceRevision(), RequestedTargetDigest: result.GetRequestedTargetDigest(),
		Outcome: outcome, SourceRevision: result.GetSourceRevision(), TargetDigest: result.GetTargetDigest(), ResultRevision: result.GetResultRevision(),
	}, nil
}

func (a *GRPCScriptScopeSource) Digests(operation port.ScopeSourceOperation) (string, string, error) {
	t := operation.Target
	fields := []string{"iwut-script-scope-source-target-v1", string(t.Kind), t.ScopeName, t.ResourceID, strconv.FormatInt(t.SourceRevision, 10)}
	switch t.Kind {
	case port.ResourceState:
		fields = append(fields, t.DisplayName, t.Description, strconv.FormatBool(t.SourceRequestable), strconv.FormatBool(t.SourceAvailable))
	case port.ContentRegistration:
		fields = append(fields, t.Format, t.Digest, strconv.FormatInt(t.ByteLength, 10), t.FirstApprovedVersionID, t.ApprovedReviewID, t.ApprovedDecisionID)
	default:
		return "", "", fmt.Errorf("unknown script scope aggregate kind")
	}
	target := digestScriptScopeFields(fields...)
	request := digestScriptScopeFields("iwut-script-scope-source-request-v1", scriptScopeSourceService, operation.ID, t.AggregateKey(), target)
	return request, target, nil
}

func digestScriptScopeFields(fields ...string) string {
	h := sha256.New()
	for _, field := range fields {
		var length [4]byte
		binary.BigEndian.PutUint32(length[:], uint32(len(field)))
		_, _ = h.Write(length[:])
		_, _ = h.Write([]byte(field))
	}
	return hex.EncodeToString(h.Sum(nil))
}

var _ port.ScopeSourceAuthority = (*GRPCScriptScopeSource)(nil)
var _ port.ScopeSourceDigests = (*GRPCScriptScopeSource)(nil)
