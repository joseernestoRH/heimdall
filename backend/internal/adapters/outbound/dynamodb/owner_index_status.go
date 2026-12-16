package dynamodb

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	// IncidentOwnerIndexName is the ownerOpenedAt GSI (all incidents for an owner).
	IncidentOwnerIndexName = incidentOwnerIndex
	// IncidentOpenOwnerIndexName is the sparse open-incident GSI.
	IncidentOpenOwnerIndexName = incidentOpenOwnerIndex
)

// OwnerIndexCount is one GSI as reported by DescribeTable.
// ItemCount is the approximate value DynamoDB publishes, not a live tally.
type OwnerIndexCount struct {
	Name      string
	Status    string
	ItemCount int64
}

// OwnerIndexReport is the incidents table and its owner GSIs.
type OwnerIndexReport struct {
	TableName   string
	TableStatus string
	ItemCount   int64
	Indexes     []OwnerIndexCount
}

// Count returns the approximate item count for an index name, or 0.
func (r OwnerIndexReport) Count(name string) int64 {
	for _, ix := range r.Indexes {
		if ix.Name == name {
			return ix.ItemCount
		}
	}
	return 0
}

// RequireIncidentOwnerIndexesActive describes the incidents table and returns
// an error unless the table and both owner GSIs are ACTIVE.
func RequireIncidentOwnerIndexesActive(ctx context.Context, client *awsdynamodb.Client, tableName string) (OwnerIndexReport, error) {
	if client == nil {
		return OwnerIndexReport{}, fmt.Errorf("dynamodb client is nil")
	}
	tableName = strings.TrimSpace(tableName)
	if tableName == "" {
		return OwnerIndexReport{}, fmt.Errorf("incidents table name is empty")
	}
	out, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err != nil {
		return OwnerIndexReport{}, fmt.Errorf("describe incidents table %s: %w", tableName, err)
	}
	if out.Table == nil {
		return OwnerIndexReport{}, fmt.Errorf("describe incidents table %s: empty description", tableName)
	}
	return evaluateOwnerIndexes(tableName, out.Table)
}

func evaluateOwnerIndexes(tableName string, desc *types.TableDescription) (OwnerIndexReport, error) {
	report := OwnerIndexReport{TableName: tableName}
	if desc == nil {
		return report, fmt.Errorf("incidents table %s is not ACTIVE", tableName)
	}
	report.TableStatus = string(desc.TableStatus)
	report.ItemCount = aws.ToInt64(desc.ItemCount)
	byName := make(map[string]types.GlobalSecondaryIndexDescription, len(desc.GlobalSecondaryIndexes))
	for _, gsi := range desc.GlobalSecondaryIndexes {
		name := aws.ToString(gsi.IndexName)
		byName[name] = gsi
		report.Indexes = append(report.Indexes, OwnerIndexCount{
			Name:      name,
			Status:    string(gsi.IndexStatus),
			ItemCount: aws.ToInt64(gsi.ItemCount),
		})
	}
	if desc.TableStatus != types.TableStatusActive {
		return report, fmt.Errorf("incidents table %s is %s, want ACTIVE", tableName, desc.TableStatus)
	}
	var problems []string
	for _, name := range []string{incidentOwnerIndex, incidentOpenOwnerIndex} {
		gsi, ok := byName[name]
		if !ok {
			problems = append(problems, name+"=ABSENT")
			continue
		}
		if gsi.IndexStatus != types.IndexStatusActive {
			status := string(gsi.IndexStatus)
			if status == "" {
				status = "UNKNOWN"
			}
			problems = append(problems, name+"="+status)
		}
	}
	if len(problems) > 0 {
		return report, fmt.Errorf("owner GSIs not ACTIVE on %s: %s", tableName, strings.Join(problems, ", "))
	}
	return report, nil
}
