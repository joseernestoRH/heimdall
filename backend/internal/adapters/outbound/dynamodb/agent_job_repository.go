package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

const (
	jobPKPrefix          = "JOB#"
	jobSK                = "JOB"
	deadlineBucketActive = "active"
	statusPendingPrefix  = "pending#"
	statusLeasedPrefix   = "leased#"
	attrOpenCount        = "openCount"
	attrLeasedCount      = "leasedCount"
)

// AgentJobRepository stores remote jobs and commits results with check history.
type AgentJobRepository struct {
	client        *awsdynamodb.Client
	agentsTable   string
	monitorsTable string
	checksTable   string
	checks        *CheckRepository
}

var (
	_ ports.RemoteJobRepository   = (*AgentJobRepository)(nil)
	_ ports.RemoteResultCommitter = (*AgentJobRepository)(nil)
)

// NewAgentJobRepository wires multi-table job dispatch and commit.
func NewAgentJobRepository(client *awsdynamodb.Client, agentsTable, monitorsTable, checksTable string, checks *CheckRepository) *AgentJobRepository {
	return &AgentJobRepository{
		client: client, agentsTable: agentsTable, monitorsTable: monitorsTable,
		checksTable: checksTable, checks: checks,
	}
}

type jobItem struct {
	PK             string `dynamodbav:"pk"`
	SK             string `dynamodbav:"sk"`
	JobID          string `dynamodbav:"jobId"`
	OwnerID        string `dynamodbav:"ownerId"`
	AgentID        string `dynamodbav:"agentId"`
	MonitorID      string `dynamodbav:"monitorId"`
	Alias          string `dynamodbav:"alias"`
	Fence          string `dynamodbav:"fence,omitempty"`
	Status         string `dynamodbav:"status"`
	Version        int    `dynamodbav:"monitorVersion"`
	ScheduledAt    string `dynamodbav:"scheduledAt"`
	Deadline       string `dynamodbav:"deadline"`
	TimeoutSeconds int64  `dynamodbav:"timeoutSeconds"`
	AgentKey       string `dynamodbav:"agentKey"`
	StatusSK       string `dynamodbav:"statusSk"`
	DeadlineBucket string `dynamodbav:"deadlineBucket,omitempty"`
	DeadlineSK     string `dynamodbav:"deadlineSk,omitempty"`
	ExpiresAt      *int64 `dynamodbav:"expiresAt,omitempty"`
}

func jobPK(id string) string { return jobPKPrefix + id }

func agentKey(ownerID, agentID string) string {
	return ownerID + "#" + agentID
}

func statusSK(status ports.RemoteJobStatus, scheduledAt time.Time, jobID string) string {
	return string(status) + "#" + scheduledAt.UTC().Format(timeLayout) + "#" + jobID
}

func deadlineSK(deadline time.Time, jobID string) string {
	return deadline.UTC().Format(timeLayout) + "#" + jobID
}

func jobFromDispatch(in ports.DispatchPrivateInput, ownerID string) ports.RemoteJob {
	return ports.RemoteJob{
		Job: agent.Job{
			ID: in.JobID, AgentID: in.Monitor.AgentID, MonitorID: in.Monitor.ID, Alias: in.Monitor.Alias,
			Version: in.ExpectedVersion, ScheduledAt: in.ScheduledAt, Deadline: in.Deadline,
			Timeout: in.Monitor.Timeout,
		},
		OwnerID: ownerID,
		Status:  ports.RemoteJobPending,
	}
}

func fromJobItem(item jobItem) (ports.RemoteJob, error) {
	scheduled, err := time.Parse(timeLayout, item.ScheduledAt)
	if err != nil {
		return ports.RemoteJob{}, err
	}
	deadline, err := time.Parse(timeLayout, item.Deadline)
	if err != nil {
		return ports.RemoteJob{}, err
	}
	return ports.RemoteJob{
		Job: agent.Job{
			ID: item.JobID, AgentID: item.AgentID, MonitorID: item.MonitorID, Alias: item.Alias, Fence: item.Fence,
			Version: item.Version, ScheduledAt: scheduled, Deadline: deadline,
			Timeout: time.Duration(item.TimeoutSeconds) * time.Second,
		},
		OwnerID: item.OwnerID,
		Status:  ports.RemoteJobStatus(item.Status),
	}, nil
}

func (r *AgentJobRepository) configured() error {
	if r == nil || r.client == nil || r.agentsTable == "" || r.monitorsTable == "" {
		return errors.New("agent job repository is not configured")
	}
	return nil
}

func terminalTTL(now time.Time) int64 {
	return now.UTC().Add(agent.TerminalJobTTL).Unix()
}

// DispatchPrivate advances the monitor schedule and inserts a pending job.
func (r *AgentJobRepository) DispatchPrivate(ctx context.Context, in ports.DispatchPrivateInput) (ports.RemoteJob, error) {
	if err := r.configured(); err != nil {
		return ports.RemoteJob{}, err
	}
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	m := in.Monitor
	if m.ExecutionMode() != "private_agent" || m.AgentID == "" {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	job := jobFromDispatch(in, m.OwnerID)
	deadline := in.Deadline.UTC()
	item := jobItem{
		PK: jobPK(job.ID), SK: jobSK,
		JobID: job.ID, OwnerID: m.OwnerID, AgentID: m.AgentID,
		MonitorID: m.ID, Alias: m.Alias, Status: string(ports.RemoteJobPending),
		Version:        in.ExpectedVersion,
		ScheduledAt:    in.ScheduledAt.UTC().Format(timeLayout),
		Deadline:       deadline.Format(timeLayout),
		TimeoutSeconds: int64(m.Timeout / time.Second),
		AgentKey:       agentKey(m.OwnerID, m.AgentID),
		StatusSK:       statusSK(ports.RemoteJobPending, in.ScheduledAt, job.ID),
		DeadlineBucket: deadlineBucketActive,
		DeadlineSK:     deadlineSK(deadline, job.ID),
	}
	jobMap, err := attributevalue.MarshalMap(item)
	if err != nil {
		return ports.RemoteJob{}, err
	}
	expected := in.ScheduledAt.UTC().Format(timeLayout)
	next := in.NextDue.UTC().Format(timeLayout)
	dueSK := dueSortKey(in.NextDue, m.ID)
	_, err = r.client.TransactWriteItems(ctx, &awsdynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Update: &types.Update{
				TableName: aws.String(r.monitorsTable),
				Key:       map[string]types.AttributeValue{attrMonitorID: &types.AttributeValueMemberS{Value: m.ID}},
				ConditionExpression: aws.String(
					"attribute_exists(#id) AND #enabled = :true AND #nextCheckAt = :expected AND #version = :expectedVersion AND ownerId = :owner AND agentId = :agentId",
				),
				UpdateExpression: aws.String(
					"SET #nextCheckAt = :next, #dueBucket = :bucket, #dueSk = :dueSk, #updatedAt = :updatedAt",
				),
				ExpressionAttributeNames: map[string]string{
					"#id": attrMonitorID, "#enabled": attrEnabled, "#nextCheckAt": attrNextCheckAt,
					"#dueBucket": attrDueBucket, "#dueSk": attrDueSK, "#updatedAt": attrUpdatedAt, "#version": attrVersion,
				},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":true":            &types.AttributeValueMemberBOOL{Value: true},
					":expected":        &types.AttributeValueMemberS{Value: expected},
					":expectedVersion": versionAttr(in.ExpectedVersion),
					":owner":           &types.AttributeValueMemberS{Value: m.OwnerID},
					":agentId":         &types.AttributeValueMemberS{Value: m.AgentID},
					":next":            &types.AttributeValueMemberS{Value: next},
					":bucket":          &types.AttributeValueMemberS{Value: dueBucketValue},
					":dueSk":           &types.AttributeValueMemberS{Value: dueSK},
					":updatedAt":       &types.AttributeValueMemberS{Value: time.Now().UTC().Format(timeLayout)},
				},
			}},
			{Update: &types.Update{
				TableName: aws.String(r.agentsTable),
				Key: map[string]types.AttributeValue{
					attrAgentPK: &types.AttributeValueMemberS{Value: agentPK(m.OwnerID)},
					attrAgentSK: &types.AttributeValueMemberS{Value: agentSK(m.AgentID)},
				},
				ConditionExpression: aws.String(
					"attribute_exists(pk) AND (attribute_not_exists(revoked) OR revoked = :false) AND (attribute_not_exists(#open) OR #open < :max)",
				),
				UpdateExpression: aws.String("ADD #open :one"),
				ExpressionAttributeNames: map[string]string{
					"#open": attrOpenCount,
				},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":false": &types.AttributeValueMemberBOOL{Value: false},
					":max":   &types.AttributeValueMemberN{Value: strconv.Itoa(agent.MaxJobs)},
					":one":   &types.AttributeValueMemberN{Value: "1"},
				},
			}},
			{Put: &types.Put{
				TableName:           aws.String(r.agentsTable),
				Item:                jobMap,
				ConditionExpression: aws.String("attribute_not_exists(pk)"),
			}},
		},
	})
	if err != nil {
		var tx *types.TransactionCanceledException
		if errors.As(err, &tx) {
			return ports.RemoteJob{}, ports.ErrConflict
		}
		return ports.RemoteJob{}, fmt.Errorf("dispatch private: %w", err)
	}
	job.OwnerID = m.OwnerID
	return job, nil
}

// LeaseJob marks a pending job leased with a fencing token under agent authz.
func (r *AgentJobRepository) LeaseJob(ctx context.Context, key agent.Key, jobID, fence string, now time.Time) (ports.RemoteJob, error) {
	if err := r.configured(); err != nil {
		return ports.RemoteJob{}, err
	}
	if fence == "" {
		return ports.RemoteJob{}, agent.ErrInvalid
	}
	raw, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(r.agentsTable),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: jobPK(jobID)},
			"sk": &types.AttributeValueMemberS{Value: jobSK},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return ports.RemoteJob{}, err
	}
	if raw.Item == nil {
		return ports.RemoteJob{}, ports.ErrNotFound
	}
	var item jobItem
	if err := attributevalue.UnmarshalMap(raw.Item, &item); err != nil {
		return ports.RemoteJob{}, err
	}
	if item.OwnerID != key.Owner || item.AgentID != key.ID {
		return ports.RemoteJob{}, agent.ErrDenied
	}
	if item.Status != string(ports.RemoteJobPending) {
		return ports.RemoteJob{}, ports.ErrConflict
	}
	deadline, _ := time.Parse(timeLayout, item.Deadline)
	if !now.Before(deadline) {
		return ports.RemoteJob{}, agent.ErrDenied
	}
	scheduled, err := time.Parse(timeLayout, item.ScheduledAt)
	if err != nil {
		return ports.RemoteJob{}, err
	}
	statusSKVal := statusSK(ports.RemoteJobLeased, scheduled, jobID)
	nowStr := now.UTC().Format(timeLayout)
	_, err = r.client.TransactWriteItems(ctx, &awsdynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Update: &types.Update{
				TableName: aws.String(r.agentsTable),
				Key: map[string]types.AttributeValue{
					attrAgentPK: &types.AttributeValueMemberS{Value: agentPK(key.Owner)},
					attrAgentSK: &types.AttributeValueMemberS{Value: agentSK(key.ID)},
				},
				ConditionExpression: aws.String(
					"attribute_exists(pk) AND (attribute_not_exists(revoked) OR revoked = :false) AND certExpires > :now AND (attribute_not_exists(#leased) OR #leased < capacity)",
				),
				UpdateExpression:         aws.String("ADD #leased :one"),
				ExpressionAttributeNames: map[string]string{"#leased": attrLeasedCount},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":false": &types.AttributeValueMemberBOOL{Value: false},
					":now":   &types.AttributeValueMemberS{Value: nowStr},
					":one":   &types.AttributeValueMemberN{Value: "1"},
				},
			}},
			{Update: &types.Update{
				TableName: aws.String(r.agentsTable),
				Key: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: jobPK(jobID)},
					"sk": &types.AttributeValueMemberS{Value: jobSK},
				},
				ConditionExpression: aws.String(
					"#status = :pending AND attribute_not_exists(fence) AND ownerId = :owner AND agentId = :agentId",
				),
				UpdateExpression: aws.String(
					"SET #status = :leased, fence = :fence, statusSk = :ssk, deadlineBucket = :db, deadlineSk = :dsk",
				),
				ExpressionAttributeNames: map[string]string{"#status": "status"},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":pending": &types.AttributeValueMemberS{Value: string(ports.RemoteJobPending)},
					":leased":  &types.AttributeValueMemberS{Value: string(ports.RemoteJobLeased)},
					":fence":   &types.AttributeValueMemberS{Value: fence},
					":ssk":     &types.AttributeValueMemberS{Value: statusSKVal},
					":db":      &types.AttributeValueMemberS{Value: deadlineBucketActive},
					":dsk":     &types.AttributeValueMemberS{Value: deadlineSK(deadline, jobID)},
					":owner":   &types.AttributeValueMemberS{Value: key.Owner},
					":agentId": &types.AttributeValueMemberS{Value: key.ID},
				},
			}},
		},
	})
	if err != nil {
		var tx *types.TransactionCanceledException
		if errors.As(err, &tx) {
			return ports.RemoteJob{}, ports.ErrConflict
		}
		return ports.RemoteJob{}, fmt.Errorf("lease job: %w", err)
	}
	job, err := fromJobItem(item)
	if err != nil {
		return ports.RemoteJob{}, err
	}
	job.Fence = fence
	job.Status = ports.RemoteJobLeased
	return job, nil
}

// GetJob returns a remote job by ID.
func (r *AgentJobRepository) GetJob(ctx context.Context, jobID string) (ports.RemoteJob, error) {
	if err := r.configured(); err != nil {
		return ports.RemoteJob{}, err
	}
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(r.agentsTable),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: jobPK(jobID)},
			"sk": &types.AttributeValueMemberS{Value: jobSK},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return ports.RemoteJob{}, err
	}
	if out.Item == nil {
		return ports.RemoteJob{}, ports.ErrNotFound
	}
	var item jobItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return ports.RemoteJob{}, err
	}
	return fromJobItem(item)
}

// ListDeliverable returns pending jobs for an agent that are still before deadline.
func (r *AgentJobRepository) ListDeliverable(ctx context.Context, key agent.Key, limit int) ([]ports.RemoteJob, error) {
	if err := r.configured(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = agent.MaxJobs
	}
	if limit > agent.MaxJobs {
		limit = agent.MaxJobs
	}
	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.agentsTable),
		IndexName:              aws.String(agentJobIndex),
		KeyConditionExpression: aws.String("agentKey = :ak AND begins_with(statusSk, :pending)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":ak":      &types.AttributeValueMemberS{Value: agentKey(key.Owner, key.ID)},
			":pending": &types.AttributeValueMemberS{Value: statusPendingPrefix},
		},
		Limit:            aws.Int32(int32(limit)),
		ScanIndexForward: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("list deliverable: %w", err)
	}
	now := time.Now().UTC()
	jobs := make([]ports.RemoteJob, 0, len(out.Items))
	for _, raw := range out.Items {
		var item jobItem
		if err := attributevalue.UnmarshalMap(raw, &item); err != nil {
			return nil, err
		}
		j, err := fromJobItem(item)
		if err != nil {
			return nil, err
		}
		if !now.Before(j.Deadline) {
			continue // overdue pending are expired by the sweeper; do not re-deliver
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// ListExpired returns pending and leased jobs whose deadline has passed.
func (r *AgentJobRepository) ListExpired(ctx context.Context, asOf time.Time, limit int) ([]ports.RemoteJob, error) {
	if err := r.configured(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	upper := asOf.UTC().Format(timeLayout) + "#~"
	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.agentsTable),
		IndexName:              aws.String(jobDeadlineIndex),
		KeyConditionExpression: aws.String("deadlineBucket = :b AND deadlineSk <= :upper"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":b":     &types.AttributeValueMemberS{Value: deadlineBucketActive},
			":upper": &types.AttributeValueMemberS{Value: upper},
		},
		Limit: aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, fmt.Errorf("list expired: %w", err)
	}
	jobs := make([]ports.RemoteJob, 0, len(out.Items))
	for _, raw := range out.Items {
		var item jobItem
		if err := attributevalue.UnmarshalMap(raw, &item); err != nil {
			return nil, err
		}
		if item.Status != string(ports.RemoteJobPending) && item.Status != string(ports.RemoteJobLeased) {
			continue
		}
		j, err := fromJobItem(item)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// CountPending counts pending jobs for an agent (bounded).
func (r *AgentJobRepository) CountPending(ctx context.Context, key agent.Key) (int, error) {
	jobs, err := r.ListDeliverable(ctx, key, agent.MaxJobs)
	if err != nil {
		return 0, err
	}
	return len(jobs), nil
}

// CountOutstanding counts pending+leased jobs via the durable openCount when possible.
func (r *AgentJobRepository) CountOutstanding(ctx context.Context, key agent.Key) (int, error) {
	if err := r.configured(); err != nil {
		return 0, err
	}
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(r.agentsTable),
		Key: map[string]types.AttributeValue{
			attrAgentPK: &types.AttributeValueMemberS{Value: agentPK(key.Owner)},
			attrAgentSK: &types.AttributeValueMemberS{Value: agentSK(key.ID)},
		},
		ConsistentRead:       aws.Bool(true),
		ProjectionExpression: aws.String("openCount"),
	})
	if err != nil {
		return 0, err
	}
	if out.Item == nil {
		return 0, ports.ErrNotFound
	}
	if raw, ok := out.Item[attrOpenCount]; ok {
		if n, ok := raw.(*types.AttributeValueMemberN); ok {
			v, err := strconv.Atoi(n.Value)
			if err != nil {
				return 0, err
			}
			return v, nil
		}
	}
	return 0, nil
}

// Commit atomically persists the check and completes the leased job.
func (r *AgentJobRepository) Commit(ctx context.Context, in ports.CommitRemoteResultInput) error {
	if err := r.configured(); err != nil {
		return err
	}
	if r.checksTable == "" {
		return errors.New("checks table required for commit")
	}
	existing, err := r.GetJob(ctx, in.Job.ID)
	if err != nil {
		return err
	}
	if existing.Status == ports.RemoteJobCompleted && existing.Fence == in.Report.Fence {
		return nil
	}
	if existing.Status != ports.RemoteJobLeased || existing.Fence != in.Report.Fence {
		return agent.ErrDenied
	}
	if existing.OwnerID != in.Job.OwnerID || existing.AgentID != in.Job.AgentID {
		return agent.ErrDenied
	}
	if err := r.transactComplete(ctx, in, true); err != nil {
		var tx *types.TransactionCanceledException
		if errors.As(err, &tx) {
			again, getErr := r.GetJob(ctx, in.Job.ID)
			if getErr == nil && again.Status == ports.RemoteJobCompleted && again.Fence == in.Report.Fence {
				return nil
			}
			// Interrupted prior attempt: check may exist while job still leased.
			if getErr == nil && again.Status == ports.RemoteJobLeased && again.Fence == in.Report.Fence {
				if err := r.transactComplete(ctx, in, false); err == nil {
					return nil
				}
			}
			return ports.ErrConflict
		}
		return err
	}
	return nil
}

func (r *AgentJobRepository) transactComplete(ctx context.Context, in ports.CommitRemoteResultInput, withCheck bool) error {
	ttl := terminalTTL(in.Now)
	statusSKVal := string(ports.RemoteJobCompleted) + "#" + in.Job.ScheduledAt.UTC().Format(timeLayout) + "#" + in.Job.ID
	items := make([]types.TransactWriteItem, 0, 3)
	if withCheck {
		checkAV, err := attributevalue.MarshalMap(toCheckItem(in.Record))
		if err != nil {
			return err
		}
		items = append(items, types.TransactWriteItem{Put: &types.Put{
			TableName:           aws.String(r.checksTable),
			Item:                checkAV,
			ConditionExpression: aws.String("attribute_not_exists(#sk)"),
			ExpressionAttributeNames: map[string]string{
				"#sk": attrCheckSK,
			},
		}})
	}
	items = append(items,
		types.TransactWriteItem{Update: &types.Update{
			TableName: aws.String(r.agentsTable),
			Key: map[string]types.AttributeValue{
				"pk": &types.AttributeValueMemberS{Value: jobPK(in.Job.ID)},
				"sk": &types.AttributeValueMemberS{Value: jobSK},
			},
			ConditionExpression: aws.String(
				"#status = :leased AND fence = :fence AND ownerId = :owner AND agentId = :agentId",
			),
			UpdateExpression: aws.String(
				"SET #status = :completed, statusSk = :ssk, expiresAt = :ttl REMOVE deadlineBucket, deadlineSk",
			),
			ExpressionAttributeNames: map[string]string{"#status": "status"},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":leased":    &types.AttributeValueMemberS{Value: string(ports.RemoteJobLeased)},
				":completed": &types.AttributeValueMemberS{Value: string(ports.RemoteJobCompleted)},
				":fence":     &types.AttributeValueMemberS{Value: in.Report.Fence},
				":ssk":       &types.AttributeValueMemberS{Value: statusSKVal},
				":ttl":       &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", ttl)},
				":owner":     &types.AttributeValueMemberS{Value: in.Job.OwnerID},
				":agentId":   &types.AttributeValueMemberS{Value: in.Job.AgentID},
			},
		}},
		types.TransactWriteItem{Update: &types.Update{
			TableName: aws.String(r.agentsTable),
			Key: map[string]types.AttributeValue{
				attrAgentPK: &types.AttributeValueMemberS{Value: agentPK(in.Job.OwnerID)},
				attrAgentSK: &types.AttributeValueMemberS{Value: agentSK(in.Job.AgentID)},
			},
			ConditionExpression: aws.String("attribute_exists(pk)"),
			UpdateExpression:    aws.String("ADD #open :neg, #leased :neg"),
			ExpressionAttributeNames: map[string]string{
				"#open": attrOpenCount, "#leased": attrLeasedCount,
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":neg": &types.AttributeValueMemberN{Value: "-1"},
			},
		}},
	)
	_, err := r.client.TransactWriteItems(ctx, &awsdynamodb.TransactWriteItemsInput{TransactItems: items})
	return err
}

// Expire atomically records OutcomeUnknown and marks pending/leased jobs expired.
func (r *AgentJobRepository) Expire(ctx context.Context, in ports.ExpireRemoteJobInput) error {
	if err := r.configured(); err != nil {
		return err
	}
	if r.checksTable == "" {
		return errors.New("checks table required for expire")
	}
	existing, err := r.GetJob(ctx, in.Job.ID)
	if err != nil {
		return err
	}
	if existing.Status == ports.RemoteJobExpired {
		return nil
	}
	if existing.Status != ports.RemoteJobPending && existing.Status != ports.RemoteJobLeased {
		return ports.ErrConflict
	}
	if in.Now.Before(existing.Deadline) {
		return ports.ErrConflict
	}
	wasLeased := existing.Status == ports.RemoteJobLeased
	ttl := terminalTTL(in.Now)
	checkAV, err := attributevalue.MarshalMap(toCheckItem(in.Record))
	if err != nil {
		return err
	}
	ssk := string(ports.RemoteJobExpired) + "#" + existing.ID
	agentNames := map[string]string{"#open": attrOpenCount}
	agentUpdate := "ADD #open :neg"
	if wasLeased {
		agentNames["#leased"] = attrLeasedCount
		agentUpdate = "ADD #open :neg, #leased :neg"
	}
	_, err = r.client.TransactWriteItems(ctx, &awsdynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{
				TableName:           aws.String(r.checksTable),
				Item:                checkAV,
				ConditionExpression: aws.String("attribute_not_exists(#sk)"),
				ExpressionAttributeNames: map[string]string{
					"#sk": attrCheckSK,
				},
			}},
			{Update: &types.Update{
				TableName: aws.String(r.agentsTable),
				Key: map[string]types.AttributeValue{
					"pk": &types.AttributeValueMemberS{Value: jobPK(existing.ID)},
					"sk": &types.AttributeValueMemberS{Value: jobSK},
				},
				ConditionExpression: aws.String(
					"(#status = :pending OR #status = :leased) AND ownerId = :owner AND agentId = :agentId",
				),
				UpdateExpression: aws.String(
					"SET #status = :expired, statusSk = :ssk, expiresAt = :ttl REMOVE deadlineBucket, deadlineSk, fence",
				),
				ExpressionAttributeNames: map[string]string{"#status": "status"},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":pending": &types.AttributeValueMemberS{Value: string(ports.RemoteJobPending)},
					":leased":  &types.AttributeValueMemberS{Value: string(ports.RemoteJobLeased)},
					":expired": &types.AttributeValueMemberS{Value: string(ports.RemoteJobExpired)},
					":ssk":     &types.AttributeValueMemberS{Value: ssk},
					":ttl":     &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", ttl)},
					":owner":   &types.AttributeValueMemberS{Value: existing.OwnerID},
					":agentId": &types.AttributeValueMemberS{Value: existing.AgentID},
				},
			}},
			{Update: &types.Update{
				TableName: aws.String(r.agentsTable),
				Key: map[string]types.AttributeValue{
					attrAgentPK: &types.AttributeValueMemberS{Value: agentPK(existing.OwnerID)},
					attrAgentSK: &types.AttributeValueMemberS{Value: agentSK(existing.AgentID)},
				},
				ConditionExpression:      aws.String("attribute_exists(pk)"),
				UpdateExpression:         aws.String(agentUpdate),
				ExpressionAttributeNames: agentNames,
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":neg": &types.AttributeValueMemberN{Value: "-1"},
				},
			}},
		},
	})
	if err != nil {
		var tx *types.TransactionCanceledException
		if errors.As(err, &tx) {
			again, getErr := r.GetJob(ctx, in.Job.ID)
			if getErr == nil && again.Status == ports.RemoteJobExpired {
				return nil
			}
			if getErr == nil && again.Status == ports.RemoteJobCompleted {
				return ports.ErrConflict
			}
			return ports.ErrConflict
		}
		return err
	}
	return nil
}
