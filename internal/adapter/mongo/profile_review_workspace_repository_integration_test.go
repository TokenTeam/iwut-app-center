package mongo

import (
	"errors"
	"sort"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	pd "iwut-app-center/internal/profile/domain"
	pp "iwut-app-center/internal/profile/port"
	"iwut-app-center/internal/shared"
)

func TestProfileReviewWorkspaceIntegration_BRPRF057(t *testing.T) {
	db := migratedIntegrationDatabase(t, integrationClient(t))
	repository := profileReviewQueryTestRepository(t, db)
	writer := NewApplicationProfileRevisionRepository(db)
	actor := shared.AuthID("history-reviewer")
	at := time.Date(2026, 11, 30, 1, 2, 3, 0, time.UTC)
	_, first := createPendingProfileReviewQueryFixture(t, db, "closed-admin", "closed_review", at)
	_, second := createPendingProfileReviewQueryFixture(t, db, "active-admin", "active_review", at)
	reject := func(review *pd.ApplicationProfileReview, reviewer shared.AuthID) {
		t.Helper()
		reason := "Original review evidence"
		_, err := writer.DecideReview(t.Context(), pp.ProfileReviewDecisionInput{
			ApplicationID: review.ApplicationID(), ProfileRevisionID: review.ProfileRevisionID(), ProfileReviewID: review.ProfileReviewID(),
			ReviewerID: reviewer, Permissions: []string{pd.ProfileReviewPermission}, ExpectedRevision: 2,
			PolicyVersion: pd.InitialProfileReviewPolicyVersion, Outcome: "REJECT", Reason: &reason, DecidedAt: at.Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	reject(first, actor)
	reject(second, "another-reviewer")

	// Closure retains both an earlier terminal review and the unresolved
	// submission. The lifecycle change here is a read fixture.
	draft, err := writer.CreateDraft(t.Context(), first.SubmittedBy(), profileDraftFixture(t, first.ApplicationID(), first.SubmittedBy()))
	if err != nil {
		t.Fatal(err)
	}
	retained, err := writer.SubmitDraft(t.Context(), first.ApplicationID(), draft.ProfileRevisionID(), first.SubmittedBy(), draft.Revision(), profileReviewID(t), at.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Collection(applicationsCollectionName).UpdateOne(t.Context(), bson.M{"id": first.ApplicationID().String()},
		bson.M{"$set": bson.M{"lifecycleStatus": "CLOSING"}}, options.UpdateOne().SetBypassDocumentValidation(true))
	if err != nil {
		t.Fatal(err)
	}
	page, err := repository.ListWorkspace(t.Context(), actor, pd.ProfileReviewWorkspaceQuery{Source: pd.ProfileReviewWorkspacePending, ApplicationID: first.ApplicationID(), PageSize: 20})
	if err != nil || len(page.Items) != 0 {
		t.Fatal("closed pending entered the queue", page, err)
	}
	if _, err = repository.GetHistory(t.Context(), actor, pd.ProfileReviewWorkspaceAll, first.ApplicationID(), draft.ProfileRevisionID(), retained.Review.ProfileReviewID()); !errors.Is(err, pp.ErrProfileReviewQueryNotFound) {
		t.Fatal("closed pending entered history", err)
	}
	query := pd.ProfileReviewWorkspaceQuery{Source: pd.ProfileReviewWorkspaceAll, PageSize: 1}
	want := []string{first.ProfileReviewID().String(), second.ProfileReviewID().String()}
	sort.Sort(sort.Reverse(sort.StringSlice(want)))
	for _, id := range want {
		page, err := repository.ListWorkspace(t.Context(), actor, query)
		if err != nil || len(page.Items) != 1 || page.Items[0].ProfileReviewID != id || !page.Items[0].Decided.DecidedAt.Equal(at.Add(time.Hour)) {
			t.Fatal("wrong terminal ordering or actor filter", page, err)
		}
		query.PageToken = page.NextPageToken
	}
	if query.PageToken != "" {
		t.Fatal("unexpected continuation")
	}
	query.Source = pd.ProfileReviewWorkspaceMine
	query.ApplicationID = first.ApplicationID()
	page, err = repository.ListWorkspace(t.Context(), actor, query)
	if err != nil || len(page.Items) != 1 || page.Items[0].ProfileReviewID != first.ProfileReviewID().String() {
		t.Fatal("missing actual decision in closed history", page, err)
	}
	history, err := repository.GetHistory(t.Context(), actor, pd.ProfileReviewWorkspaceMine, first.ApplicationID(), first.ProfileRevisionID(), first.ProfileReviewID())
	if err != nil || history.Review.Snapshot().DisplayName() != first.Snapshot().DisplayName() ||
		history.Review.Decision().DecidedBy != actor || history.ReviewPolicy.Version != pd.InitialProfileReviewPolicyVersion {
		t.Fatal("closed review lost original evidence", history, err)
	}
}
