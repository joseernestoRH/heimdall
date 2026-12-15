package dynamodb

import (
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

func canceled(codes ...string) error {
	reasons := make([]types.CancellationReason, 0, len(codes))
	for _, c := range codes {
		reasons = append(reasons, types.CancellationReason{Code: aws.String(c)})
	}
	return &types.TransactionCanceledException{CancellationReasons: reasons}
}

func TestClassifyTransactionError(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		conflict bool
	}{
		{"conditional_only", canceled("None", "ConditionalCheckFailed", "None"), true},
		{"transaction_conflict", canceled("TransactionConflict", "None"), false},
		{"throttling", canceled("ThrottlingError"), false},
		{"mixed_conditional_and_throttle", canceled("ConditionalCheckFailed", "ThrottlingError"), false},
		{"validation", canceled("ValidationError"), false},
		{"no_reasons", canceled(), false},
		{"plain_error", errors.New("network down"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyTransactionError(tc.err)
			if got == nil {
				t.Fatal("expected error")
			}
			if errors.Is(got, ports.ErrConflict) != tc.conflict {
				t.Fatalf("got %v, conflict want %v", got, tc.conflict)
			}
		})
	}
	if classifyTransactionError(nil) != nil {
		t.Fatal("nil must stay nil")
	}
}
