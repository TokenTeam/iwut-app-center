package mongo

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	dm "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const scriptScopeSourceMigrationID = "0045_script_scope_sources"

func (m *Migrator) applyScriptScopeSourceMigration(ctx context.Context) error {
	sources := bson.M{"$jsonSchema": bson.M{"bsonType": "object", "required": bson.A{"_id", "target", "operationId"},
		"properties": bson.M{"_id": bson.M{"bsonType": "string"}, "operationId": bson.M{"bsonType": "string"},
			"target": scriptScopeTargetSchema()}}}
	if err := m.ensureValidatedCollection(ctx, scriptScopeSources, bson.D{{Key: "$jsonSchema", Value: sources["$jsonSchema"]}}); err != nil {
		return err
	}
	if _, err := m.database.Collection(scriptScopeSources).Indexes().CreateOne(ctx, dm.IndexModel{
		Keys:    bson.D{{Key: "_id", Value: 1}, {Key: "confirmedOperationId", Value: 1}},
		Options: options.Index().SetName("ix_script_scope_confirmed").SetPartialFilterExpression(bson.M{"confirmedOperationId": bson.M{"$exists": true}}),
	}); err != nil {
		return err
	}
	tasks := bson.M{"$jsonSchema": bson.M{"bsonType": "object",
		"required": bson.A{"_id", "target", "status", "attempts", "leaseUntil", "nextAttemptAt"},
		"properties": bson.M{"_id": bson.M{"bsonType": "string"}, "target": scriptScopeTargetSchema(),
			"status":     bson.M{"enum": bson.A{"PENDING", "COMPLETE", "BLOCKED"}},
			"attempts":   bson.M{"bsonType": "long", "minimum": int64(0)},
			"leaseUntil": bson.M{"bsonType": "date"}, "nextAttemptAt": bson.M{"bsonType": "date"}}}}
	if err := m.ensureValidatedCollection(ctx, scriptScopeOperations, bson.D{{Key: "$jsonSchema", Value: tasks["$jsonSchema"]}}); err != nil {
		return err
	}
	_, err := m.database.Collection(scriptScopeOperations).Indexes().CreateOne(ctx, dm.IndexModel{
		Keys:    bson.D{{Key: "status", Value: 1}, {Key: "nextAttemptAt", Value: 1}, {Key: "_id", Value: 1}},
		Options: options.Index().SetName("ix_script_scope_pending"),
	})
	return err
}

func scriptScopeTargetSchema() bson.M {
	return bson.M{"bsonType": "object", "required": bson.A{"kind", "scopename", "resourceid", "sourcerevision"},
		"properties": bson.M{"kind": bson.M{"enum": bson.A{"RESOURCE_STATE", "CONTENT_REGISTRATION"}},
			"scopename": bson.M{"bsonType": "string"}, "resourceid": bson.M{"bsonType": "string"},
			"sourcerevision": bson.M{"bsonType": "long", "minimum": int64(1)}}}
}
