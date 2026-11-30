package mongo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	pd "iwut-app-center/internal/profile/domain"
)

const (
	profileReviewWorkspaceMigrationID = "0047_profile_review_workspace"
	profileReviewPendingByAppIndex    = "ix_profile_review_pending_app_time_id"
	profileReviewHistoryIndex         = "ix_profile_review_history_time_id"
	profileReviewHistoryByAppIndex    = "ix_profile_review_history_app_time_id"
	profileReviewHistoryByActorIndex  = "ix_profile_review_history_actor_time_id"
	profileReviewHistoryByBothIndex   = "ix_profile_review_history_actor_app_time_id"
)

func profileReviewTerminalStatusFilter() bson.M {
	return bson.M{"$in": bson.A{string(pd.ProfileReviewStatusApproved), string(pd.ProfileReviewStatusRejected)}}
}

func (m *Migrator) applyProfileReviewWorkspaceMigration(ctx context.Context) error {
	terminal := bson.M{"status": profileReviewTerminalStatusFilter()}
	historyKeys := bson.D{{Key: "decision.decidedAt", Value: -1}, {Key: "profileReviewId", Value: -1}}
	app := bson.E{Key: "applicationId", Value: 1}
	actor := bson.E{Key: "decision.decidedBy", Value: 1}
	_, err := m.database.Collection(applicationProfileReviewsCollectionName).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{app, {Key: "submittedAt", Value: 1}, {Key: "profileReviewId", Value: 1}},
			Options: options.Index().SetName(profileReviewPendingByAppIndex).
				SetPartialFilterExpression(bson.M{"status": string(pd.ProfileReviewStatusPending)}),
		},
		{Keys: historyKeys, Options: options.Index().SetName(profileReviewHistoryIndex).SetPartialFilterExpression(terminal)},
		{Keys: append(bson.D{app}, historyKeys...), Options: options.Index().SetName(profileReviewHistoryByAppIndex).SetPartialFilterExpression(terminal)},
		{Keys: append(bson.D{actor}, historyKeys...), Options: options.Index().SetName(profileReviewHistoryByActorIndex).SetPartialFilterExpression(terminal)},
		{Keys: append(bson.D{actor, app}, historyKeys...), Options: options.Index().SetName(profileReviewHistoryByBothIndex).SetPartialFilterExpression(terminal)},
	})
	return err
}
