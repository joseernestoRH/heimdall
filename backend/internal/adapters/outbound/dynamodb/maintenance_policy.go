package dynamodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

var (
	maintenanceTableName = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,255}$`)
	maintenanceRegion    = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[1-9][0-9]*$`)
	maintenanceRole      = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):iam::([0-9]{12}):role/((?:[A-Za-z0-9+=,.@_-]+/)*)[A-Za-z0-9+=,.@_-]{1,64}$`)
)

// VerifyMaintenancePolicy reads the AWS monitors-table write fence. The caller
// must pin the opaque revision across pages and resumes. An eventually consistent
// policy read cannot prove propagation or drain old writers; see the runbook.
func VerifyMaintenancePolicy(ctx context.Context, client *awsdynamodb.Client, table, roleARN string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if client == nil || !maintenanceTableName.MatchString(table) {
		return "", errors.New("maintenance requires a DynamoDB client and physical table name")
	}
	role := maintenanceRole.FindStringSubmatch(roleARN)
	region := client.Options().Region
	if role == nil || !maintenanceRegion.MatchString(region) ||
		len(role[3]) > 511 || strings.HasPrefix(role[3], "aws-service-role/") ||
		strings.HasPrefix(region, "cn-") != (role[1] == "aws-cn") ||
		strings.HasPrefix(region, "us-gov-") != (role[1] == "aws-us-gov") {
		return "", errors.New("maintenance requires an exact IAM migration role ARN in the table partition")
	}

	desc, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: aws.String(table)})
	if err != nil {
		return "", fmt.Errorf("describe maintenance table: %w", err)
	}
	t := desc.Table
	wantARN := fmt.Sprintf("arn:%s:dynamodb:%s:%s:table/%s", role[1], region, role[2], table)
	if t == nil || t.TableStatus != types.TableStatusActive || aws.ToString(t.TableName) != table ||
		aws.ToString(t.TableArn) != wantARN || strings.TrimSpace(aws.ToString(t.TableId)) == "" {
		return "", errors.New("maintenance requires the active physical table in the migration role account")
	}
	if len(t.Replicas) != 0 || t.GlobalTableVersion != nil || len(t.GlobalTableWitnesses) != 0 ||
		t.MultiRegionConsistency != "" || t.GlobalTableSettingsReplicationMode != "" || t.DisassociationProtectionEnabled != nil {
		return "", errors.New("maintenance does not support global or replicated tables")
	}

	out, err := client.GetResourcePolicy(ctx, &awsdynamodb.GetResourcePolicyInput{ResourceArn: t.TableArn})
	if err != nil {
		return "", fmt.Errorf("read maintenance policy: %w", err)
	}
	revision := aws.ToString(out.RevisionId)
	if revision == "" || revision == "NO_POLICY" || strings.TrimSpace(revision) != revision {
		return "", errors.New("missing or invalid maintenance policy revision")
	}
	if !matchesMaintenancePolicy(aws.ToString(out.Policy), wantARN, roleARN) {
		return "", errors.New("monitors policy does not match the exclusive migration write deny")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return revision, nil
}

func matchesMaintenancePolicy(policy, tableARN, roleARN string) bool {
	if len(policy) > 20*1024 { // DynamoDB's resource policy size limit.
		return false
	}
	// TransactWriteItems uses the underlying item actions. PartiQL APIs
	// (including batches and transactions) use statement permissions.
	want := map[string]any{
		"Version": "2012-10-17",
		"Statement": []any{map[string]any{
			"Effect":    "Deny",
			"Principal": "*",
			"Resource":  tableARN,
			"Action": []string{
				"dynamodb:BatchWriteItem",
				"dynamodb:DeleteItem",
				"dynamodb:PartiQLDelete",
				"dynamodb:PartiQLInsert",
				"dynamodb:PartiQLUpdate",
				"dynamodb:PutItem",
				"dynamodb:StartBulkPutItems",
				"dynamodb:UpdateItem",
			},
			"Condition": map[string]any{"ArnNotEquals": map[string]any{"aws:PrincipalArn": roleARN}},
		}},
	}
	dec := json.NewDecoder(strings.NewReader(policy))
	if !matchPolicyValue(dec, want) {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

// Consume the exact template once. Unlike unmarshalling into structs or maps,
// this rejects duplicate keys, case aliases and unexpected conditions. Recursion
// is bounded by the template, not the input.
func matchPolicyValue(dec *json.Decoder, want any) bool {
	if actions, ok := want.([]string); ok {
		var got []string
		if err := dec.Decode(&got); err != nil {
			return false
		}
		slices.Sort(got)
		return slices.Equal(got, actions)
	}
	token, err := dec.Token()
	if err != nil {
		return false
	}
	switch expected := want.(type) {
	case map[string]any:
		if token != json.Delim('{') {
			return false
		}
		for dec.More() {
			key, err := dec.Token()
			name, ok := key.(string)
			if err != nil || !ok || !matchPolicyValue(dec, expected[name]) {
				return false
			}
			delete(expected, name)
		}
		end, err := dec.Token()
		return err == nil && end == json.Delim('}') && len(expected) == 0
	case []any:
		if token != json.Delim('[') {
			return false
		}
		for _, item := range expected {
			if !matchPolicyValue(dec, item) {
				return false
			}
		}
		end, err := dec.Token()
		return err == nil && end == json.Delim(']')
	case string:
		return token == expected
	default:
		return false
	}
}
