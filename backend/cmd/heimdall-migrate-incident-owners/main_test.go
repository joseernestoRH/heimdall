package main

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/migration/ownerattr"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/config"
)

func TestMigrationCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hosted bool
		local  bool
		uri    string
		want   ownerattr.Kind
	}{
		{"hosted", true, false, "incidents", ownerattr.KindDynamoDB},
		{"external table", false, false, "incidents", ownerattr.KindDynamoDB},
		{"foreign table", true, false, "other", ""},
		{"hosted file", true, false, "file:///tmp/checkpoint", ""},
		{"external file", false, false, "file:///tmp/checkpoint", ""},
		{"hosted local override", true, true, "incidents", ""},
		{"local file", false, true, "file:///tmp/checkpoint", ownerattr.KindFile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := migrationCheckpoint(config.Config{
				Hosted: tc.hosted, DynamoDBLocal: tc.local, DynamoDBIncidentsTable: "incidents", MigrateCheckpointURI: tc.uri,
			})
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("kind=%q, err=%v", got, err)
			}
		})
	}
}
