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

// EnsureMonitorsTable creates the monitors table when missing. It is intended
// for DynamoDB Local and automated tests only. Production tables must be
// provisioned externally (for example via Terraform) and must not be created
// by the application process at startup.
func EnsureMonitorsTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}

	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe table: %w", err)
	}

	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrMonitorID), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrOwnerID), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrOwnerCreatedSK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrDueBucket), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrDueSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrMonitorID), KeyType: types.KeyTypeHash},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			{
				IndexName: aws.String(ownerCreatedAtIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String(attrOwnerID), KeyType: types.KeyTypeHash},
					{AttributeName: aws.String(attrOwnerCreatedSK), KeyType: types.KeyTypeRange},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
				ProvisionedThroughput: &types.ProvisionedThroughput{
					ReadCapacityUnits:  aws.Int64(5),
					WriteCapacityUnits: aws.Int64(5),
				},
			},
			{
				IndexName: aws.String(dueNextCheckAtIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String(attrDueBucket), KeyType: types.KeyTypeHash},
					{AttributeName: aws.String(attrDueSK), KeyType: types.KeyTypeRange},
				},
				Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
				ProvisionedThroughput: &types.ProvisionedThroughput{
					ReadCapacityUnits:  aws.Int64(5),
					WriteCapacityUnits: aws.Int64(5),
				},
			},
		},
		BillingMode: types.BillingModeProvisioned,
		ProvisionedThroughput: &types.ProvisionedThroughput{
			ReadCapacityUnits:  aws.Int64(5),
			WriteCapacityUnits: aws.Int64(5),
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if !errors.As(err, &inUse) {
			return fmt.Errorf("create table: %w", err)
		}
	}

	return waitTableActive(ctx, client, tableName)
}

// EnsureChecksTable creates the checks history table when missing (Local/tests only).
func EnsureChecksTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}

	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe checks table: %w", err)
	}

	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrCheckMonitorID), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrCheckSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrCheckMonitorID), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(attrCheckSK), KeyType: types.KeyTypeRange},
		},
		BillingMode: types.BillingModeProvisioned,
		ProvisionedThroughput: &types.ProvisionedThroughput{
			ReadCapacityUnits:  aws.Int64(5),
			WriteCapacityUnits: aws.Int64(5),
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if !errors.As(err, &inUse) {
			return fmt.Errorf("create checks table: %w", err)
		}
	}
	return waitTableActive(ctx, client, tableName)
}

func waitTableActive(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		out, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
			TableName: aws.String(tableName),
		})
		if err != nil {
			return fmt.Errorf("describe table while waiting: %w", err)
		}
		if out.Table != nil && out.Table.TableStatus == types.TableStatusActive {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for table %s to become ACTIVE", tableName)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
