package dynamodb

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	ingestCredHashIndex     = "SecretHashIndex"
	ingestCredPrevHashIndex = "PreviousSecretHashIndex"
)

// EnsureIngestCredentialsTable creates the additive ingest-credential table (Local/tests only).
func EnsureIngestCredentialsTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}
	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: aws.String(tableName)})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe ingest credentials table: %w", err)
	}
	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("ownerId"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("credentialId"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("secretHash"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("previousSecretHash"), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("ownerId"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("credentialId"), KeyType: types.KeyTypeRange},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			{
				IndexName: aws.String(ingestCredHashIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String("secretHash"), KeyType: types.KeyTypeHash},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
				ProvisionedThroughput: &types.ProvisionedThroughput{
					ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(5),
				},
			},
			{
				IndexName: aws.String(ingestCredPrevHashIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String("previousSecretHash"), KeyType: types.KeyTypeHash},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
				ProvisionedThroughput: &types.ProvisionedThroughput{
					ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(5),
				},
			},
		},
		BillingMode: types.BillingModeProvisioned,
		ProvisionedThroughput: &types.ProvisionedThroughput{
			ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(5),
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if !errors.As(err, &inUse) {
			return fmt.Errorf("create ingest credentials table: %w", err)
		}
	}
	return waitTableActive(ctx, client, tableName)
}
