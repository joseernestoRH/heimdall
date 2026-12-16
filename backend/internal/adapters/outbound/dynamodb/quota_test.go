package dynamodb

import (
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

func TestQuotaMonitorID(t *testing.T) {
	if got := quotaMonitorID(" owner-a "); got != "QUOTA#owner-a" {
		t.Fatalf("id=%q", got)
	}
	if !isQuotaMonitorID("QUOTA#owner-a") || isQuotaMonitorID("mon-1") {
		t.Fatal("prefix check")
	}
}

func TestClassifyQuotaCreateError(t *testing.T) {
	t.Run("unexpected counter disagreement fails closed", func(t *testing.T) {
		err := classifyQuotaError(canceledTxn("ConditionalCheckFailed", "None"), false)
		if !errors.Is(err, ErrQuotaIntegrity) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("put condition is conflict", func(t *testing.T) {
		err := classifyQuotaError(canceledTxn("None", "ConditionalCheckFailed"), false)
		if !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("both conditions prefer quota", func(t *testing.T) {
		err := classifyQuotaError(canceledTxn("ConditionalCheckFailed", "ConditionalCheckFailed"), false)
		if !errors.Is(err, ErrQuotaIntegrity) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("transaction conflict is not a quota result", func(t *testing.T) {
		err := classifyQuotaError(canceledTxn("TransactionConflict", "None"), false)
		if errors.Is(err, ports.ErrQuotaExceeded) || errors.Is(err, ports.ErrConflict) {
			t.Fatalf("infra error classified as domain: %v", err)
		}
	})
}

func canceledTxn(codes ...string) error {
	reasons := make([]types.CancellationReason, len(codes))
	for i, code := range codes {
		reasons[i] = types.CancellationReason{Code: aws.String(code)}
	}
	return &types.TransactionCanceledException{CancellationReasons: reasons}
}
