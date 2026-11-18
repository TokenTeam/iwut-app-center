package transport

import (
	pb "github.com/TokenTeam/iwut-api-proto/gen/go/app_center/v1/script_resource"
	"google.golang.org/protobuf/types/known/timestamppb"

	"iwut-app-center/internal/script/domain"
)

func scriptScopeSyncResponse(sync *domain.ScopeSync) *pb.ScriptScopeSync {
	if sync == nil {
		return nil
	}
	out := &pb.ScriptScopeSync{
		ScopeName:      sync.ScopeName,
		SourceRevision: sync.SourceRevision,
		SyncStatus:     pb.ScriptScopeSyncStatus(pb.ScriptScopeSyncStatus_value["SCRIPT_SCOPE_SYNC_STATUS_"+sync.Status]),
		GateReason:     pb.ScriptScopeGateReason(pb.ScriptScopeGateReason_value["SCRIPT_SCOPE_GATE_REASON_"+sync.GateReason]),
	}
	if sync.ConfirmedRevision > 0 {
		out.ConfirmedSourceRevision = &sync.ConfirmedRevision
	}
	if !sync.LastAttemptAt.IsZero() {
		out.LastAttemptAt = timestamppb.New(sync.LastAttemptAt)
	}
	if sync.FailureClass != "" {
		out.FailureClass = &sync.FailureClass
	}
	return out
}
