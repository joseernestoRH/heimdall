package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	agentJobIndex         = "agent-job-index"
	jobDeadlineIndex      = "job-deadline-index"
	attrJobAgentKey       = "agentKey"
	attrJobStatusSK       = "statusSk"
	attrJobDeadlineBucket = "deadlineBucket"
	attrJobDeadlineSK     = "deadlineSk"
)

// EnsureAgentsTable creates the single-table agents store for DynamoDB Local/tests.
func EnsureAgentsTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}
	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: aws.String(tableName)})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe agents table: %w", err)
	}
	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrAgentPK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrAgentSK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrJobAgentKey), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrJobStatusSK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrJobDeadlineBucket), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrJobDeadlineSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrAgentPK), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(attrAgentSK), KeyType: types.KeyTypeRange},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			{
				IndexName: aws.String(agentJobIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String(attrJobAgentKey), KeyType: types.KeyTypeHash},
					{AttributeName: aws.String(attrJobStatusSK), KeyType: types.KeyTypeRange},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
				ProvisionedThroughput: &types.ProvisionedThroughput{
					ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(5),
				},
			},
			{
				IndexName: aws.String(jobDeadlineIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String(attrJobDeadlineBucket), KeyType: types.KeyTypeHash},
					{AttributeName: aws.String(attrJobDeadlineSK), KeyType: types.KeyTypeRange},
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
			return fmt.Errorf("create agents table: %w", err)
		}
	}
	if err := waitTableActive(ctx, client, tableName); err != nil {
		return err
	}
	// TTL on expiresAt for grants and terminal jobs (eventual cleanup only).
	_, err = client.UpdateTimeToLive(ctx, &awsdynamodb.UpdateTimeToLiveInput{
		TableName: aws.String(tableName),
		TimeToLiveSpecification: &types.TimeToLiveSpecification{
			AttributeName: aws.String(attrExpiresAt),
			Enabled:       aws.Bool(true),
		},
	})
	if err != nil {
		// Local may already have TTL configured; ignore conflict-like errors after a short wait.
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}
