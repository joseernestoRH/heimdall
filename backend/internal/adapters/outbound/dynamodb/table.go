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

// EnsureDueIndex adds the sparse due GSI to an existing monitors table when missing
// (Local/tests and non-destructive upgrades). Production should prefer Terraform,
// but this avoids requiring table recreation for pre-T006 Local tables.
func EnsureDueIndex(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}
	out, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		return fmt.Errorf("describe table for due index: %w", err)
	}
	for _, gsi := range out.Table.GlobalSecondaryIndexes {
		if gsi.IndexName != nil && *gsi.IndexName == dueNextCheckAtIndex {
			return nil
		}
	}
	_, err = client.UpdateTable(ctx, &awsdynamodb.UpdateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrDueBucket), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrDueSK), AttributeType: types.ScalarAttributeTypeS},
		},
		GlobalSecondaryIndexUpdates: []types.GlobalSecondaryIndexUpdate{
			{
				Create: &types.CreateGlobalSecondaryIndexAction{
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
		},
	})
	if err != nil {
		return fmt.Errorf("create due index: %w", err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		desc, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
			TableName: aws.String(tableName),
		})
		if err != nil {
			return fmt.Errorf("describe while waiting for due index: %w", err)
		}
		ready := false
		for _, gsi := range desc.Table.GlobalSecondaryIndexes {
			if gsi.IndexName != nil && *gsi.IndexName == dueNextCheckAtIndex &&
				gsi.IndexStatus == types.IndexStatusActive {
				ready = true
			}
		}
		if ready {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for due index on %s", tableName)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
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

// EnsureIncidentsTable creates the incidents table when missing (Local/tests only).
func EnsureIncidentsTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}
	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: aws.String(tableName)})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe incidents table: %w", err)
	}
	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrIncMonitorID), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrIncSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrIncMonitorID), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(attrIncSK), KeyType: types.KeyTypeRange},
		},
		BillingMode: types.BillingModeProvisioned,
		ProvisionedThroughput: &types.ProvisionedThroughput{
			ReadCapacityUnits: aws.Int64(5), WriteCapacityUnits: aws.Int64(5),
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if !errors.As(err, &inUse) {
			return fmt.Errorf("create incidents table: %w", err)
		}
	}
	return waitTableActive(ctx, client, tableName)
}

// EnsureAlertEventsTable creates the alert outbox table + deliveryDue GSI (Local/tests only).
func EnsureAlertEventsTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}
	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: aws.String(tableName)})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe alert events table: %w", err)
	}
	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrEvID), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrEvDueBucket), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrEvDueSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrEvID), KeyType: types.KeyTypeHash},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{
			{
				IndexName: aws.String(alertDueIndex),
				KeySchema: []types.KeySchemaElement{
					{AttributeName: aws.String(attrEvDueBucket), KeyType: types.KeyTypeHash},
					{AttributeName: aws.String(attrEvDueSK), KeyType: types.KeyTypeRange},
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
			return fmt.Errorf("create alert events table: %w", err)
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
