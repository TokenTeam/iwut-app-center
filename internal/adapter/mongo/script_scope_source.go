package mongo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	dm "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	reviewdomain "iwut-app-center/internal/review/domain"
	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
	"iwut-app-center/internal/shared"
)

const (
	scriptScopeSources    = "script_scope_sources"
	scriptScopeOperations = "script_scope_operations"
)

type scriptScopeSourceDocument struct {
	Key                  string                 `bson:"_id"`
	OperationID          string                 `bson:"operationId"`
	Target               port.ScopeSourceTarget `bson:"target"`
	ConfirmedRevision    int64                  `bson:"confirmedSourceRevision,omitempty"`
	ConfirmedDigest      string                 `bson:"confirmedTargetDigest,omitempty"`
	ConfirmedOperationID string                 `bson:"confirmedOperationId,omitempty"`
}

type scriptScopeOperationDocument struct {
	ID       string                 `bson:"_id"`
	Target   port.ScopeSourceTarget `bson:"target"`
	Attempts int64                  `bson:"attempts"`
	Token    string                 `bson:"leaseToken,omitempty"`
}

func enqueueScriptScopeSource(ctx context.Context, db *dm.Database, target port.ScopeSourceTarget, at time.Time) error {
	id, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	key := target.AggregateKey()
	current := scriptScopeSourceDocument{Key: key, OperationID: id.String(), Target: target}
	filter := bson.M{"_id": key, "target.sourcerevision": target.SourceRevision - 1}
	result, err := db.Collection(scriptScopeSources).ReplaceOne(ctx, filter, current, options.Replace().SetUpsert(target.SourceRevision == 1))
	if err != nil {
		return fmt.Errorf("write script scope target: %w", err)
	}
	if result.ModifiedCount+result.UpsertedCount != 1 {
		return domain.ErrInternal
	}
	_, err = db.Collection(scriptScopeOperations).InsertOne(ctx, bson.M{
		"_id": id.String(), "target": target, "status": "PENDING", "attempts": int64(0),
		"nextAttemptAt": at, "leaseUntil": at,
	})
	return err
}

// setScriptResourceScope runs inside the transaction that changes its source
// facts. Only submission may create a scope for a previously private resource.
func setScriptResourceScope(ctx context.Context, db *dm.Database, resource domain.Resource, available *bool, create bool, at time.Time) error {
	id := string(resource.ID)
	target := port.ScopeSourceTarget{Kind: port.ResourceState, ResourceID: id, ScopeName: "script." + id,
		SourceRevision: 1, DisplayName: resource.Metadata.Name, Description: resource.Metadata.Purpose, SourceRequestable: true}
	var prior scriptScopeSourceDocument
	err := db.Collection(scriptScopeSources).FindOne(ctx, bson.M{"_id": target.AggregateKey()}).Decode(&prior)
	switch {
	case err == nil:
		target.SourceRevision = prior.Target.SourceRevision
		target.SourceAvailable = prior.Target.SourceAvailable
	case errors.Is(err, dm.ErrNoDocuments):
		if !create {
			return nil
		}
	default:
		return err
	}
	if available != nil {
		target.SourceAvailable = *available
	}
	if err == nil {
		if target == prior.Target {
			return nil
		}
		if target.SourceRevision < 1 || target.SourceRevision == math.MaxInt64 {
			return domain.ErrInternal
		}
		// Metadata changes invalidate the confirmation used by publication
		// and approval. They must contend on the same real resource write.
		if available == nil {
			if err := lockScriptScopeResource(ctx, db, id); err != nil {
				return err
			}
		}
		target.SourceRevision++
	}
	return enqueueScriptScopeSource(ctx, db, target, at)
}

func registerScriptScopeContent(ctx context.Context, db *dm.Database, version domain.Version, review domain.Review, decision domain.Decision) error {
	id := string(version.ResourceID)
	target := port.ScopeSourceTarget{Kind: port.ContentRegistration, ScopeName: "script." + id, ResourceID: id, SourceRevision: 1,
		Format: version.Content.Format, Digest: version.Content.Digest, ByteLength: int64(len(version.Content.Text)),
		FirstApprovedVersionID: string(version.ID), ApprovedReviewID: string(review.ID), ApprovedDecisionID: decision.ID}
	// A real write serializes approvals of identical content from two versions.
	if err := lockScriptScopeResource(ctx, db, id); err != nil {
		return err
	}
	var prior scriptScopeSourceDocument
	err := db.Collection(scriptScopeSources).FindOne(ctx, bson.M{"_id": target.AggregateKey()}).Decode(&prior)
	if err == nil {
		if prior.Target.ByteLength != target.ByteLength || prior.Target.ScopeName != target.ScopeName ||
			prior.Target.Kind != target.Kind || prior.Target.ResourceID != id ||
			prior.Target.Format != target.Format || prior.Target.Digest != target.Digest || prior.Target.SourceRevision != 1 {
			return domain.ErrInternal
		}
		return nil
	}
	if !errors.Is(err, dm.ErrNoDocuments) {
		return err
	}
	return enqueueScriptScopeSource(ctx, db, target, decision.At)
}

func lockScriptScopeResource(ctx context.Context, db *dm.Database, id string) error {
	locked, err := db.Collection(scriptAvailabilityCollection).UpdateOne(ctx,
		bson.M{"resourceId": id, "coordinationRevision": bson.M{"$lt": int64(math.MaxInt64)}},
		bson.M{"$inc": bson.M{"coordinationRevision": int64(1)}})
	if err != nil {
		return err
	}
	if locked.ModifiedCount != 1 {
		return domain.ErrInternal
	}
	return nil
}

func updateScriptScopeAvailability(ctx context.Context, db *dm.Database, id domain.ResourceID, available bool, at time.Time) error {
	if available {
		err := db.Collection(scriptPublishedVersionsCollection).FindOne(ctx, bson.M{"resourceId": id},
			options.FindOne().SetProjection(bson.M{"_id": 1})).Err()
		if err != nil && !errors.Is(err, dm.ErrNoDocuments) {
			return err
		}
		available = err == nil
	}
	resource, err := loadScriptResource(ctx, db, id)
	if err != nil {
		return err
	}
	return setScriptResourceScope(ctx, db, resource, &available, false, at)
}

func confirmedScriptScope(ctx context.Context, db *dm.Database, descriptor domain.ScriptDescriptor) (scriptScopeSourceDocument, error) {
	resource := port.ScopeSourceTarget{Kind: port.ResourceState, ResourceID: string(descriptor.ResourceID)}
	content := port.ScopeSourceTarget{Kind: port.ContentRegistration, ResourceID: resource.ResourceID, Format: descriptor.Format, Digest: descriptor.Digest}
	var resourceSource scriptScopeSourceDocument
	pending := false
	for _, key := range []port.ScopeSourceTarget{resource, content} {
		var found scriptScopeSourceDocument
		err := db.Collection(scriptScopeSources).FindOne(ctx, bson.M{"_id": key.AggregateKey()}).Decode(&found)
		if errors.Is(err, dm.ErrNoDocuments) {
			return scriptScopeSourceDocument{}, domain.ErrDistributionStateInconsistent
		}
		if err != nil {
			return scriptScopeSourceDocument{}, err
		}
		target := found.Target
		if target.AggregateKey() != key.AggregateKey() || target.ScopeName != "script."+key.ResourceID || target.SourceRevision < 1 ||
			key.Kind == port.ContentRegistration && (target.SourceRevision != 1 || target.ByteLength != descriptor.ByteLength) {
			return scriptScopeSourceDocument{}, domain.ErrDistributionStateInconsistent
		}
		if found.ConfirmedRevision == 0 && found.ConfirmedOperationID == "" && found.ConfirmedDigest == "" {
			pending = true
		} else if found.ConfirmedRevision != target.SourceRevision || found.ConfirmedOperationID != found.OperationID || !shared.ValidScriptDigest(found.ConfirmedDigest) {
			return scriptScopeSourceDocument{}, domain.ErrDistributionStateInconsistent
		}
		if key.Kind == port.ResourceState {
			resourceSource = found
		}
	}
	if pending {
		return resourceSource, domain.ErrScriptContentUnavailable
	}
	return resourceSource, nil
}

func declaresScriptScope(review *reviewdomain.ApplicationReview, resourceID string) bool {
	snapshot := review.Snapshot()
	name := reviewdomain.ScopeName("script." + resourceID)
	return slices.Contains(snapshot.RequiredScopes(), name) || slices.Contains(snapshot.OptionalScopes(), name)
}

func requireApprovedScriptScopeSources(ctx context.Context, db *dm.Database, review *reviewdomain.ApplicationReview, lock bool, evidence ...shared.ScopeValidationItem) error {
	facts := review.ScriptDependencies()
	slices.SortFunc(facts, func(a, b shared.FrozenScriptReference) int { return strings.Compare(a.ResourceID, b.ResourceID) })
	for _, fact := range facts {
		if !declaresScriptScope(review, fact.ResourceID) {
			continue
		}
		dependency, err := loadFrozenScriptDependency(ctx, db, review.ReviewID().String(), review.ApplicationID().String(), review.VersionID().String(), fact)
		if err != nil {
			return err
		}
		source, err := confirmedScriptScope(ctx, db, domain.ScriptDescriptor{ResourceID: domain.ResourceID(fact.ResourceID), VersionID: domain.VersionID(fact.VersionID),
			Format: fact.Format, Digest: fact.Digest, ByteLength: int64(len(dependency.version.Text))})
		if errors.Is(err, domain.ErrScriptContentUnavailable) {
			return shared.ErrScriptDependencyPending
		}
		if err != nil {
			return err
		}
		if evidence != nil {
			index, found := slices.BinarySearchFunc(evidence, "script."+fact.ResourceID, func(item shared.ScopeValidationItem, name string) int {
				return strings.Compare(item.Name, name)
			})
			if !found || evidence[index].SourceRevision != source.ConfirmedRevision || evidence[index].SourceDigest != source.ConfirmedDigest {
				return shared.ErrScriptDependencyPending
			}
		}
		if lock {
			if err := lockScriptScopeResource(ctx, db, fact.ResourceID); err != nil {
				return err
			}
		}
	}
	return nil
}

type ScriptScopeSourceRepository struct {
	db *dm.Database
}

var _ port.ScopeSourceRepository = (*ScriptScopeSourceRepository)(nil)

func NewScriptScopeSourceRepository(db *dm.Database) *ScriptScopeSourceRepository {
	return &ScriptScopeSourceRepository{db: db}
}

func (r *ScriptScopeSourceRepository) ClaimScopeSource(ctx context.Context, now time.Time) (*port.ScopeSourceLease, error) {
	token, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	var doc scriptScopeOperationDocument
	filter := bson.M{"status": "PENDING", "nextAttemptAt": bson.M{"$lte": now}, "leaseUntil": bson.M{"$lte": now}}
	update := bson.M{"$set": bson.M{"leaseToken": token.String(), "leaseUntil": now.Add(30 * time.Second)}, "$inc": bson.M{"attempts": int64(1)}}
	err = r.db.Collection(scriptScopeOperations).FindOneAndUpdate(ctx, filter, update,
		options.FindOneAndUpdate().SetReturnDocument(options.After).SetSort(bson.D{{Key: "nextAttemptAt", Value: 1}, {Key: "_id", Value: 1}})).Decode(&doc)
	if errors.Is(err, dm.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &port.ScopeSourceLease{Operation: port.ScopeSourceOperation{ID: doc.ID, Target: doc.Target}, Token: doc.Token, Attempts: doc.Attempts}, nil
}

func (r *ScriptScopeSourceRepository) CompleteScopeSource(ctx context.Context, lease port.ScopeSourceLease, receipt port.ScopeSourceReceipt, now time.Time) error {
	_, err := withScriptTransaction(ctx, r.db, func(tx context.Context) (bool, error) {
		result, err := r.updateScopeTask(tx, lease, bson.M{"status": "COMPLETE", "receipt": receipt, "lastAttemptAt": now})
		if err != nil {
			return false, err
		}
		if result.MatchedCount == 0 || receipt.Outcome == port.ScopeSourceSuperseded {
			return false, nil
		}
		target := lease.Operation.Target
		filter := bson.M{"_id": target.AggregateKey(), "target.sourcerevision": receipt.SourceRevision, "operationId": lease.Operation.ID}
		_, err = r.db.Collection(scriptScopeSources).UpdateOne(tx, filter, bson.M{"$set": bson.M{
			"confirmedSourceRevision": receipt.SourceRevision, "confirmedTargetDigest": receipt.TargetDigest, "confirmedOperationId": receipt.OperationID,
		}})
		return err == nil, err
	})
	return err
}

func (r *ScriptScopeSourceRepository) FailScopeSource(ctx context.Context, lease port.ScopeSourceLease, failure string, now, retryAt time.Time, terminal bool) error {
	status := "PENDING"
	if terminal {
		status = "BLOCKED"
	}
	_, err := r.updateScopeTask(ctx, lease, bson.M{"status": status, "failureClass": failure, "lastAttemptAt": now, "nextAttemptAt": retryAt})
	return err
}

func (r *ScriptScopeSourceRepository) updateScopeTask(ctx context.Context, lease port.ScopeSourceLease, set bson.M) (*dm.UpdateResult, error) {
	return r.db.Collection(scriptScopeOperations).UpdateOne(ctx,
		bson.M{"_id": lease.Operation.ID, "status": "PENDING", "leaseToken": lease.Token},
		bson.M{"$set": set, "$unset": bson.M{"leaseToken": ""}, "$min": bson.M{"leaseUntil": set["lastAttemptAt"]}})
}

func (r *ScriptScopeSourceRepository) ListConfirmedScopeSources(ctx context.Context, after string, limit int64) ([]port.ScopeSourceOperation, error) {
	cursor, err := r.db.Collection(scriptScopeSources).Find(ctx,
		bson.M{"_id": bson.M{"$gt": after}, "confirmedOperationId": bson.M{"$exists": true}},
		options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(min(limit, 16)))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var documents []scriptScopeSourceDocument
	if err := cursor.All(ctx, &documents); err != nil {
		return nil, err
	}
	result := make([]port.ScopeSourceOperation, 0, len(documents))
	for _, doc := range documents {
		result = append(result, port.ScopeSourceOperation{ID: doc.OperationID, Target: doc.Target})
	}
	return result, nil
}

func (r *ScriptScopeSourceRepository) InvalidateScopeSource(ctx context.Context, operation port.ScopeSourceOperation, failure string, now time.Time) error {
	_, err := withScriptTransaction(ctx, r.db, func(tx context.Context) (bool, error) {
		result, err := r.db.Collection(scriptScopeSources).UpdateOne(tx,
			bson.M{"_id": operation.Target.AggregateKey(), "operationId": operation.ID, "confirmedOperationId": operation.ID},
			bson.M{"$unset": bson.M{"confirmedSourceRevision": "", "confirmedTargetDigest": "", "confirmedOperationId": ""}})
		if err != nil || result.ModifiedCount == 0 {
			return false, err
		}
		_, err = r.db.Collection(scriptScopeOperations).UpdateOne(tx, bson.M{"_id": operation.ID, "status": "COMPLETE"},
			bson.M{"$set": bson.M{"status": "BLOCKED", "failureClass": failure, "lastAttemptAt": now}})
		return err == nil, err
	})
	return err
}
