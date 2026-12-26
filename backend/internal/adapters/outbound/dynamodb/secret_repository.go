package dynamodb

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/secret"
)

// SecretRepository stores sealed owner secrets. Plaintext never leaves Seal/Open.
type SecretRepository struct {
	client    *awsdynamodb.Client
	tableName string
}

var _ ports.SecretRepository = (*SecretRepository)(nil)

type secretItem struct {
	OwnerID    string `dynamodbav:"ownerId"`
	SecretID   string `dynamodbav:"secretId"`
	Name       string `dynamodbav:"name"`
	Ciphertext string `dynamodbav:"ciphertext"`
	CreatedAt  string `dynamodbav:"createdAt"`
	UpdatedAt  string `dynamodbav:"updatedAt"`
	Version    int    `dynamodbav:"version"`
}

// NewSecretRepository constructs a DynamoDB-backed secret store.
func NewSecretRepository(client *awsdynamodb.Client, tableName string) *SecretRepository {
	return &SecretRepository{client: client, tableName: strings.TrimSpace(tableName)}
}

func (r *SecretRepository) Put(ctx context.Context, item secret.Item) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	row := secretItem{
		OwnerID: item.OwnerID, SecretID: item.ID, Name: item.Name,
		Ciphertext: base64.StdEncoding.EncodeToString(item.Ciphertext),
		CreatedAt:  item.CreatedAt.UTC().Format(timeLayout),
		UpdatedAt:  item.UpdatedAt.UTC().Format(timeLayout),
		Version:    item.Version,
	}
	av, err := attributevalue.MarshalMap(row)
	if err != nil {
		return err
	}
	_, err = r.client.PutItem(ctx, &awsdynamodb.PutItemInput{TableName: aws.String(r.tableName), Item: av})
	return err
}

func (r *SecretRepository) Get(ctx context.Context, ownerID, id string) (secret.Item, error) {
	if err := ctx.Err(); err != nil {
		return secret.Item{}, err
	}
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"ownerId":  &types.AttributeValueMemberS{Value: ownerID},
			"secretId": &types.AttributeValueMemberS{Value: id},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return secret.Item{}, err
	}
	if len(out.Item) == 0 {
		return secret.Item{}, ports.ErrNotFound
	}
	return secretFromAV(out.Item)
}

func (r *SecretRepository) List(ctx context.Context, ownerID string, limit int) ([]secret.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		KeyConditionExpression: aws.String("ownerId = :o"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":o": &types.AttributeValueMemberS{Value: ownerID},
		},
		Limit: aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, err
	}
	items := make([]secret.Item, 0, len(out.Items))
	for _, raw := range out.Items {
		it, err := secretFromAV(raw)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, nil
}

func (r *SecretRepository) Delete(ctx context.Context, ownerID, id string, expectedVersion int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := r.client.DeleteItem(ctx, &awsdynamodb.DeleteItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"ownerId":  &types.AttributeValueMemberS{Value: ownerID},
			"secretId": &types.AttributeValueMemberS{Value: id},
		},
		ConditionExpression: aws.String("attribute_exists(secretId) AND version = :v"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":v": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", expectedVersion)},
		},
	})
	if err != nil {
		var ccf *types.ConditionalCheckFailedException
		if errors.As(err, &ccf) {
			return ports.ErrConflict
		}
		return err
	}
	return nil
}

func secretFromAV(av map[string]types.AttributeValue) (secret.Item, error) {
	var row secretItem
	if err := attributevalue.UnmarshalMap(av, &row); err != nil {
		return secret.Item{}, err
	}
	raw, err := base64.StdEncoding.DecodeString(row.Ciphertext)
	if err != nil {
		return secret.Item{}, err
	}
	created, err := time.Parse(timeLayout, row.CreatedAt)
	if err != nil {
		return secret.Item{}, err
	}
	updated, err := time.Parse(timeLayout, row.UpdatedAt)
	if err != nil {
		return secret.Item{}, err
	}
	return secret.New(secret.NewInput{
		ID: row.SecretID, OwnerID: row.OwnerID, Name: row.Name, Ciphertext: raw,
		CreatedAt: created, UpdatedAt: updated, Version: row.Version,
	})
}
