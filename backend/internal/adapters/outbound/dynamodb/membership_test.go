package dynamodb

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

func TestMembershipItemRoundTrip(t *testing.T) {
	av, err := attributevalue.MarshalMap(membershipItem{
		PK:   membershipPK("sub-1"),
		SK:   membershipSK("owner-a"),
		Role: string(identity.RoleAdmin),
	})
	if err != nil {
		t.Fatal(err)
	}
	pk, ok := av[attrMembershipPK].(*types.AttributeValueMemberS)
	if !ok || pk.Value != "SUB#sub-1" {
		t.Fatalf("pk = %#v", av[attrMembershipPK])
	}
	sk, ok := av[attrMembershipSK].(*types.AttributeValueMemberS)
	if !ok || sk.Value != "OWN#owner-a" {
		t.Fatalf("sk = %#v", av[attrMembershipSK])
	}
	role, ok := av[attrMembershipRole].(*types.AttributeValueMemberS)
	if !ok || role.Value != "admin" {
		t.Fatalf("role = %#v", av[attrMembershipRole])
	}

	var item membershipItem
	if err := attributevalue.UnmarshalMap(av, &item); err != nil {
		t.Fatal(err)
	}
	got, err := membershipFromItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != "sub-1" || got.OwnerID != "owner-a" || got.Role != identity.RoleAdmin {
		t.Fatalf("got %+v", got)
	}
}

func TestMembershipFromItemRejectsUnknownRole(t *testing.T) {
	_, err := membershipFromItem(membershipItem{PK: "SUB#sub", SK: "OWN#owner-a", Role: "root"})
	if err == nil {
		t.Fatal("expected unknown role to fail")
	}
	_, err = membershipFromItem(membershipItem{PK: "sub", SK: "OWN#owner-a", Role: "admin"})
	if err == nil {
		t.Fatal("expected pk without prefix to fail")
	}
	_, err = membershipFromItem(membershipItem{PK: "SUB#sub", SK: "owner-a", Role: "viewer"})
	if err == nil {
		t.Fatal("expected sk without prefix to fail")
	}
}
