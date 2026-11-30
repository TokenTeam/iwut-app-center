package mongo

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	application "iwut-app-center/internal/application/domain"
	pd "iwut-app-center/internal/profile/domain"
	pp "iwut-app-center/internal/profile/port"
	"iwut-app-center/internal/shared"
)

func (r *ApplicationProfileReviewQueryRepository) ListWorkspace(ctx context.Context, actor shared.AuthID, query pd.ProfileReviewWorkspaceQuery) (*pd.ProfileReviewWorkspacePage, error) {
	if r == nil || r.database == nil || !r.cursorKey.valid || !actor.IsValid() || query.PageSize < 1 || query.PageSize > 100 {
		return nil, pp.ErrProfileReviewQueryStateInconsistent
	}
	position, err := r.decodeWorkspaceCursor(actor, query)
	if err != nil {
		return nil, err
	}
	var technicalContains string
	if technicalName, err := application.NewApplicationName(query.NameContains); err == nil {
		technicalContains = technicalName.Key()
	}
	return withProfileReviewQuerySnapshot(r, ctx, func(tx context.Context, at time.Time) (*pd.ProfileReviewWorkspacePage, error) {
		filter, timeKey, direction, index := profileReviewWorkspaceFilter(actor, query)
		raws, err := r.profileReviewWorkspaceCandidates(tx, filter, timeKey, direction, index, position)
		if err != nil {
			return nil, err
		}
		page := &pd.ProfileReviewWorkspacePage{Items: make([]pd.ProfileReviewWorkspaceItem, 0, query.PageSize), AsOf: at}
		if len(raws) == 0 {
			return page, nil
		}

		appIDs, revisionIDs := make([]string, len(raws)), make([]string, len(raws))
		for i, raw := range raws {
			var appValid, revisionValid bool
			appIDs[i], appValid = raw.Lookup("applicationId").StringValueOK()
			revisionIDs[i], revisionValid = raw.Lookup("profileRevisionId").StringValueOK()
			if !appValid || !revisionValid {
				return nil, pp.ErrProfileReviewQueryStateInconsistent
			}
		}
		apps, err := r.profileReviewQueryApplications(tx, appIDs)
		if err != nil {
			return nil, err
		}
		revisions, err := r.profileReviewQueryRevisions(tx, revisionIDs)
		if err != nil {
			return nil, err
		}
		var last profileReviewWorkspacePosition
		for i, raw := range raws {
			review, err := profileReviewDecisionCandidate(raw)
			if err != nil {
				return nil, pp.ErrProfileReviewQueryStateInconsistent
			}
			item, current, visible, err := projectProfileReviewWorkspaceItem(actor, query, technicalContains, review, apps[appIDs[i]], revisions[revisionIDs[i]])
			if err != nil {
				return nil, err
			}
			if visible {
				if len(page.Items) == int(query.PageSize) {
					// The next match belongs on the next page. Resume before it.
					page.NextPageToken, err = r.encodeWorkspaceCursor(last, actor, query)
					return page, err
				}
				page.Items = append(page.Items, item)
			}
			last = current
		}
		if len(raws) == int(profileReviewQueryScanBudget) {
			page.NextPageToken, err = r.encodeWorkspaceCursor(last, actor, query)
		}
		return page, err
	})
}

func (r *ApplicationProfileReviewQueryRepository) profileReviewWorkspaceCandidates(ctx context.Context, filter bson.M, timeKey string, direction int, index string, position *profileReviewWorkspacePosition) ([]bson.Raw, error) {
	collection := r.database.Collection(applicationProfileReviewsCollectionName)
	order := bson.D{{Key: timeKey, Value: direction}, {Key: "profileReviewId", Value: direction}}
	find := func(limit int64) ([]bson.Raw, error) {
		cursor, err := collection.Find(ctx, filter, options.Find().SetSort(order).SetHint(index).SetLimit(limit))
		if err != nil {
			return nil, err
		}
		var documents []bson.Raw
		err = cursor.All(ctx, &documents)
		return documents, err
	}
	if position == nil {
		return find(profileReviewQueryScanBudget)
	}

	comparator := "$gt"
	if direction < 0 {
		comparator = "$lt"
	}
	// Seek within the cursor's timestamp first. A separate time range then
	// continues in the same index order without rescanning preceding ties.
	filter[timeKey] = position.At
	filter["profileReviewId"] = bson.M{comparator: position.ID}
	ties, err := find(profileReviewQueryScanBudget)
	if err != nil || int64(len(ties)) == profileReviewQueryScanBudget {
		return ties, err
	}
	delete(filter, "profileReviewId")
	filter[timeKey] = bson.M{comparator: position.At}
	remainder, err := find(profileReviewQueryScanBudget - int64(len(ties)))
	return append(ties, remainder...), err
}

func profileReviewWorkspaceFilter(actor shared.AuthID, query pd.ProfileReviewWorkspaceQuery) (bson.M, string, int, string) {
	filter := bson.M{}
	if query.ApplicationID != "" {
		filter["applicationId"] = query.ApplicationID.String()
	}
	if query.Source == pd.ProfileReviewWorkspacePending {
		filter["status"] = string(pd.ProfileReviewStatusPending)
		index := profileReviewQueueIndexName
		if query.ApplicationID != "" {
			index = profileReviewPendingByAppIndex
		}
		return filter, "submittedAt", 1, index
	}
	filter["status"] = profileReviewTerminalStatusFilter()
	index := profileReviewHistoryIndex
	if query.ApplicationID != "" {
		index = profileReviewHistoryByAppIndex
	}
	if query.Source == pd.ProfileReviewWorkspaceMine {
		filter["decision.decidedBy"] = actor.String()
		index = profileReviewHistoryByActorIndex
		if query.ApplicationID != "" {
			index = profileReviewHistoryByBothIndex
		}
	}
	return filter, "decision.decidedAt", -1, index
}

func projectProfileReviewWorkspaceItem(actor shared.AuthID, query pd.ProfileReviewWorkspaceQuery, technicalContains string, review *pd.ApplicationProfileReview, app applicationDocument, revision applicationProfileRevisionDocument) (pd.ProfileReviewWorkspaceItem, profileReviewWorkspacePosition, bool, error) {
	var item pd.ProfileReviewWorkspaceItem
	if err := validateProfileReviewWorkspaceParents(review, app, revision); err != nil {
		return item, profileReviewWorkspacePosition{}, false, err
	}
	position := profileReviewWorkspacePosition{At: review.SubmittedAt(), ID: review.ProfileReviewID()}
	if query.Source == pd.ProfileReviewWorkspacePending {
		if !pendingProfileReviewMatchesRevision(review, revision) || !shared.AuthID(app.AdminID).IsValid() || !shared.AuthID(revision.CreatedBy).IsValid() {
			return item, position, false, pp.ErrProfileReviewQueryStateInconsistent
		}
		if app.LifecycleStatus != "ACTIVE" {
			return item, position, false, nil
		}
		eligibility := profileReviewEligibility(actor, app.AdminID, revision.CreatedBy, review.SubmittedBy().String())
		item.Pending = &eligibility
	} else {
		decision := review.Decision()
		if decision == nil || query.Source == pd.ProfileReviewWorkspaceMine && decision.DecidedBy != actor {
			return item, position, false, pp.ErrProfileReviewQueryStateInconsistent
		}
		position.At = decision.DecidedAt.UTC()
		item.Decided = &pd.ProfileReviewHistoryDecision{Outcome: decision.Outcome, DecidedBy: decision.DecidedBy, DecidedAt: position.At}
	}
	item.SubmittedDisplayName = review.Snapshot().DisplayName().String()
	if query.NameContains != "" {
		switch {
		case strings.Contains(item.SubmittedDisplayName, query.NameContains):
			item.NameMatch = pd.ProfileReviewMatchDisplayName
		case technicalContains != "" && strings.Contains(app.NameKey, technicalContains):
			item.NameMatch = pd.ProfileReviewMatchTechnicalName
		default:
			return item, position, false, nil
		}
	}
	item.ApplicationID, item.ApplicationName = app.ID, app.Name
	item.ProfileRevisionID, item.Sequence = revision.ProfileRevisionID, revision.Sequence
	item.ProfileReviewID, item.Attempt, item.SubmittedAt = review.ProfileReviewID().String(), review.Attempt(), review.SubmittedAt()
	return item, position, true, nil
}

func validateProfileReviewWorkspaceParents(review *pd.ApplicationProfileReview, app applicationDocument, revision applicationProfileRevisionDocument) error {
	if app.ID != review.ApplicationID().String() || revision.ApplicationID != app.ID ||
		revision.ProfileRevisionID != review.ProfileRevisionID().String() || revision.Sequence < 1 {
		return pp.ErrProfileReviewQueryStateInconsistent
	}
	name, err := application.NewApplicationName(app.Name)
	if err != nil || name.Key() != app.NameKey {
		return pp.ErrProfileReviewQueryStateInconsistent
	}
	switch app.LifecycleStatus {
	case "ACTIVE", "CLOSING", "CLOSED":
		return nil
	default:
		return pp.ErrProfileReviewQueryStateInconsistent
	}
}

func (r *ApplicationProfileReviewQueryRepository) GetHistory(ctx context.Context, actor shared.AuthID, source pd.ProfileReviewWorkspaceSource, applicationID shared.ApplicationID, revisionID pd.ApplicationProfileRevisionID, reviewID pd.ApplicationProfileReviewID) (*pd.ProfileReviewHistoryDetail, error) {
	if r == nil || r.database == nil {
		return nil, pp.ErrProfileReviewQueryStateInconsistent
	}
	return withProfileReviewQuerySnapshot(r, ctx, func(tx context.Context, at time.Time) (*pd.ProfileReviewHistoryDetail, error) {
		filter := bson.M{
			"applicationId": applicationID.String(), "profileRevisionId": revisionID.String(), "profileReviewId": reviewID.String(),
			"status": profileReviewTerminalStatusFilter(),
		}
		if source == pd.ProfileReviewWorkspaceMine {
			filter["decision.decidedBy"] = actor.String()
		}
		raw, err := r.database.Collection(applicationProfileReviewsCollectionName).FindOne(tx, filter).Raw()
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, pp.ErrProfileReviewQueryNotFound
		}
		if err != nil {
			return nil, err
		}
		review, err := profileReviewDecisionCandidate(raw)
		if err != nil || review.Decision() == nil {
			return nil, pp.ErrProfileReviewQueryStateInconsistent
		}
		apps, err := r.profileReviewQueryApplications(tx, []string{applicationID.String()})
		if err != nil {
			return nil, err
		}
		revisions, err := r.profileReviewQueryRevisions(tx, []string{revisionID.String()})
		if err != nil {
			return nil, err
		}
		app, revision := apps[applicationID.String()], revisions[revisionID.String()]
		if err = validateProfileReviewWorkspaceParents(review, app, revision); err != nil {
			return nil, err
		}
		policy, err := r.loadBoundProfileReviewPolicy(tx, review.PolicyVersion())
		if err != nil {
			return nil, err
		}
		return &pd.ProfileReviewHistoryDetail{ApplicationName: app.Name, Sequence: revision.Sequence, Review: review, ReviewPolicy: policy, AsOf: at}, nil
	})
}
