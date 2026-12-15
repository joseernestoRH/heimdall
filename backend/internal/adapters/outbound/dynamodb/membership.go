package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

const (
	attrMembershipPK   = "pk"
	attrMembershipSK   = "sk"
	attrMembershipRole = "role"

	membershipSubjectPrefix = "SUB#"
	membershipOwnerPrefix   = "OWN#"

	// maxMembershipPages bounds a subject query so a hot partition cannot
	// grow an authorization read without limit. Exceeding it is an error
	// (fail closed) rather than a silently truncated grant list.
	maxMembershipPages = 20
)

// MembershipStore is the DynamoDB adapter for subject→owner role grants.
//
// Item key: pk = SUB#<subject>, sk = OWN#<ownerId>, attribute role.
// Production tables are provisioned outside the process. EnsureMembershipsTable
// is for DynamoDB Local and tests only.
type MembershipStore struct {
	client *awsdynamodb.Client
	table  string
}

var _ ports.MembershipStore = (*MembershipStore)(nil)

// NewMembershipStore binds the adapter to an existing table.
func NewMembershipStore(client *awsdynamodb.Client, tableName string) *MembershipStore {
	return &MembershipStore{client: client, table: tableName}
}

type membershipItem struct {
	PK   string `dynamodbav:"pk"`
	SK   string `dynamodbav:"sk"`
	Role string `dynamodbav:"role"`
}

func membershipPK(subject string) string {
	return membershipSubjectPrefix + subject
}

func membershipSK(ownerID string) string {
	return membershipOwnerPrefix + ownerID
}

func membershipFromItem(item membershipItem) (identity.Membership, error) {
	subject, ok := strings.CutPrefix(item.PK, membershipSubjectPrefix)
	if !ok || subject == "" {
		return identity.Membership{}, fmt.Errorf("membership pk %q", item.PK)
	}
	ownerID, ok := strings.CutPrefix(item.SK, membershipOwnerPrefix)
	if !ok || ownerID == "" {
		return identity.Membership{}, fmt.Errorf("membership sk %q", item.SK)
	}
	role, err := identity.ParseRole(item.Role)
	if err != nil {
		return identity.Membership{}, err
	}
	return identity.Membership{Subject: subject, OwnerID: ownerID, Role: role}, nil
}

func (s *MembershipStore) configured() error {
	if s == nil || s.client == nil || strings.TrimSpace(s.table) == "" {
		return fmt.Errorf("membership store is not configured")
	}
	return nil
}

// ListBySubject returns every owner grant for subject. Unknown subjects yield
// an empty slice and a nil error.
func (s *MembershipStore) ListBySubject(ctx context.Context, subject string) ([]identity.Membership, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.configured(); err != nil {
		return nil, err
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return nil, nil
	}

	var start map[string]types.AttributeValue
	out := make([]identity.Membership, 0)
	for page := 0; page < maxMembershipPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q, err := s.client.Query(ctx, &awsdynamodb.QueryInput{
			TableName:              aws.String(s.table),
			ConsistentRead:         aws.Bool(true),
			KeyConditionExpression: aws.String("#pk = :pk AND begins_with(#sk, :sk)"),
			ExpressionAttributeNames: map[string]string{
				"#pk": attrMembershipPK,
				"#sk": attrMembershipSK,
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": &types.AttributeValueMemberS{Value: membershipPK(subject)},
				":sk": &types.AttributeValueMemberS{Value: membershipOwnerPrefix},
			},
			ExclusiveStartKey: start,
		})
		if err != nil {
			return nil, fmt.Errorf("query memberships: %w", err)
		}
		for _, av := range q.Items {
			var item membershipItem
			if err := attributevalue.UnmarshalMap(av, &item); err != nil {
				return nil, fmt.Errorf("decode membership: %w", err)
			}
			mem, err := membershipFromItem(item)
			if err != nil {
				return nil, fmt.Errorf("decode membership: %w", err)
			}
			out = append(out, mem)
		}
		if len(q.LastEvaluatedKey) == 0 {
			return out, nil
		}
		start = q.LastEvaluatedKey
	}
	return nil, fmt.Errorf("membership list for subject exceeded %d pages", maxMembershipPages)
}

// Get returns one grant or ports.ErrNotFound.
func (s *MembershipStore) Get(ctx context.Context, subject, ownerID string) (identity.Membership, error) {
	if err := ctx.Err(); err != nil {
		return identity.Membership{}, err
	}
	if err := s.configured(); err != nil {
		return identity.Membership{}, err
	}
	subject = strings.TrimSpace(subject)
	ownerID = strings.TrimSpace(ownerID)
	if subject == "" || ownerID == "" {
		return identity.Membership{}, ports.ErrNotFound
	}
	out, err := s.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(s.table),
		Key: map[string]types.AttributeValue{
			attrMembershipPK: &types.AttributeValueMemberS{Value: membershipPK(subject)},
			attrMembershipSK: &types.AttributeValueMemberS{Value: membershipSK(ownerID)},
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return identity.Membership{}, fmt.Errorf("get membership: %w", err)
	}
	if len(out.Item) == 0 {
		return identity.Membership{}, ports.ErrNotFound
	}
	var item membershipItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return identity.Membership{}, fmt.Errorf("decode membership: %w", err)
	}
	mem, err := membershipFromItem(item)
	if err != nil {
		return identity.Membership{}, fmt.Errorf("decode membership: %w", err)
	}
	return mem, nil
}

// Put upserts one grant. The composition root calls this only to seed
// DynamoDB Local during demo startup. Hosted tasks do not write memberships.
func (s *MembershipStore) Put(ctx context.Context, subject, ownerID string, role identity.Role) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.configured(); err != nil {
		return err
	}
	subject = strings.TrimSpace(subject)
	ownerID = strings.TrimSpace(ownerID)
	if subject == "" || ownerID == "" {
		return fmt.Errorf("membership subject and owner are required")
	}
	if _, err := identity.ParseRole(string(role)); err != nil {
		return err
	}
	av, err := attributevalue.MarshalMap(membershipItem{
		PK:   membershipPK(subject),
		SK:   membershipSK(ownerID),
		Role: string(role),
	})
	if err != nil {
		return fmt.Errorf("marshal membership: %w", err)
	}
	_, err = s.client.PutItem(ctx, &awsdynamodb.PutItemInput{
		TableName: aws.String(s.table),
		Item:      av,
	})
	if err != nil {
		return fmt.Errorf("put membership: %w", err)
	}
	return nil
}

// EnsureMembershipsTable creates the memberships table when missing. It is
// intended for DynamoDB Local and automated tests only. Production tables must
// be provisioned externally (for example via Terraform) and must not be created
// by the application process at startup.
func EnsureMembershipsTable(ctx context.Context, client *awsdynamodb.Client, tableName string) error {
	if tableName == "" {
		return fmt.Errorf("table name must not be empty")
	}
	_, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{
		TableName: aws.String(tableName),
	})
	if err == nil {
		return waitTableActive(ctx, client, tableName)
	}
	var notFound *types.ResourceNotFoundException
	if !errors.As(err, &notFound) {
		return fmt.Errorf("describe memberships table: %w", err)
	}
	_, err = client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(tableName),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String(attrMembershipPK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String(attrMembershipSK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String(attrMembershipPK), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String(attrMembershipSK), KeyType: types.KeyTypeRange},
		},
		BillingMode: types.BillingModeProvisioned,
		ProvisionedThroughput: &types.ProvisionedThroughput{
			ReadCapacityUnits:  aws.Int64(5),
			WriteCapacityUnits: aws.Int64(5),
		},
	})
	if err != nil {
		var inUse *types.ResourceInUseException
		if !errors.As(err, &inUse) {
			return fmt.Errorf("create memberships table: %w", err)
		}
	}
	return waitTableActive(ctx, client, tableName)
}
