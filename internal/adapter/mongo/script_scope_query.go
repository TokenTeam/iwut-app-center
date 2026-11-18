package mongo

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	dm "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
	"iwut-app-center/internal/shared"
)

func resourceScopeKey(id domain.ResourceID) string {
	return (port.ScopeSourceTarget{Kind: port.ResourceState, ResourceID: string(id)}).AggregateKey()
}

func contentScopeKey(id domain.ResourceID, format, digest string) string {
	return (port.ScopeSourceTarget{Kind: port.ContentRegistration, ResourceID: string(id), Format: format, Digest: digest}).AggregateKey()
}

type scopeSyncTask struct {
	ID            string                  `bson:"_id"`
	Target        port.ScopeSourceTarget  `bson:"target"`
	Status        string                  `bson:"status"`
	FailureClass  string                  `bson:"failureClass"`
	LastAttemptAt time.Time               `bson:"lastAttemptAt"`
	Receipt       port.ScopeSourceReceipt `bson:"receipt"`
}

func readScriptScopeSyncs(ctx context.Context, db *dm.Database, keys []string) (map[string]*domain.ScopeSync, error) {
	projections := make(map[string]*domain.ScopeSync, len(keys))
	if len(keys) == 0 {
		return projections, nil
	}
	sources := make([]scriptScopeSourceDocument, 0, len(keys))
	ids := make([]string, 0, len(keys))
	resourceIDs := make([]string, 0, len(keys))
	if err := collect(ctx, db.Collection(scriptScopeSources), bson.M{"_id": bson.M{"$in": keys}}, func(source scriptScopeSourceDocument) {
		sources = append(sources, source)
		ids = append(ids, source.OperationID)
		if source.Target.Kind == port.ResourceState {
			resourceIDs = append(resourceIDs, source.Target.ResourceID)
		}
	}); err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return projections, nil
	}
	cursor, err := db.Collection(scriptScopeOperations).Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"_id": 1, "target": 1, "status": 1, "failureClass": 1, "lastAttemptAt": 1, "receipt": 1}))
	if err != nil {
		return nil, err
	}
	var operations []scopeSyncTask
	if err := cursor.All(ctx, &operations); err != nil {
		return nil, err
	}
	taskByID := make(map[string]scopeSyncTask, len(operations))
	for _, task := range operations {
		taskByID[task.ID] = task
	}

	gateByResource := make(map[string]scriptAvailabilityDocument, len(resourceIDs))
	if len(resourceIDs) > 0 {
		if err := collect(ctx, db.Collection(scriptAvailabilityCollection), bson.M{"resourceId": bson.M{"$in": resourceIDs}}, func(gate scriptAvailabilityDocument) {
			gateByResource[gate.ResourceID] = gate
		}); err != nil {
			return nil, err
		}
	}
	for _, source := range sources {
		view, err := scriptScopeSyncFromDocuments(source, taskByID[source.OperationID], gateByResource[source.Target.ResourceID])
		if err != nil {
			return nil, err
		}
		projections[source.Key] = view
	}
	return projections, nil
}

func scriptScopeSyncFromDocuments(source scriptScopeSourceDocument, task scopeSyncTask, gate scriptAvailabilityDocument) (*domain.ScopeSync, error) {
	bad := port.ErrScriptQueryInconsistent
	target := source.Target
	if source.Key != target.AggregateKey() || target.ScopeName != "script."+target.ResourceID || target.SourceRevision < 1 ||
		!canonicalScriptID(target.ResourceID) || !scopeOperationIDValid(source.OperationID) || task.ID != source.OperationID || task.Target != target {
		return nil, bad
	}
	view := &domain.ScopeSync{ScopeName: target.ScopeName, SourceRevision: target.SourceRevision, LastAttemptAt: task.LastAttemptAt.UTC(),
		SourceAvailable: target.SourceAvailable}
	unconfirmed := source.ConfirmedRevision == 0 && source.ConfirmedOperationID == "" && source.ConfirmedDigest == ""
	switch task.Status {
	case "COMPLETE":
		if task.Receipt.Outcome == port.ScopeSourceSuperseded && unconfirmed && target.Kind == port.ResourceState &&
			task.Receipt.OperationID == source.OperationID && task.Receipt.AggregateKey == source.Key &&
			task.Receipt.RequestedSourceRevision == target.SourceRevision && task.Receipt.SourceRevision > target.SourceRevision && shared.ValidScriptDigest(task.Receipt.TargetDigest) {
			view.Status, view.FailureClass = domain.ScopeBlocked, "SOURCE_CONFLICT"
			break
		}
		if source.ConfirmedRevision != target.SourceRevision || source.ConfirmedOperationID != source.OperationID || !shared.ValidScriptDigest(source.ConfirmedDigest) ||
			task.Receipt.OperationID != source.OperationID || task.Receipt.AggregateKey != source.Key || task.Receipt.SourceRevision != source.ConfirmedRevision ||
			task.Receipt.TargetDigest != source.ConfirmedDigest || (task.Receipt.Outcome != port.ScopeSourceApplied && task.Receipt.Outcome != port.ScopeSourceNoChange) {
			return nil, bad
		}
		view.Status, view.ConfirmedRevision, view.ConfirmedDigest = domain.ScopeConfirmed, source.ConfirmedRevision, source.ConfirmedDigest
	case "PENDING", "BLOCKED":
		if !unconfirmed || !slices.Contains([]string{"", "INVALID_LOCAL_TARGET", "SOURCE_CONFLICT", "AUTH_UNAVAILABLE", "INVALID_RECEIPT", "RECEIPT_LOST"}, task.FailureClass) {
			return nil, bad
		}
		view.Status, view.FailureClass = task.Status, task.FailureClass
	default:
		return nil, bad
	}
	if !task.LastAttemptAt.IsZero() && !validScriptQueryTime(task.LastAttemptAt) {
		return nil, bad
	}
	switch target.Kind {
	case port.ResourceState:
		if gate.Revision < 1 || gate.CoordinationRevision < 1 || gate.ResourceID != target.ResourceID {
			return nil, bad
		}
		switch gate.State {
		case domain.DistributionSuspended:
			if target.SourceAvailable {
				return nil, bad
			}
			view.GateReason = domain.ScopeGateSuspended
		case domain.DistributionAvailable:
			if !target.SourceAvailable {
				view.GateReason = domain.ScopeGateNotPublished
			}
		default:
			return nil, bad
		}
	case port.ContentRegistration:
		if target.SourceRevision != 1 || !shared.ValidScriptDigest(target.Digest) ||
			target.ByteLength < 1 || target.ByteLength > domain.MaxContentBytes {
			return nil, bad
		}
	default:
		return nil, bad
	}
	if view.GateReason == "" && view.Status != domain.ScopeConfirmed {
		view.GateReason = domain.ScopeGateNotReady
	}
	return view, nil
}

func scopeOperationIDValid(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.Version() == 4 && id.String() == value
}

func withScriptResourceScopeSync(ctx context.Context, db *dm.Database, resource domain.Resource) (domain.Resource, error) {
	key := resourceScopeKey(resource.ID)
	projections, err := readScriptScopeSyncs(ctx, db, []string{key})
	resource.ScopeSync = projections[key]
	return resource, err
}

func withScriptPublicationScopeSync(ctx context.Context, db *dm.Database, state domain.PublicationState) (domain.PublicationState, error) {
	resource := resourceScopeKey(state.ResourceID)
	keys := []string{resource}
	content := ""
	if state.Head != nil {
		content = contentScopeKey(state.ResourceID, state.Head.Format, state.Head.Digest)
		keys = append(keys, content)
	}
	projections, err := readScriptScopeSyncs(ctx, db, keys)
	state.ScopeSync, state.HeadContentScopeSync = projections[resource], projections[content]
	return state, err
}
