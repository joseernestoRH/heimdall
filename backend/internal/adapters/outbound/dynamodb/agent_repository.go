package dynamodb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

const (
	attrAgentPK            = "pk"
	attrAgentSK            = "sk"
	attrAgentName          = "name"
	attrAgentRevision      = "revision"
	attrAgentRevoked       = "revoked"
	attrAgentGrantHash     = "grantHash"
	attrAgentGrantUntil    = "grantUntil"
	attrAgentCurrent       = "currentFp"
	attrAgentPrevious      = "previousFp"
	attrAgentExpires       = "certExpires"
	attrAgentPreviousUntil = "previousUntil"
	attrAgentLastBeat      = "lastBeat"
	attrAgentCapacity      = "capacity"
	attrAgentOwnerID       = "ownerId"
	attrAgentGSI1PK        = "gsi1pk"
	attrAgentGSI1SK        = "gsi1sk"
	attrExpiresAt          = "expiresAt"

	agentMetaPrefix  = "META#"
	agentOwnerPrefix = "AGENT#"
	grantPKPrefix    = "GRANT#"
	grantSK          = "GRANT"
)

// AgentRepository persists agents and hashed enrollment grants.
type AgentRepository struct {
	client *awsdynamodb.Client
	table  string
}

var (
	_ ports.AgentRepository      = (*AgentRepository)(nil)
	_ ports.EnrollmentRepository = (*AgentRepository)(nil)
)

// NewAgentRepository binds the adapter to an existing agents table.
func NewAgentRepository(client *awsdynamodb.Client, tableName string) *AgentRepository {
	return &AgentRepository{client: client, table: tableName}
}

type agentItem struct {
	PK            string  `dynamodbav:"pk"`
	SK            string  `dynamodbav:"sk"`
	OwnerID       string  `dynamodbav:"ownerId"`
	AgentID       string  `dynamodbav:"agentId"`
	Name          string  `dynamodbav:"name"`
	Revision      int     `dynamodbav:"revision"`
	Revoked       bool    `dynamodbav:"revoked"`
	GrantHash     string  `dynamodbav:"grantHash,omitempty"`
	GrantUntil    *string `dynamodbav:"grantUntil,omitempty"`
	CurrentFp     string  `dynamodbav:"currentFp,omitempty"`
	PreviousFp    string  `dynamodbav:"previousFp,omitempty"`
	CertExpires   *string `dynamodbav:"certExpires,omitempty"`
	PreviousUntil *string `dynamodbav:"previousUntil,omitempty"`
	LastBeat      *string `dynamodbav:"lastBeat,omitempty"`
	Capacity      int     `dynamodbav:"capacity"`
	OpenCount     int     `dynamodbav:"openCount"`
	LeasedCount   int     `dynamodbav:"leasedCount"`
	GSI1PK        string  `dynamodbav:"gsi1pk,omitempty"`
	GSI1SK        string  `dynamodbav:"gsi1sk,omitempty"`
}

type grantItem struct {
	PK        string `dynamodbav:"pk"`
	SK        string `dynamodbav:"sk"`
	OwnerID   string `dynamodbav:"ownerId"`
	AgentID   string `dynamodbav:"agentId"`
	Hash      string `dynamodbav:"grantHash"`
	ExpiresAt int64  `dynamodbav:"expiresAt"`
}

func agentPK(ownerID string) string { return agentOwnerPrefix + ownerID }
func agentSK(agentID string) string { return agentMetaPrefix + agentID }
func grantPK(hash string) string    { return grantPKPrefix + hash }

func formatTimePtr(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.UTC().Format(timeLayout)
	return &s
}

func parseTimePtr(s *string) (time.Time, error) {
	if s == nil || *s == "" {
		return time.Time{}, nil
	}
	return time.Parse(timeLayout, *s)
}

func toAgentItem(a agent.State) agentItem {
	return agentItem{
		PK:            agentPK(a.Owner),
		SK:            agentSK(a.ID),
		OwnerID:       a.Owner,
		AgentID:       a.ID,
		Name:          a.Name,
		Revision:      a.Revision,
		Revoked:       a.Revoked,
		GrantHash:     a.GrantHash,
		GrantUntil:    formatTimePtr(a.GrantUntil),
		CurrentFp:     a.Current,
		PreviousFp:    a.Previous,
		CertExpires:   formatTimePtr(a.Expires),
		PreviousUntil: formatTimePtr(a.PreviousUntil),
		LastBeat:      formatTimePtr(a.LastBeat),
		Capacity:      a.Capacity,
		GSI1PK:        agentPK(a.Owner),
		GSI1SK:        agentSK(a.ID),
	}
}

func fromAgentItem(item agentItem) (agent.State, error) {
	grantUntil, err := parseTimePtr(item.GrantUntil)
	if err != nil {
		return agent.State{}, err
	}
	expires, err := parseTimePtr(item.CertExpires)
	if err != nil {
		return agent.State{}, err
	}
	prevUntil, err := parseTimePtr(item.PreviousUntil)
	if err != nil {
		return agent.State{}, err
	}
	lastBeat, err := parseTimePtr(item.LastBeat)
	if err != nil {
		return agent.State{}, err
	}
	return agent.State{
		Key:           agent.Key{Owner: item.OwnerID, ID: item.AgentID},
		Name:          item.Name,
		Revision:      item.Revision,
		Revoked:       item.Revoked,
		GrantHash:     item.GrantHash,
		GrantUntil:    grantUntil,
		Current:       item.CurrentFp,
		Previous:      item.PreviousFp,
		Expires:       expires,
		PreviousUntil: prevUntil,
		LastBeat:      lastBeat,
		Capacity:      item.Capacity,
	}, nil
}

func (r *AgentRepository) configured() error {
	if r == nil || r.client == nil || strings.TrimSpace(r.table) == "" {
		return errors.New("agent repository is not configured")
	}
	return nil
}

// Create inserts a new agent metadata item.
func (r *AgentRepository) Create(ctx context.Context, a agent.State) error {
	if err := r.configured(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	item, err := attributevalue.MarshalMap(toAgentItem(a))
	if err != nil {
		return fmt.Errorf("marshal agent: %w", err)
	}
	_, err = r.client.PutItem(ctx, &awsdynamodb.PutItemInput{
		TableName:           aws.String(r.table),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(pk) AND attribute_not_exists(sk)"),
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ports.ErrConflict
		}
		return fmt.Errorf("create agent: %w", err)
	}
	return nil
}

// Get returns one agent by owner and ID.
func (r *AgentRepository) Get(ctx context.Context, key agent.Key) (agent.State, error) {
	if err := r.configured(); err != nil {
		return agent.State{}, err
	}
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.table),
		Key:            map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: agentPK(key.Owner)}, "sk": &types.AttributeValueMemberS{Value: agentSK(key.ID)}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return agent.State{}, fmt.Errorf("get agent: %w", err)
	}
	if out.Item == nil {
		return agent.State{}, ports.ErrNotFound
	}
	var item agentItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return agent.State{}, fmt.Errorf("unmarshal agent: %w", err)
	}
	return fromAgentItem(item)
}

// RecordPresence stores the latest heartbeat without bumping revision.
func (r *AgentRepository) RecordPresence(ctx context.Context, key agent.Key, capacity int, now time.Time) error {
	if err := r.configured(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	beat := now.UTC().Format(timeLayout)
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: agentPK(key.Owner)},
			"sk": &types.AttributeValueMemberS{Value: agentSK(key.ID)},
		},
		ConditionExpression: aws.String("attribute_exists(pk) AND (attribute_not_exists(#revoked) OR #revoked = :false)"),
		UpdateExpression:    aws.String("SET #lb = :lb, #cap = :cap"),
		ExpressionAttributeNames: map[string]string{
			"#lb": attrAgentLastBeat, "#cap": attrAgentCapacity, "#revoked": attrAgentRevoked,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":lb":    &types.AttributeValueMemberS{Value: beat},
			":cap":   &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", capacity)},
			":false": &types.AttributeValueMemberBOOL{Value: false},
		},
	})
	if err != nil {
		var condFail *types.ConditionalCheckFailedException
		if errors.As(err, &condFail) {
			return ports.ErrNotFound
		}
		return fmt.Errorf("record agent presence: %w", err)
	}
	return nil
}

// Update conditionally replaces agent metadata when revision matches.
func (r *AgentRepository) Update(ctx context.Context, a agent.State, expectedRevision int) error {
	if err := r.configured(); err != nil {
		return err
	}
	next := a
	next.Revision = expectedRevision + 1
	item := toAgentItem(next)
	names := map[string]string{
		"#name": attrAgentName, "#rev": attrAgentRevision, "#revoked": attrAgentRevoked,
		"#cap": attrAgentCapacity, "#cur": attrAgentCurrent, "#prev": attrAgentPrevious,
		"#gh": attrAgentGrantHash, "#owner": attrAgentOwnerID, "#aid": attrAgentID, // attrAgentID from item.go
	}
	values := map[string]types.AttributeValue{
		":name":     &types.AttributeValueMemberS{Value: item.Name},
		":rev":      &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", item.Revision)},
		":revoked":  &types.AttributeValueMemberBOOL{Value: item.Revoked},
		":cap":      &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", item.Capacity)},
		":cur":      &types.AttributeValueMemberS{Value: item.CurrentFp},
		":prev":     &types.AttributeValueMemberS{Value: item.PreviousFp},
		":gh":       &types.AttributeValueMemberS{Value: item.GrantHash},
		":expected": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", expectedRevision)},
		":owner":    &types.AttributeValueMemberS{Value: a.Owner},
		":aid":      &types.AttributeValueMemberS{Value: a.ID},
	}
	setParts := []string{
		"#name = :name", "#rev = :rev", "#revoked = :revoked", "#cap = :cap",
		"#cur = :cur", "#prev = :prev", "#gh = :gh",
	}
	var removeParts []string
	optional := []struct {
		name, placeholder string
		ptr               *string
	}{
		{attrAgentGrantUntil, "gu", item.GrantUntil},
		{attrAgentExpires, "ce", item.CertExpires},
		{attrAgentPreviousUntil, "pu", item.PreviousUntil},
	}
	for _, o := range optional {
		names["#"+o.placeholder] = o.name
		if o.ptr != nil {
			values[":"+o.placeholder] = &types.AttributeValueMemberS{Value: *o.ptr}
			setParts = append(setParts, "#"+o.placeholder+" = :"+o.placeholder)
		} else {
			removeParts = append(removeParts, "#"+o.placeholder)
		}
	}
	updateExpr := "SET " + strings.Join(setParts, ", ")
	if len(removeParts) > 0 {
		updateExpr += " REMOVE " + strings.Join(removeParts, ", ")
	}
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: agentPK(a.Owner)},
			"sk": &types.AttributeValueMemberS{Value: agentSK(a.ID)},
		},
		ConditionExpression:       aws.String("#rev = :expected AND #owner = :owner AND #aid = :aid"),
		UpdateExpression:          aws.String(updateExpr),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	if err != nil {
		var condFail *types.ConditionalCheckFailedException
		if errors.As(err, &condFail) {
			if _, getErr := r.Get(ctx, a.Key); errors.Is(getErr, ports.ErrNotFound) {
				return ports.ErrNotFound
			}
			return ports.ErrConflict
		}
		return fmt.Errorf("update agent: %w", err)
	}
	return nil
}

type agentListCursor struct {
	SK string `json:"sk"`
}

// ListByOwner returns one page of agents for an owner.
func (r *AgentRepository) ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (ports.AgentListPage, error) {
	if err := r.configured(); err != nil {
		return ports.AgentListPage{}, err
	}
	if limit <= 0 {
		limit = ports.DefaultAgentListLimit
	}
	if limit > ports.MaxAgentListLimit {
		limit = ports.MaxAgentListLimit
	}
	in := &awsdynamodb.QueryInput{
		TableName:              aws.String(r.table),
		KeyConditionExpression: aws.String("pk = :pk AND begins_with(sk, :meta)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":   &types.AttributeValueMemberS{Value: agentPK(ownerID)},
			":meta": &types.AttributeValueMemberS{Value: agentMetaPrefix},
		},
		Limit:            aws.Int32(int32(limit)),
		ScanIndexForward: aws.Bool(true),
	}
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return ports.AgentListPage{}, ports.ErrInvalidCursor
		}
		var c agentListCursor
		if err := json.Unmarshal(raw, &c); err != nil || c.SK == "" {
			return ports.AgentListPage{}, ports.ErrInvalidCursor
		}
		in.ExclusiveStartKey = map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: agentPK(ownerID)},
			"sk": &types.AttributeValueMemberS{Value: c.SK},
		}
	}
	out, err := r.client.Query(ctx, in)
	if err != nil {
		return ports.AgentListPage{}, fmt.Errorf("list agents: %w", err)
	}
	page := ports.AgentListPage{Items: make([]agent.State, 0, len(out.Items))}
	for _, raw := range out.Items {
		var item agentItem
		if err := attributevalue.UnmarshalMap(raw, &item); err != nil {
			return ports.AgentListPage{}, err
		}
		st, err := fromAgentItem(item)
		if err != nil {
			return ports.AgentListPage{}, err
		}
		page.Items = append(page.Items, st)
	}
	if len(out.LastEvaluatedKey) > 0 {
		skAV, ok := out.LastEvaluatedKey["sk"].(*types.AttributeValueMemberS)
		if !ok {
			return ports.AgentListPage{}, errors.New("list agents: missing sk in LastEvaluatedKey")
		}
		enc, err := json.Marshal(agentListCursor{SK: skAV.Value})
		if err != nil {
			return ports.AgentListPage{}, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(enc)
	}
	return page, nil
}

// CountByOwner counts META items for an owner (bounded pages).
func (r *AgentRepository) CountByOwner(ctx context.Context, ownerID string) (int, error) {
	n := 0
	cursor := ""
	for {
		page, err := r.ListByOwner(ctx, ownerID, ports.MaxAgentListLimit, cursor)
		if err != nil {
			return 0, err
		}
		n += len(page.Items)
		if page.NextCursor == "" {
			return n, nil
		}
		cursor = page.NextCursor
	}
}

// PutGrant stores a one-use hashed enrollment grant.
func (r *AgentRepository) PutGrant(ctx context.Context, g ports.EnrollmentGrant) error {
	if err := r.configured(); err != nil {
		return err
	}
	item, err := attributevalue.MarshalMap(grantItem{
		PK: grantPK(g.Hash), SK: grantSK,
		OwnerID: g.OwnerID, AgentID: g.AgentID, Hash: g.Hash,
		ExpiresAt: g.ExpiresAt.UTC().Unix(),
	})
	if err != nil {
		return err
	}
	_, err = r.client.PutItem(ctx, &awsdynamodb.PutItemInput{
		TableName:           aws.String(r.table),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ports.ErrConflict
		}
		return fmt.Errorf("put grant: %w", err)
	}
	return nil
}

// ConsumeGrant deletes and returns an unexpired grant.
func (r *AgentRepository) ConsumeGrant(ctx context.Context, hash string, now time.Time) (ports.EnrollmentGrant, error) {
	if err := r.configured(); err != nil {
		return ports.EnrollmentGrant{}, err
	}
	out, err := r.client.DeleteItem(ctx, &awsdynamodb.DeleteItemInput{
		TableName: aws.String(r.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: grantPK(hash)},
			"sk": &types.AttributeValueMemberS{Value: grantSK},
		},
		ConditionExpression: aws.String("attribute_exists(pk) AND expiresAt > :now"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":now": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", now.UTC().Unix())},
		},
		ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ports.EnrollmentGrant{}, ports.ErrNotFound
		}
		return ports.EnrollmentGrant{}, fmt.Errorf("consume grant: %w", err)
	}
	if out.Attributes == nil {
		return ports.EnrollmentGrant{}, ports.ErrNotFound
	}
	var item grantItem
	if err := attributevalue.UnmarshalMap(out.Attributes, &item); err != nil {
		return ports.EnrollmentGrant{}, err
	}
	return ports.EnrollmentGrant{
		OwnerID:   item.OwnerID,
		AgentID:   item.AgentID,
		Hash:      item.Hash,
		ExpiresAt: time.Unix(item.ExpiresAt, 0).UTC(),
	}, nil
}
