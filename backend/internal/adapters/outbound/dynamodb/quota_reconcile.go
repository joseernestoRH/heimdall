package dynamodb

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// CountMonitorsByOwner scans the monitors table and returns owner → count for
// real monitor rows. QUOTA# counter items are skipped.
func (r *MonitorRepository) CountMonitorsByOwner(ctx context.Context) (map[string]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	counts := make(map[string]int)
	var startKey map[string]types.AttributeValue
	for {
		out, err := r.client.Scan(ctx, &awsdynamodb.ScanInput{
			TableName:                aws.String(r.tableName),
			ProjectionExpression:     aws.String("#id, #ownerId"),
			ExpressionAttributeNames: map[string]string{"#id": attrMonitorID, "#ownerId": attrOwnerID},
			ExclusiveStartKey:        startKey,
			Limit:                    aws.Int32(100),
		})
		if err != nil {
			return nil, fmt.Errorf("scan monitors for quota: %w", err)
		}
		for _, raw := range out.Items {
			idAttr, ok := raw[attrMonitorID].(*types.AttributeValueMemberS)
			if !ok || idAttr.Value == "" || isQuotaMonitorID(idAttr.Value) {
				continue
			}
			ownerAttr, ok := raw[attrOwnerID].(*types.AttributeValueMemberS)
			if !ok {
				continue
			}
			owner := strings.TrimSpace(ownerAttr.Value)
			if owner == "" {
				continue
			}
			counts[owner]++
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	return counts, nil
}

// WriteOwnerQuota sets QUOTA#ownerId.count to n (absolute replace).
func (r *MonitorRepository) WriteOwnerQuota(ctx context.Context, ownerID string, n int, dryRun bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return fmt.Errorf("ownerID must not be empty")
	}
	if n < 0 {
		return fmt.Errorf("count must be >= 0")
	}
	if dryRun {
		return nil
	}
	_, err := r.client.PutItem(ctx, &awsdynamodb.PutItemInput{
		TableName: aws.String(r.tableName),
		Item: map[string]types.AttributeValue{
			attrMonitorID:  &types.AttributeValueMemberS{Value: quotaMonitorID(ownerID)},
			attrQuotaCount: &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", n)},
		},
	})
	if err != nil {
		return fmt.Errorf("put quota counter: %w", err)
	}
	return nil
}

// MarkQuotaCounted sets quotaCounted=true on monitor rows for the given owners
// that lack the attribute, so deletes decrement QUOTA#.
func (r *MonitorRepository) MarkQuotaCounted(ctx context.Context, ownerIDs []string, dryRun bool) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if dryRun || len(ownerIDs) == 0 {
		return 0, nil
	}
	want := make(map[string]struct{}, len(ownerIDs))
	for _, o := range ownerIDs {
		o = strings.TrimSpace(o)
		if o != "" {
			want[o] = struct{}{}
		}
	}
	marked := 0
	var startKey map[string]types.AttributeValue
	for {
		out, err := r.client.Scan(ctx, &awsdynamodb.ScanInput{
			TableName: aws.String(r.tableName),
			ProjectionExpression: aws.String("#id, #ownerId, #qc"),
			ExpressionAttributeNames: map[string]string{
				"#id":      attrMonitorID,
				"#ownerId": attrOwnerID,
				"#qc":      attrQuotaCounted,
			},
			ExclusiveStartKey: startKey,
			Limit:             aws.Int32(50),
		})
		if err != nil {
			return marked, fmt.Errorf("scan for quotaCounted: %w", err)
		}
		for _, raw := range out.Items {
			idAttr, ok := raw[attrMonitorID].(*types.AttributeValueMemberS)
			if !ok || isQuotaMonitorID(idAttr.Value) {
				continue
			}
			ownerAttr, ok := raw[attrOwnerID].(*types.AttributeValueMemberS)
			if !ok {
				continue
			}
			if _, ok := want[strings.TrimSpace(ownerAttr.Value)]; !ok {
				continue
			}
			if itemQuotaCounted(raw) {
				continue
			}
			_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
				TableName: aws.String(r.tableName),
				Key: map[string]types.AttributeValue{
					attrMonitorID: &types.AttributeValueMemberS{Value: idAttr.Value},
				},
				UpdateExpression: aws.String("SET #qc = :t"),
				ExpressionAttributeNames: map[string]string{
					"#qc": attrQuotaCounted,
				},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":t": &types.AttributeValueMemberBOOL{Value: true},
				},
			})
			if err != nil {
				return marked, fmt.Errorf("mark quotaCounted %s: %w", idAttr.Value, err)
			}
			marked++
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	return marked, nil
}
