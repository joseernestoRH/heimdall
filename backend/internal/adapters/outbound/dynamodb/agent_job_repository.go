package dynamodb

import (
	"context"
	"errors"
	"fmt"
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
	deadlineBucketLeased = "leased"
	statusPendingPrefix  = "pending#"
	statusLeasedPrefix   = "leased#"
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

func jobFromDispatch(in ports.DispatchPrivateInput, ownerID string) ports.RemoteJob {
	return ports.RemoteJob{
		Job: agent.Job{
			ID: in.JobID, MonitorID: in.Monitor.ID, Alias: in.Monitor.Alias,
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
			ID: item.JobID, MonitorID: item.MonitorID, Alias: item.Alias, Fence: item.Fence,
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
	item := jobItem{
		PK: jobPK(job.ID), SK: jobSK,
		JobID: job.ID, OwnerID: m.OwnerID, AgentID: m.AgentID,
		MonitorID: m.ID, Alias: m.Alias, Status: string(ports.RemoteJobPending),
		Version:        in.ExpectedVersion,
		ScheduledAt:    in.ScheduledAt.UTC().Format(timeLayout),
		Deadline:       in.Deadline.UTC().Format(timeLayout),
		TimeoutSeconds: int64(m.Timeout / time.Second),
		AgentKey:       agentKey(m.OwnerID, m.AgentID),
		StatusSK:       statusSK(ports.RemoteJobPending, in.ScheduledAt, job.ID),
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

// LeaseJob marks a pending job leased with a fencing token.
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
	deadlineSK := deadline.UTC().Format(timeLayout) + "#" + jobID
	_, err = r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.agentsTable),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: jobPK(jobID)},
			"sk": &types.AttributeValueMemberS{Value: jobSK},
		},
		ConditionExpression: aws.String("#status = :pending AND attribute_not_exists(fence)"),
		UpdateExpression: aws.String(
			"SET #status = :leased, fence = :fence, statusSk = :ssk, deadlineBucket = :db, deadlineSk = :dsk",
		),
		ExpressionAttributeNames: map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pending": &types.AttributeValueMemberS{Value: string(ports.RemoteJobPending)},
			":leased":  &types.AttributeValueMemberS{Value: string(ports.RemoteJobLeased)},
			":fence":   &types.AttributeValueMemberS{Value: fence},
			":ssk":     &types.AttributeValueMemberS{Value: statusSKVal},
			":db":      &types.AttributeValueMemberS{Value: deadlineBucketLeased},
			":dsk":     &types.AttributeValueMemberS{Value: deadlineSK},
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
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

// ListDeliverable returns pending jobs for an agent.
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
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// ListExpired returns leased jobs whose deadline has passed.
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
			":b":     &types.AttributeValueMemberS{Value: deadlineBucketLeased},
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
		j, err := fromJobItem(item)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// MarkExpired transitions a leased job to expired.
func (r *AgentJobRepository) MarkExpired(ctx context.Context, jobID string, now time.Time) error {
	ttl := now.UTC().Add(7 * 24 * time.Hour).Unix()
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.agentsTable),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: jobPK(jobID)},
			"sk": &types.AttributeValueMemberS{Value: jobSK},
		},
		ConditionExpression: aws.String("#status = :leased"),
		UpdateExpression: aws.String(
			"SET #status = :expired, statusSk = :ssk, expiresAt = :ttl REMOVE deadlineBucket, deadlineSk",
		),
		ExpressionAttributeNames: map[string]string{"#status": "status"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":leased":  &types.AttributeValueMemberS{Value: string(ports.RemoteJobLeased)},
			":expired": &types.AttributeValueMemberS{Value: string(ports.RemoteJobExpired)},
			":ssk":     &types.AttributeValueMemberS{Value: string(ports.RemoteJobExpired) + "#" + jobID},
			":ttl":     &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", ttl)},
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ports.ErrConflict
		}
		return err
	}
	return nil
}

// CountPending counts pending jobs for an agent (bounded).
func (r *AgentJobRepository) CountPending(ctx context.Context, key agent.Key) (int, error) {
	jobs, err := r.ListDeliverable(ctx, key, agent.MaxJobs)
	if err != nil {
		return 0, err
	}
	return len(jobs), nil
}

// Commit persists a terminal job and check record together.
func (r *AgentJobRepository) Commit(ctx context.Context, in ports.CommitRemoteResultInput) error {
	if err := r.configured(); err != nil {
		return err
	}
	if r.checks == nil {
		return errors.New("check repository required for commit")
	}
	existing, err := r.GetJob(ctx, in.Job.ID)
	if err != nil {
		return err
	}
	if existing.Status == ports.RemoteJobCompleted && existing.Fence == in.Report.Fence {
		return nil // idempotent ACK recovery
	}
	if existing.Status != ports.RemoteJobLeased || existing.Fence != in.Report.Fence {
		return agent.ErrDenied
	}
	ttl := in.Now.UTC().Add(7 * 24 * time.Hour).Unix()
	statusSKVal := string(ports.RemoteJobCompleted) + "#" + in.Job.ScheduledAt.UTC().Format(timeLayout) + "#" + in.Job.ID

	// Persist check first (idempotent by ID), then mark job completed.
	if err := r.checks.Put(ctx, in.Record); err != nil {
		return err
	}
	_, err = r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.agentsTable),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: jobPK(in.Job.ID)},
			"sk": &types.AttributeValueMemberS{Value: jobSK},
		},
		ConditionExpression: aws.String("#status = :leased AND fence = :fence"),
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
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			// Another writer finished; if same fence completed, treat as success.
			again, getErr := r.GetJob(ctx, in.Job.ID)
			if getErr == nil && again.Status == ports.RemoteJobCompleted && again.Fence == in.Report.Fence {
				return nil
			}
			return ports.ErrConflict
		}
		return err
	}
	return nil
}
