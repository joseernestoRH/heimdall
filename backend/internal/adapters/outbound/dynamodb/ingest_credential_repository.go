package dynamodb

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

// IngestCredentialRepository stores hashed owner ingest credentials.
type IngestCredentialRepository struct {
	client    *awsdynamodb.Client
	tableName string
}

var _ ports.IngestCredentialRepository = (*IngestCredentialRepository)(nil)

type ingestCredentialItem struct {
	OwnerID            string   `dynamodbav:"ownerId"`
	CredentialID       string   `dynamodbav:"credentialId"`
	Name               string   `dynamodbav:"name"`
	SecretHash         string   `dynamodbav:"secretHash"`
	PreviousSecretHash string   `dynamodbav:"previousSecretHash,omitempty"`
	PreviousUntil      string   `dynamodbav:"previousUntil,omitempty"`
	CreatedAt          string   `dynamodbav:"createdAt"`
	RotatedAt          string   `dynamodbav:"rotatedAt,omitempty"`
	RevokedAt          string   `dynamodbav:"revokedAt,omitempty"`
	Scopes             []string `dynamodbav:"scopes"`
}

// NewIngestCredentialRepository constructs a DynamoDB-backed credential store.
func NewIngestCredentialRepository(client *awsdynamodb.Client, tableName string) *IngestCredentialRepository {
	return &IngestCredentialRepository{client: client, tableName: strings.TrimSpace(tableName)}
}

// Put upserts a credential hash record.
func (r *IngestCredentialRepository) Put(ctx context.Context, cred ingestcred.Credential) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	row := ingestCredentialItem{
		OwnerID: cred.OwnerID, CredentialID: cred.ID, Name: cred.Name, SecretHash: cred.SecretHash,
		PreviousSecretHash: cred.PreviousSecretHash, Scopes: append([]string(nil), cred.Scopes...),
		CreatedAt: cred.CreatedAt.UTC().Format(timeLayout),
	}
	if !cred.PreviousUntil.IsZero() {
		row.PreviousUntil = cred.PreviousUntil.UTC().Format(timeLayout)
	}
	if !cred.RotatedAt.IsZero() {
		row.RotatedAt = cred.RotatedAt.UTC().Format(timeLayout)
	}
	if !cred.RevokedAt.IsZero() {
		row.RevokedAt = cred.RevokedAt.UTC().Format(timeLayout)
	}
	av, err := attributevalue.MarshalMap(row)
	if err != nil {
		return err
	}
	input := &awsdynamodb.PutItemInput{TableName: aws.String(r.tableName), Item: av}
	switch {
	case !cred.RevokedAt.IsZero():
		input.ConditionExpression = aws.String("attribute_exists(credentialId)")
	case cred.PreviousSecretHash != "" || !cred.RotatedAt.IsZero():
		input.ConditionExpression = aws.String("attribute_exists(credentialId) AND attribute_not_exists(revokedAt) AND secretHash = :previous")
		input.ExpressionAttributeValues = map[string]types.AttributeValue{
			":previous": &types.AttributeValueMemberS{Value: cred.PreviousSecretHash},
		}
	default:
		input.ConditionExpression = aws.String("attribute_not_exists(credentialId)")
	}
	_, err = r.client.PutItem(ctx, input)
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ports.ErrConflict
		}
		return err
	}
	return nil
}

// Get returns one owner credential.
func (r *IngestCredentialRepository) Get(ctx context.Context, ownerID, id string) (ingestcred.Credential, error) {
	if err := ctx.Err(); err != nil {
		return ingestcred.Credential{}, err
	}
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"ownerId":      &types.AttributeValueMemberS{Value: ownerID},
			"credentialId": &types.AttributeValueMemberS{Value: id},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return ingestcred.Credential{}, err
	}
	if len(out.Item) == 0 {
		return ingestcred.Credential{}, ports.ErrNotFound
	}
	return ingestCredentialFromAV(out.Item)
}

// FindByHash looks up a credential by current or overlapping previous hash.
func (r *IngestCredentialRepository) FindByHash(ctx context.Context, secretHash string) (ingestcred.Credential, error) {
	if err := ctx.Err(); err != nil {
		return ingestcred.Credential{}, err
	}
	located, err := r.queryHash(ctx, ingestCredHashIndex, "secretHash", secretHash)
	if err != nil {
		if !errors.Is(err, ports.ErrNotFound) {
			return ingestcred.Credential{}, err
		}
		located, err = r.queryHash(ctx, ingestCredPrevHashIndex, "previousSecretHash", secretHash)
		if err != nil {
			return ingestcred.Credential{}, err
		}
	}
	return r.Get(ctx, located.OwnerID, located.ID)
}

// List returns credentials for one owner.
func (r *IngestCredentialRepository) List(ctx context.Context, ownerID string) ([]ingestcred.Credential, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		KeyConditionExpression: aws.String("ownerId = :owner"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":owner": &types.AttributeValueMemberS{Value: ownerID},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	items := make([]ingestcred.Credential, 0, len(out.Items))
	for _, item := range out.Items {
		cred, err := ingestCredentialFromAV(item)
		if err != nil {
			return nil, err
		}
		items = append(items, cred)
	}
	return items, nil
}

func (r *IngestCredentialRepository) queryHash(ctx context.Context, index, attr, hash string) (ingestcred.Credential, error) {
	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		IndexName:              aws.String(index),
		KeyConditionExpression: aws.String(attr + " = :hash"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":hash": &types.AttributeValueMemberS{Value: hash},
		},
		Limit: aws.Int32(1),
	})
	if err != nil {
		return ingestcred.Credential{}, err
	}
	if len(out.Items) == 0 {
		return ingestcred.Credential{}, ports.ErrNotFound
	}
	return ingestCredentialFromAV(out.Items[0])
}

func ingestCredentialFromAV(av map[string]types.AttributeValue) (ingestcred.Credential, error) {
	var row ingestCredentialItem
	if err := attributevalue.UnmarshalMap(av, &row); err != nil {
		return ingestcred.Credential{}, err
	}
	cred := ingestcred.Credential{
		ID: row.CredentialID, OwnerID: row.OwnerID, Name: row.Name, SecretHash: row.SecretHash,
		PreviousSecretHash: row.PreviousSecretHash, Scopes: append([]string(nil), row.Scopes...),
	}
	var err error
	if cred.CreatedAt, err = parseTime(row.CreatedAt); err != nil {
		return ingestcred.Credential{}, err
	}
	if row.RotatedAt != "" {
		if cred.RotatedAt, err = parseTime(row.RotatedAt); err != nil {
			return ingestcred.Credential{}, err
		}
	}
	if row.RevokedAt != "" {
		if cred.RevokedAt, err = parseTime(row.RevokedAt); err != nil {
			return ingestcred.Credential{}, err
		}
	}
	if row.PreviousUntil != "" {
		if cred.PreviousUntil, err = parseTime(row.PreviousUntil); err != nil {
			return ingestcred.Credential{}, err
		}
	}
	return cred, nil
}

func parseTime(raw string) (time.Time, error) {
	return time.Parse(timeLayout, raw)
}
