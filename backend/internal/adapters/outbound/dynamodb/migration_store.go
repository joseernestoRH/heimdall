package dynamodb

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	// MigrationPartitionValue is the incidents-table hash key for migration
	// checkpoint and marker items. Owner backfill skips this partition.
	MigrationPartitionValue = "MIGRATION#incident-owners"
	// MigrationCheckpointSK is the range key of the durable cursor item.
	MigrationCheckpointSK = "CHECKPOINT"
	// MigrationMarkerSK is the range key of the completion marker.
	MigrationMarkerSK = "MARKER"

	// IncidentMigrationVersion changes when the hosted verification contract changes.
	IncidentMigrationVersion = "incident-owners/v1"
	migrationStatusCompleted = "completed"
	migrationStatusRunning   = "running"
	migrationStatusVerified  = "verified"
)

// MigrationRecord is the checkpoint or marker payload stored in DynamoDB.
type MigrationRecord struct {
	Dataset        string
	Version        string
	attempt        string
	owners         int
	open           int
	Cursor         string
	Examined       int
	Updated        int
	Unattributable int
	Conflicts      int
	Completed      bool
	DryRun         bool
	UpdatedAt      time.Time
}

type migrationItem struct {
	MonitorID      string `dynamodbav:"monitorId"`
	IncidentSK     string `dynamodbav:"incidentSk"`
	Kind           string `dynamodbav:"kind"`
	Dataset        string `dynamodbav:"dataset,omitempty"`
	Version        string `dynamodbav:"migrationVersion,omitempty"`
	Attempt        string `dynamodbav:"attempt,omitempty"`
	Owners         int    `dynamodbav:"verifiedOwners"`
	Open           int    `dynamodbav:"verifiedOpen"`
	Cursor         string `dynamodbav:"cursor,omitempty"`
	Examined       int    `dynamodbav:"examined"`
	Updated        int    `dynamodbav:"updated"`
	Unattributable int    `dynamodbav:"unattributable"`
	Conflicts      int    `dynamodbav:"conflicts"`
	Completed      bool   `dynamodbav:"completed"`
	DryRun         bool   `dynamodbav:"dryRun"`
	Status         string `dynamodbav:"status,omitempty"`
	UpdatedAt      string `dynamodbav:"updatedAt"`
}

// MigrationStore reads and writes the checkpoint and marker items in one table.
// The table must use monitorId (hash) and incidentSk (range), the same key
// schema as the incidents table. The incidents table itself is a valid target.
type MigrationStore struct {
	client *awsdynamodb.Client
	table  string
}

// NewMigrationStore binds a checkpoint/marker table.
func NewMigrationStore(client *awsdynamodb.Client, table string) (*MigrationStore, error) {
	if client == nil {
		return nil, fmt.Errorf("dynamodb client is nil")
	}
	table = strings.TrimSpace(table)
	if table == "" {
		return nil, fmt.Errorf("migration table name is empty")
	}
	return &MigrationStore{client: client, table: table}, nil
}

// LoadCheckpoint reads the checkpoint item. Missing items return found=false.
func (s *MigrationStore) LoadCheckpoint(ctx context.Context) (MigrationRecord, bool, error) {
	item, found, err := s.get(ctx, MigrationCheckpointSK)
	if err != nil || !found {
		return MigrationRecord{}, false, err
	}
	if item.Kind != "checkpoint" || item.Status != "" || item.MonitorID != MigrationPartitionValue || item.IncidentSK != MigrationCheckpointSK {
		return MigrationRecord{}, false, errors.New("invalid incident migration checkpoint")
	}
	return item.record(), true, nil
}

// SaveCheckpoint overwrites the checkpoint item.
func (s *MigrationStore) SaveCheckpoint(ctx context.Context, rec MigrationRecord) error {
	return s.put(ctx, MigrationCheckpointSK, "checkpoint", "", rec)
}

// PutMarker writes only a local compatibility marker, never a hosted proof.
func (s *MigrationStore) PutMarker(ctx context.Context, rec MigrationRecord) error {
	if !rec.Completed || rec.DryRun || rec.Cursor != "" || rec.Conflicts != 0 {
		return errors.New("cannot mark an incomplete incident migration")
	}
	return s.put(ctx, MigrationMarkerSK, "marker", migrationStatusCompleted, rec)
}

// MarkerPresent reports whether this table has a completed marker item.
func (s *MigrationStore) MarkerPresent(ctx context.Context) (bool, error) {
	item, found, err := s.get(ctx, MigrationMarkerSK)
	if err != nil || !found {
		return false, err
	}
	return item.Completed && !item.DryRun && item.Cursor == "" && item.Conflicts == 0 && item.Status == migrationStatusCompleted, nil
}

// BeginIncidentMigration invalidates any previous proof before a hosted write
// pass. A superseded process cannot publish over a newer attempt.
func (r *IncidentRepository) BeginIncidentMigration(ctx context.Context, dataset string) (string, error) {
	if strings.TrimSpace(dataset) == "" || r.ownerReconcileDryRun {
		return "", errors.New("incident migration requires a dataset and write mode")
	}
	store := MigrationStore{client: r.client, table: r.incidentsTable}
	attempt := rand.Text()
	err := store.put(ctx, MigrationMarkerSK, "marker", migrationStatusRunning, MigrationRecord{
		Dataset: dataset, Version: IncidentMigrationVersion, attempt: attempt,
	})
	return attempt, err
}

// VerifiedIncidentMigration reads only the authoritative incident table, never
// an alternate checkpoint location or a local compatibility marker.
func VerifiedIncidentMigration(ctx context.Context, client *awsdynamodb.Client, incidents, dataset string) (bool, error) {
	if strings.TrimSpace(dataset) == "" {
		return false, errors.New("incident migration dataset is empty")
	}
	store, err := NewMigrationStore(client, incidents)
	if err != nil {
		return false, err
	}
	item, found, err := store.get(ctx, MigrationMarkerSK)
	if err != nil || !found {
		return false, err
	}
	return item.MonitorID == MigrationPartitionValue && item.IncidentSK == MigrationMarkerSK &&
		item.Kind == "marker" && item.Status == migrationStatusVerified && item.Attempt != "" &&
		item.record().completeFor(dataset) && item.Open >= 0 && item.Open <= item.Owners &&
		item.Owners >= item.Updated && item.Owners <= item.Examined-item.Unattributable, nil
}

func (rec MigrationRecord) completeFor(dataset string) bool {
	return rec.Dataset == dataset && rec.Version == IncidentMigrationVersion &&
		rec.Completed && !rec.DryRun && rec.Cursor == "" && rec.Conflicts == 0 &&
		rec.Examined >= 0 && rec.Updated >= 0 && rec.Unattributable >= 0 &&
		rec.Updated <= rec.Examined-rec.Unattributable && !rec.UpdatedAt.IsZero()
}

func (s *MigrationStore) get(ctx context.Context, sk string) (migrationItem, bool, error) {
	out, err := s.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(s.table),
		ConsistentRead: aws.Bool(true),
		Key:            migrationKey(sk),
	})
	if err != nil {
		return migrationItem{}, false, fmt.Errorf("get migration item %s: %w", sk, err)
	}
	if len(out.Item) == 0 {
		return migrationItem{}, false, nil
	}
	var item migrationItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return migrationItem{}, false, fmt.Errorf("decode migration item %s: %w", sk, err)
	}
	// UnmarshalMap otherwise turns absent or NULL fields into safe-looking
	// zero values (notably conflicts=0 and dryRun=false).
	if item.Status == migrationStatusVerified || (sk == MigrationCheckpointSK && item.Dataset != "") {
		for _, field := range []string{"examined", "updated", "unattributable", "conflicts", "verifiedOwners", "verifiedOpen"} {
			if _, ok := out.Item[field].(*types.AttributeValueMemberN); !ok {
				return migrationItem{}, false, fmt.Errorf("invalid migration count %s", field)
			}
		}
		for _, field := range []string{"completed", "dryRun"} {
			if _, ok := out.Item[field].(*types.AttributeValueMemberBOOL); !ok {
				return migrationItem{}, false, fmt.Errorf("invalid migration flag %s", field)
			}
		}
		if cursor, exists := out.Item["cursor"]; exists {
			if _, ok := cursor.(*types.AttributeValueMemberS); !ok {
				return migrationItem{}, false, errors.New("invalid migration cursor")
			}
		}
	}
	return item, true, nil
}

func (s *MigrationStore) put(ctx context.Context, sk, kind, status string, rec MigrationRecord) error {
	updated := rec.UpdatedAt
	if updated.IsZero() {
		updated = time.Now().UTC()
	}
	item := migrationItem{
		MonitorID:      MigrationPartitionValue,
		IncidentSK:     sk,
		Kind:           kind,
		Dataset:        rec.Dataset,
		Version:        rec.Version,
		Attempt:        rec.attempt,
		Owners:         rec.owners,
		Open:           rec.open,
		Cursor:         rec.Cursor,
		Examined:       rec.Examined,
		Updated:        rec.Updated,
		Unattributable: rec.Unattributable,
		Conflicts:      rec.Conflicts,
		Completed:      rec.Completed,
		DryRun:         rec.DryRun,
		Status:         status,
		UpdatedAt:      updated.UTC().Format(time.RFC3339Nano),
	}
	av, err := attributevalue.MarshalMap(item)
	if err != nil {
		return fmt.Errorf("encode migration item %s: %w", sk, err)
	}
	input := &awsdynamodb.PutItemInput{
		TableName: aws.String(s.table),
		Item:      av,
	}
	if status == migrationStatusVerified {
		input.ConditionExpression = aws.String("#status = :running AND #attempt = :attempt")
		input.ExpressionAttributeNames = map[string]string{"#status": "status", "#attempt": "attempt"}
		input.ExpressionAttributeValues = map[string]types.AttributeValue{
			":running": &types.AttributeValueMemberS{Value: migrationStatusRunning},
			":attempt": &types.AttributeValueMemberS{Value: rec.attempt},
		}
	}
	_, err = s.client.PutItem(ctx, input)
	if err != nil {
		return fmt.Errorf("put migration item %s: %w", sk, err)
	}
	return nil
}

func (item migrationItem) record() MigrationRecord {
	updated, _ := time.Parse(time.RFC3339Nano, item.UpdatedAt)
	return MigrationRecord{
		Dataset:        item.Dataset,
		Version:        item.Version,
		Cursor:         item.Cursor,
		Examined:       item.Examined,
		Updated:        item.Updated,
		Unattributable: item.Unattributable,
		Conflicts:      item.Conflicts,
		Completed:      item.Completed,
		DryRun:         item.DryRun,
		UpdatedAt:      updated,
	}
}

func migrationKey(sk string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		attrIncMonitorID: &types.AttributeValueMemberS{Value: MigrationPartitionValue},
		attrIncSK:        &types.AttributeValueMemberS{Value: sk},
	}
}

// MigrationMarkers checks (and writes) the completion marker on one or more
// tables that share the incidents key schema.
type MigrationMarkers struct {
	client *awsdynamodb.Client
	tables []string
}

// NewMigrationMarkers binds the tables that may hold the completion marker.
func NewMigrationMarkers(client *awsdynamodb.Client, tables []string) (*MigrationMarkers, error) {
	if client == nil {
		return nil, fmt.Errorf("dynamodb client is nil")
	}
	seen := make(map[string]struct{}, len(tables))
	out := make([]string, 0, len(tables))
	for _, table := range tables {
		table = strings.TrimSpace(table)
		if table == "" {
			continue
		}
		if _, ok := seen[table]; ok {
			continue
		}
		seen[table] = struct{}{}
		out = append(out, table)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("migration marker tables are empty")
	}
	return &MigrationMarkers{client: client, tables: out}, nil
}

// MigrationMarkerPresent is true when any bound table has a completed marker.
func (m *MigrationMarkers) MigrationMarkerPresent(ctx context.Context) (bool, error) {
	var errs []error
	for _, table := range m.tables {
		store, err := NewMigrationStore(m.client, table)
		if err != nil {
			return false, err
		}
		ok, err := store.MarkerPresent(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", table, err))
			continue
		}
		if ok {
			return true, nil
		}
	}
	return false, errors.Join(errs...)
}

// PutCompleted writes the marker item to every bound table.
func (m *MigrationMarkers) PutCompleted(ctx context.Context, rec MigrationRecord) error {
	var errs []error
	for _, table := range m.tables {
		store, err := NewMigrationStore(m.client, table)
		if err != nil {
			return err
		}
		if err := store.PutMarker(ctx, rec); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", table, err))
		}
	}
	return errors.Join(errs...)
}
