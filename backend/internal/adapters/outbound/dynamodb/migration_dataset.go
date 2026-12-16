package dynamodb

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// MigrationDataset binds evidence to physical tables, not reusable names.
// Restoring a backup or recreating either table requires fresh verification.
func MigrationDataset(ctx context.Context, client *ddb.Client, monitors, related string) (string, error) {
	h := sha256.New()
	for _, name := range []string{monitors, related} {
		out, err := client.DescribeTable(ctx, &ddb.DescribeTableInput{TableName: aws.String(name)})
		if err != nil {
			return "", fmt.Errorf("describe migration dataset: %w", err)
		}
		t := out.Table
		if t == nil || t.TableStatus != types.TableStatusActive || aws.ToString(t.TableName) != name ||
			aws.ToString(t.TableArn) == "" {
			return "", fmt.Errorf("migration dataset requires an active table with physical identity")
		}
		id := aws.ToString(t.TableId)
		// DynamoDB Local 2.x omits TableId. Never fall back on an AWS ARN.
		if id == "" && client.Options().BaseEndpoint != nil && strings.HasPrefix(*t.TableArn, "arn:aws:dynamodb:ddblocal:") && t.CreationDateTime != nil {
			id = fmt.Sprintf("local:%d", t.CreationDateTime.UnixNano())
		}
		if id == "" {
			return "", fmt.Errorf("missing physical table ID")
		}
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00", name, *t.TableArn, id)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
