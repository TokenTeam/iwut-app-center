package mongo

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"

	"iwut-app-center/internal/shared"
)

const scopeValidationMigrationID = "0046_item_scope_validation"

type scopeValidationItemDocument struct {
	Name             string `bson:"name"`
	Revision         int64  `bson:"revision"`
	Requestable      bool   `bson:"requestable"`
	Available        bool   `bson:"available"`
	LocalScriptProof bool   `bson:"localScriptProof"`
	SourceRevision   int64  `bson:"sourceRevision,omitempty"`
	SourceDigest     string `bson:"sourceDigest,omitempty"`
}

func scopeValidationToDocument(items []shared.ScopeValidationItem) *[]scopeValidationItemDocument {
	if items == nil {
		return nil
	}
	out := make([]scopeValidationItemDocument, 0, len(items))
	for _, item := range items {
		out = append(out, scopeValidationItemDocument(item))
	}
	return &out
}

func scopeValidationFromDocument(document *[]scopeValidationItemDocument) []shared.ScopeValidationItem {
	if document == nil {
		return nil
	}
	items := make([]shared.ScopeValidationItem, 0, len(*document))
	for _, item := range *document {
		items = append(items, shared.ScopeValidationItem(item))
	}
	return items
}

func (d applicationPublicationHistoryDocument) validScopeValidation() bool {
	if d.ScopeCatalogRevision != nil {
		return *d.ScopeCatalogRevision > 0 && d.ScopeValidation == nil
	}
	return shared.ValidScopeValidation(scopeValidationFromDocument(d.ScopeValidation), false)
}

func (m *Migrator) applyScopeValidationMigration(ctx context.Context) error {
	review := scriptDependencyReviewValidator()
	reviewRoot := review[0].Value.(bson.A)[0].(bson.D)
	schema := schemaDocument(reviewRoot, "$jsonSchema")
	props := schemaDocument(schema, "properties")
	decision := schemaDocument(props, "decision")[0].Value.(bson.A)[1].(bson.D)
	approvalVariants := schemaDocument(schemaDocument(decision, "properties"), "approvalValidation")[0].Value.(bson.A)
	approvalVariants[1] = withItemScopeEvidence(approvalVariants[1].(bson.D))
	reviewRoot[0].Value = withItemScopeEvidence(schema)
	if err := m.ensureValidatedCollection(ctx, applicationReviewsCollectionName, review); err != nil {
		return fmt.Errorf("install review scope validation schema: %w", err)
	}
	history := applicationPublicationHistoryValidatorWithTestClear(true)
	historyBody := history[0].Value.(bson.A)
	addSchemaProperty(schemaDocument(historyBody[0].(bson.D), "$jsonSchema"), "scopeValidation", scopeEvidenceSchema())
	historyBody[1] = historyScopeExpression(historyBody[1])
	return m.ensureValidatedCollection(ctx, applicationPublicationHistoryCollectionName, history)
}

func withItemScopeEvidence(schema bson.D) bson.D {
	addSchemaProperty(schema, "scopeValidation", scopeEvidenceSchema())
	for i, field := range schema {
		if field.Key == "required" {
			required := bson.A{}
			for _, key := range field.Value.(bson.A) {
				if key != "scopeCatalogRevision" {
					required = append(required, key)
				}
			}
			schema[i].Value = required
			break
		}
	}
	// An old revision remains historical evidence. New writes carry an explicit
	// array, even when no scopes were declared.
	return append(schema, bson.E{Key: "oneOf", Value: bson.A{
		bson.D{{Key: "required", Value: bson.A{"scopeCatalogRevision"}}},
		bson.D{{Key: "required", Value: bson.A{"scopeValidation"}}},
	}})
}

func scopeEvidenceSchema() bson.D {
	return bson.D{{Key: "bsonType", Value: "array"}, {Key: "maxItems", Value: 32},
		{Key: "items", Value: scopeEvidenceItemSchema(bson.A{"name", "revision", "requestable", "available", "localScriptProof"}, bson.D{
			{Key: "name", Value: nonEmptyStringSchema()},
			{Key: "revision", Value: bson.D{{Key: "bsonType", Value: "long"}, {Key: "minimum", Value: int64(0)}}},
			{Key: "requestable", Value: bson.D{{Key: "bsonType", Value: "bool"}}},
			{Key: "available", Value: bson.D{{Key: "bsonType", Value: "bool"}}},
			{Key: "sourceRevision", Value: positiveLongSchema()},
			{Key: "sourceDigest", Value: bson.D{{Key: "bsonType", Value: "string"}, {Key: "pattern", Value: "^[a-f0-9]{64}$"}}},
			{Key: "localScriptProof", Value: bson.D{{Key: "bsonType", Value: "bool"}}},
		})}}
}

func historyScopeExpression(value any) any {
	switch v := value.(type) {
	case bson.A:
		for i, child := range v {
			v[i] = historyScopeExpression(child)
		}
	case bson.D:
		for i, child := range v {
			v[i].Value = historyScopeExpression(child.Value)
		}
	case string:
		if v == "$scopeCatalogRevision" {
			return bson.D{{Key: "$ifNull", Value: bson.A{"$scopeValidation", "$scopeCatalogRevision"}}}
		}
	}
	return value
}

func scopeEvidenceItemSchema(required bson.A, properties bson.D) bson.D {
	return bson.D{{Key: "bsonType", Value: "object"}, {Key: "required", Value: required},
		{Key: "additionalProperties", Value: false}, {Key: "properties", Value: properties}}
}
