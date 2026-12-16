package dynamodb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

const (
	fenceTable = "heimdall-monitors"
	fenceARN   = "arn:aws:dynamodb:us-east-1:123456789012:table/heimdall-monitors"
	fenceRole  = "arn:aws:iam::123456789012:role/maintenance/HeimdallQuotaMigration"
)

func exampleFence(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../../../docs/operations/maintenance-policy.example.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Exercise the real SDK request/response codecs without credentials or sockets.
type fenceHTTP func(*http.Request) (*http.Response, error)

func (f fenceHTTP) Do(req *http.Request) (*http.Response, error) { return f(req) }

func fenceClient(t *testing.T, table, policy map[string]any) *awsdynamodb.Client {
	t.Helper()
	described := false
	return awsdynamodb.New(awsdynamodb.Options{
		Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, RetryMaxAttempts: 1,
		HTTPClient: fenceHTTP(func(req *http.Request) (*http.Response, error) {
			var args map[string]string
			if err := json.NewDecoder(req.Body).Decode(&args); err != nil {
				t.Fatal(err)
			}
			var result map[string]any
			switch req.Header.Get("X-Amz-Target") {
			case "DynamoDB_20120810.DescribeTable":
				if len(args) != 1 || args["TableName"] != fenceTable || described {
					t.Fatalf("unexpected DescribeTable request: %v", args)
				}
				described = true
				if table != nil {
					result = map[string]any{"Table": table}
				}
			case "DynamoDB_20120810.GetResourcePolicy":
				if !described || len(args) != 1 || args["ResourceArn"] != fenceARN || policy == nil {
					t.Fatalf("unexpected GetResourcePolicy request: %v", args)
				}
				result = policy
			default:
				t.Fatalf("unexpected operation: %s", req.Header.Get("X-Amz-Target"))
			}
			status := http.StatusOK
			if result == nil || result["__type"] != nil {
				status = http.StatusBadRequest
				if result == nil {
					result = map[string]any{"__type": "AccessDeniedException"}
				}
			}
			payload, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			return &http.Response{
				StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	})
}

func fenceDescription() map[string]any {
	return map[string]any{
		"TableName": fenceTable, "TableArn": fenceARN, "TableId": "test-table-id", "TableStatus": "ACTIVE",
	}
}

func TestVerifyMaintenancePolicy(t *testing.T) {
	example := exampleFence(t)
	reordered := strings.NewReplacer("BatchWriteItem", "UpdateItem", "UpdateItem", "BatchWriteItem").Replace(example)
	for _, tc := range []struct {
		name string
		out  map[string]any
		want string
	}{
		{"documented example", map[string]any{"RevisionId": "0012", "Policy": example}, "0012"},
		{"reordered actions", map[string]any{"RevisionId": "rev-2", "Policy": reordered}, "rev-2"},
		{"second document", map[string]any{"RevisionId": "1", "Policy": example + "{}"}, ""},
		{"oversize", map[string]any{"RevisionId": "1", "Policy": example + strings.Repeat(" ", 20*1024)}, ""},
		{"not found", map[string]any{"__type": "PolicyNotFoundException"}, ""},
		{"not authorized", map[string]any{"__type": "AccessDeniedException"}, ""},
		{"no revision", map[string]any{"Policy": example}, ""},
		{"blank revision", map[string]any{"Policy": example, "RevisionId": "  "}, ""},
		{"no policy sentinel", map[string]any{"Policy": example, "RevisionId": "NO_POLICY"}, ""},
		{"no document", map[string]any{"RevisionId": "1"}, ""},
		{"no deny", map[string]any{"RevisionId": "1", "Policy": strings.Replace(example, "Deny", "Allow", 1)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := VerifyMaintenancePolicy(t.Context(), fenceClient(t, fenceDescription(), tc.out), fenceTable, fenceRole)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("revision = %q, error = %v", got, err)
			}
		})
	}
}

func TestMaintenancePolicyRejectsAmbiguousOrPartialDeny(t *testing.T) {
	example := exampleFence(t)
	for _, tc := range []struct{ name, from, to string }{
		{"malformed", "{", ""},
		{"version", "2012-10-17", "2008-10-17"},
		{"duplicate", `"Effect"`, `"Effect":"Allow","Effect"`},
		{"escaped duplicate", `"Effect"`, `"Eff\u0065ct":"Allow","Effect"`},
		{"case alias", `"Effect"`, `"effect"`},
		{"extra statement", `"Statement": [`, `"Statement": [{"Effect":"Allow"},`},
		{"scoped principal", `"Principal": "*"`, `"Principal":{"AWS":"` + fenceRole + `"}`},
		{"wildcard table", fenceARN, "*"},
		{"different table", fenceARN, fenceARN + "-backup"},
		{"wildcard role", fenceRole, fenceRole + "*"},
		{"wrong role", fenceRole, fenceRole + "Other"},
		{"role list", `"` + fenceRole + `"`, `["` + fenceRole + `","*"]`},
		{"extra condition", `"Condition": {`, `"Condition":{"Bool":{"aws:SecureTransport":"false"},`},
		{"wrong operator", "ArnNotEquals", "ArnEquals"},
		{"duplicate condition key", `"aws:PrincipalArn"`, `"aws:PrincipalArn":"*","aws:PrincipalArn"`},
		{"not action", `"Action"`, `"NotAction"`},
		{"extra action", `"Action": [`, `"Action": ["dynamodb:Scan",`},
		{"batch", "BatchWriteItem", "BatchGetItem"},
		{"transaction delete", "DeleteItem", "TransactWriteItems"},
		{"transaction put", "dynamodb:PutItem", "dynamodb:UpdateItem"},
		{"transaction update", "UpdateItem", "ConditionCheckItem"},
		{"bulk", "StartBulkPutItems", "PutItem"},
		{"partiql insert", "PartiQLInsert", "ExecuteStatement"},
		{"partiql update", "PartiQLUpdate", "BatchExecuteStatement"},
		{"partiql delete", "PartiQLDelete", "ExecuteTransaction"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := strings.Replace(example, tc.from, tc.to, 1)
			if changed == example || matchesMaintenancePolicy(changed, fenceARN, fenceRole) {
				t.Fatal("expected modified example to fail closed")
			}
		})
	}
}

func TestMaintenancePolicyRejectsInvalidTable(t *testing.T) {
	for key, value := range map[string]any{
		"TableName": "other", "TableId": "", "TableStatus": "UPDATING", "TableArn": fenceARN + "/index/*",
		"Replicas": []any{map[string]any{"RegionName": "us-west-2"}}, "GlobalTableVersion": "2019.11.21",
		"GlobalTableWitnesses": []any{map[string]any{}}, "MultiRegionConsistency": "EVENTUAL",
		"GlobalTableSettingsReplicationMode": "ENABLED", "DisassociationProtectionEnabled": true,
	} {
		t.Run(key, func(t *testing.T) {
			table := fenceDescription()
			table[key] = value
			if rev, err := VerifyMaintenancePolicy(t.Context(), fenceClient(t, table, nil), fenceTable, fenceRole); err == nil || rev != "" {
				t.Fatal("accepted invalid or replicated table")
			}
		})
	}
}

func TestMaintenancePolicyRequiresExactIdentity(t *testing.T) {
	for _, role := range []string{
		"", "*", fenceRole + "*", fenceRole + "?", fenceRole + "/",
		"arn:aws:iam::123456789012:root",
		"arn:aws:iam::123456789012:role/aws-service-role/example/role",
		"arn:aws:sts::123456789012:assumed-role/Migration/session",
		"arn:aws:iam::123456789013:role/Migration",
		"arn:aws-cn:iam::123456789012:role/Migration",
	} {
		client := fenceClient(t, fenceDescription(), nil)
		if rev, err := VerifyMaintenancePolicy(t.Context(), client, fenceTable, role); err == nil || rev != "" {
			t.Fatalf("accepted role %q", role)
		}
	}
	if _, err := VerifyMaintenancePolicy(t.Context(), nil, fenceTable, fenceRole); err == nil {
		t.Fatal("accepted nil client")
	}
	client := fenceClient(t, nil, nil)
	if _, err := VerifyMaintenancePolicy(t.Context(), client, "*", fenceRole); err == nil {
		t.Fatal("accepted wildcard table")
	}
	if _, err := VerifyMaintenancePolicy(t.Context(), client, fenceTable, fenceRole); err == nil {
		t.Fatal("ignored DescribeTable error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := VerifyMaintenancePolicy(ctx, client, fenceTable, fenceRole); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
