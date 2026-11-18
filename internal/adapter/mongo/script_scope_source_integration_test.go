package mongo

import (
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"iwut-app-center/internal/script/domain"
	"iwut-app-center/internal/script/port"
)

func TestScriptScopeSourceIntegration_UCAPP053(t *testing.T) {
	ctx := t.Context()
	db := migratedIntegrationDatabase(t, integrationClient(t))
	versions, draft, submit := newScriptSubmissionFixture(t, db)
	assertCollectionCount(t, db, scriptScopeSources, 0)
	assertCollectionCount(t, db, scriptScopeOperations, 0)
	if _, err := versions.SubmitDraft(ctx, submit); err != nil {
		t.Fatal(err)
	}
	repository := NewScriptScopeSourceRepository(db)
	now := submit.At.Add(time.Second)
	lease, err := repository.ClaimScopeSource(ctx, now)
	if err != nil || lease == nil || lease.Operation.Target.SourceRevision != 1 {
		t.Fatalf("first source operation: %+v, %v", lease, err)
	}
	if !lease.Operation.Target.SourceRequestable || lease.Operation.Target.SourceAvailable {
		t.Fatalf("unpublished source target: %+v", lease.Operation.Target)
	}

	old := lease.Operation
	resources := NewScriptResourceRepository(db)
	_, err = resources.ReplaceResourceMetadata(ctx, port.ReplaceMetadata{
		ID: draft.ResourceID, Actor: draft.CreatedBy, ExpectedRevision: 1,
		Metadata: domain.Metadata{Name: "updated", Purpose: "updated purpose"}, At: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.CompleteScopeSource(ctx, *lease, port.ScopeSourceReceipt{
		OperationID: old.ID, Outcome: port.ScopeSourceApplied, SourceRevision: 1, TargetDigest: strings.Repeat("0", 64),
	}, now); err != nil {
		t.Fatal(err)
	}
	var source scriptScopeSourceDocument
	if err := db.Collection(scriptScopeSources).FindOne(ctx, bson.M{"_id": scriptScopeKey(old.Target)}).Decode(&source); err != nil {
		t.Fatal(err)
	}
	if source.Target.SourceRevision != 2 || source.Target.DisplayName != "updated" || source.ConfirmedRevision != 0 {
		t.Fatalf("late ACK confirmed replacement: %+v", source)
	}
	approve := scriptDecisionCommand(t, draft, submit, "APPROVE")
	if _, err := versions.DecideReview(ctx, approve); err != nil {
		t.Fatal(err)
	}
	assertCollectionCount(t, db, scriptScopeSources, 2)
	assertCollectionCount(t, db, scriptScopeOperations, 3)
	err = db.Collection(scriptScopeSources).FindOne(ctx, bson.M{"target.kind": port.ContentRegistration}).Decode(&source)
	if err != nil || source.Target.Digest != draft.Content.Digest || source.Target.ApprovedDecisionID != approve.DecisionID ||
		source.Target.ByteLength != int64(len(draft.Content.Text)) || source.Target.SourceRevision != 1 {
		t.Fatalf("approved content: %+v, %v", source, err)
	}
}
