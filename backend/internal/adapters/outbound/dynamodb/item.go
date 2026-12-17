package dynamodb

import (
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

const (
	attrMonitorID       = "monitorId"
	attrOwnerID         = "ownerId"
	attrName            = "name"
	attrExecution       = "execution"
	attrAgentID         = "agentId"
	attrAlias           = "alias"
	attrURL             = "url"
	attrIntervalSeconds = "intervalSeconds"
	attrTimeoutSeconds  = "timeoutSeconds"
	attrEnabled         = "enabled"
	attrVersion         = "version"
	attrCreatedAt       = "createdAt"
	attrUpdatedAt       = "updatedAt"
	attrOwnerCreatedSK  = "ownerCreatedSk"
	attrNextCheckAt     = "nextCheckAt"
	attrDueBucket       = "dueBucket"
	attrDueSK           = "dueSk"

	ownerCreatedAtIndex = "ownerId-createdAt-index"
	dueNextCheckAtIndex = "due-nextCheckAt-index"
	dueBucketValue      = "due"
	timeLayout          = "2006-01-02T15:04:05.000000000Z"
)

type monitorItem struct {
	MonitorID       string  `dynamodbav:"monitorId"`
	OwnerID         string  `dynamodbav:"ownerId"`
	Name            string  `dynamodbav:"name"`
	Execution       string  `dynamodbav:"execution"`
	AgentID         string  `dynamodbav:"agentId,omitempty"`
	Alias           string  `dynamodbav:"alias,omitempty"`
	URL             string  `dynamodbav:"url,omitempty"`
	IntervalSeconds int64   `dynamodbav:"intervalSeconds"`
	TimeoutSeconds  int64   `dynamodbav:"timeoutSeconds"`
	Enabled         bool    `dynamodbav:"enabled"`
	Version         int     `dynamodbav:"version"`
	CreatedAt       string  `dynamodbav:"createdAt"`
	UpdatedAt       string  `dynamodbav:"updatedAt"`
	OwnerCreatedSK  string  `dynamodbav:"ownerCreatedSk"`
	NextCheckAt     *string `dynamodbav:"nextCheckAt,omitempty"`
	DueBucket       *string `dynamodbav:"dueBucket,omitempty"`
	DueSK           *string `dynamodbav:"dueSk,omitempty"`
}

func toItem(m monitor.Monitor) monitorItem {
	created := m.CreatedAt.UTC().Format(timeLayout)
	item := monitorItem{
		MonitorID:       m.ID,
		OwnerID:         m.OwnerID,
		Name:            m.Name,
		Execution:       m.ExecutionMode(),
		AgentID:         m.AgentID,
		Alias:           m.Alias,
		URL:             m.URL,
		IntervalSeconds: int64(m.Interval / time.Second),
		TimeoutSeconds:  int64(m.Timeout / time.Second),
		Enabled:         m.Enabled,
		Version:         m.Version,
		CreatedAt:       created,
		UpdatedAt:       m.UpdatedAt.UTC().Format(timeLayout),
		OwnerCreatedSK:  ownerCreatedSortKey(created, m.ID),
	}
	if m.Enabled && !m.NextCheckAt.IsZero() {
		next := m.NextCheckAt.UTC().Format(timeLayout)
		dueSK := dueSortKey(m.NextCheckAt, m.ID)
		bucket := dueBucketValue
		item.NextCheckAt = &next
		item.DueBucket = &bucket
		item.DueSK = &dueSK
	}
	return item
}

func fromItem(item monitorItem) (monitor.Monitor, error) {
	createdAt, err := time.Parse(timeLayout, item.CreatedAt)
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("parse createdAt: %w", err)
	}
	updatedAt, err := time.Parse(timeLayout, item.UpdatedAt)
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("parse updatedAt: %w", err)
	}
	var nextCheckAt time.Time
	if item.NextCheckAt != nil && *item.NextCheckAt != "" {
		nextCheckAt, err = time.Parse(timeLayout, *item.NextCheckAt)
		if err != nil {
			return monitor.Monitor{}, fmt.Errorf("parse nextCheckAt: %w", err)
		}
	}

	return monitor.NewMonitor(monitor.NewMonitorInput{
		ID:          item.MonitorID,
		OwnerID:     item.OwnerID,
		Name:        item.Name,
		Execution:   item.Execution,
		AgentID:     item.AgentID,
		Alias:       item.Alias,
		URL:         item.URL,
		Interval:    time.Duration(item.IntervalSeconds) * time.Second,
		Timeout:     time.Duration(item.TimeoutSeconds) * time.Second,
		Enabled:     item.Enabled,
		NextCheckAt: nextCheckAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
		Version:     item.Version,
	})
}

func ownerCreatedSortKey(createdAt, monitorID string) string {
	return createdAt + "#" + monitorID
}

func dueSortKey(nextCheckAt time.Time, monitorID string) string {
	return nextCheckAt.UTC().Format(timeLayout) + "#" + monitorID
}

func marshalItem(m monitor.Monitor) (map[string]types.AttributeValue, error) {
	return attributevalue.MarshalMap(toItem(m))
}

func unmarshalItem(av map[string]types.AttributeValue) (monitor.Monitor, error) {
	var item monitorItem
	if err := attributevalue.UnmarshalMap(av, &item); err != nil {
		return monitor.Monitor{}, err
	}
	return fromItem(item)
}

func versionAttr(v int) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.Itoa(v)}
}
