package dynamodb

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	q "github.com/joseernestoRH/heimdall/backend/internal/migration/monitorquota"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

const (
	quotaControl   = "MIGRATION#monitor-quota"
	registryPrefix = "QUOTA-OWNER#"
)

type quotaItem = map[string]types.AttributeValue

func strAV(s string) types.AttributeValue { return &types.AttributeValueMemberS{Value: s} }
func monitorKey(id string) quotaItem      { return quotaItem{attrMonitorID: strAV(id)} }
func quotaString(item quotaItem, key string) string {
	v, _ := item[key].(*types.AttributeValueMemberS)
	if v == nil {
		return ""
	}
	return v.Value
}

func quotaNumber(item quotaItem, key string) (int, error) {
	v, ok := item[key].(*types.AttributeValueMemberN)
	if ok {
		if n, err := strconv.Atoi(v.Value); err == nil && n >= 0 {
			return n, nil
		}
	}
	return 0, fmt.Errorf("invalid quota %s", key)
}

func validQuotaOwner(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && len(s)+len(registryPrefix) <= 2048
}

func (r *MonitorRepository) readQuotaItem(ctx context.Context, key string) (quotaItem, error) {
	out, err := r.client.GetItem(ctx, &ddb.GetItemInput{
		TableName: &r.tableName, Key: monitorKey(key), ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	return out.Item, nil
}

func (r *MonitorRepository) checkpoint(ctx context.Context) (q.Checkpoint, error) {
	var c q.Checkpoint
	item, err := r.readQuotaItem(ctx, quotaControl)
	if err != nil || len(item) == 0 {
		return c, err
	}
	if err := attributevalue.UnmarshalMap(item, &c); err != nil {
		return c, err
	}
	if c.Fence == "" || c.Run == "" || c.Version == "" || c.Policy == "" || c.Dataset == "" {
		return c, errors.New("malformed quota checkpoint")
	}
	for _, field := range []string{"Page", "Monitors", "Marked", "Owners", "Recounted", "Registries", "Counters", "VerifiedTotal"} {
		if _, err := quotaNumber(item, field); err != nil {
			return c, err
		}
	}
	for _, field := range []string{"Cursor", "SortKey", "Phase", "Memberships"} {
		if _, ok := item[field].(*types.AttributeValueMemberS); !ok {
			return c, errors.New("incomplete quota checkpoint")
		}
	}
	if item[attrOwnerID] != nil || item[attrURL] != nil || item[attrVersion] != nil || item["dryRun"] != nil {
		return c, errors.New("unexpected quota control attributes")
	}
	return c, nil
}

func (r *MonitorRepository) VerifiedQuotaMigration(ctx context.Context, dataset string) (bool, error) {
	c, err := r.checkpoint(ctx)
	return err == nil && c.Verified(dataset), err
}

// Begin takes the maintenance fence by CAS. An explicit takeover rotates Fence
// without unlocking the table, so even an old job still in flight cannot commit.
func (r *MonitorRepository) Begin(ctx context.Context, o q.Options, policy string) (q.Checkpoint, error) {
	if policy == "" || o.DryRun || o.Dataset == "" {
		return q.Checkpoint{}, ErrQuotaIntegrity
	}
	old, err := r.checkpoint(ctx)
	if err != nil {
		return old, err
	}
	active := old.Run != "" && old.Phase != q.Complete
	if active && !o.Resume && !o.Restart {
		return old, errors.New("maintenance already active; use --resume after stopping the prior job")
	}
	fence, err := (idgen.UUID{}).NewID()
	if err != nil {
		return old, err
	}
	c := q.Checkpoint{Version: q.Version, Dataset: o.Dataset, Memberships: o.Memberships, Policy: policy,
		Run: fence, Fence: fence, Phase: q.Count}
	if o.Memberships != "" {
		c.Phase = q.Grants
	}
	if o.Resume {
		if !active || old.Version != q.Version || old.Dataset != o.Dataset || old.Memberships != o.Memberships || old.Policy != policy {
			return old, errors.New("no compatible active quota checkpoint")
		}
		c = old
		c.Fence = fence
	}
	return c, r.commitQuotaPage(ctx, old, c, nil)
}

func (r *MonitorRepository) commitQuotaPage(ctx context.Context, old, c q.Checkpoint, writes []types.TransactWriteItem) error {
	item, err := attributevalue.MarshalMap(c)
	if err != nil {
		return err
	}
	item[attrMonitorID] = strAV(quotaControl)
	put := &types.Put{TableName: &r.tableName, Item: item, ConditionExpression: aws.String("attribute_not_exists(monitorId)")}
	if old.Fence != "" {
		put.ConditionExpression = aws.String("#f = :f AND #p = :p")
		put.ExpressionAttributeNames = map[string]string{"#f": "Fence", "#p": "Page"}
		put.ExpressionAttributeValues = quotaItem{":f": strAV(old.Fence), ":p": versionAttr(old.Page)}
	}
	writes = append(writes, types.TransactWriteItem{Put: put})
	_, err = r.client.TransactWriteItems(ctx, &ddb.TransactWriteItemsInput{TransactItems: writes})
	if err != nil {
		return fmt.Errorf("commit quota page (check fence and row versions): %w", err)
	}
	return nil
}

// Step uses per-owner registry rows as bounded scratch space and later as
// independent witnesses for runtime counter mutations. No owner map is stored
// in the checkpoint. Only metadata keys are added during the two write passes.
func (r *MonitorRepository) Step(ctx context.Context, old q.Checkpoint, size int, dry bool) (q.Checkpoint, error) {
	if size < 1 || size > q.MaxPageSize || old.Phase == q.Complete || (!dry && (old.Fence == "" || old.Version != q.Version)) {
		return old, ErrQuotaIntegrity
	}
	c := old
	in := &ddb.ScanInput{TableName: &r.tableName, ConsistentRead: aws.Bool(true), Limit: aws.Int32(int32(size))}
	if old.Cursor != "" {
		in.ExclusiveStartKey = monitorKey(old.Cursor)
	}
	if old.Phase == q.Grants {
		in.TableName = &old.Memberships
		if old.Cursor != "" {
			in.ExclusiveStartKey = quotaItem{"pk": strAV(old.Cursor), "sk": strAV(old.SortKey)}
		}
	}
	page, err := r.client.Scan(ctx, in)
	if err != nil {
		return old, err
	}
	c.Page++
	deltas := make(map[string]int)
	var writes []types.TransactWriteItem
	for _, item := range page.Items {
		if old.Phase == q.Grants {
			var grant membershipItem
			if err := attributevalue.UnmarshalMap(item, &grant); err != nil {
				return old, errors.New("malformed membership")
			}
			m, err := membershipFromItem(grant)
			if err != nil || !validQuotaOwner(m.OwnerID) {
				return old, errors.New("unattributable membership")
			}
			deltas[m.OwnerID] = 0
			continue
		}
		id := quotaString(item, attrMonitorID)
		if err := r.quotaRow(ctx, &c, item, id, deltas, &writes); err != nil {
			// Identify the offending key without logging its contents or the URL.
			return old, fmt.Errorf("quota %s key sha256=%x: %w", c.Phase, sha256.Sum256([]byte(id)), err)
		}
	}
	if !dry {
		for owner, delta := range deltas {
			write, err := r.tallyOwner(ctx, c, owner, delta)
			if err != nil {
				return old, err
			}
			writes = append(writes, write)
		}
	}
	c.Cursor, c.SortKey = quotaString(page.LastEvaluatedKey, attrMonitorID), ""
	if old.Phase == q.Grants {
		c.Cursor, c.SortKey = quotaString(page.LastEvaluatedKey, "pk"), quotaString(page.LastEvaluatedKey, "sk")
	}
	if len(page.LastEvaluatedKey) > 0 {
		if c.Cursor == "" || (c.Cursor == old.Cursor && c.SortKey == old.SortKey) || (old.Phase == q.Grants && c.SortKey == "") {
			return old, errors.New("invalid or repeated quota cursor")
		}
	} else {
		switch c.Phase {
		case q.Grants:
			c.Phase = q.Count
		case q.Count:
			c.Phase = q.Publish
		case q.Publish:
			c.Phase = q.Recount
		case q.Recount:
			c.Phase = q.Verify
		case q.Verify:
			c.Phase = q.Complete
			if !c.Verified(c.Dataset) {
				return old, errors.New("quota verification totals disagree")
			}
		default:
			return old, errors.New("invalid quota phase")
		}
	}
	if dry {
		return c, nil
	}
	return c, r.commitQuotaPage(ctx, old, c, writes)
}

func (r *MonitorRepository) quotaRow(ctx context.Context, c *q.Checkpoint, item quotaItem, id string, deltas map[string]int, writes *[]types.TransactWriteItem) error {
	if id == "" || id != strings.TrimSpace(id) {
		return errors.New("invalid monitor key")
	}
	if id == quotaControl {
		return nil
	}
	registry := strings.HasPrefix(id, registryPrefix)
	if registry || strings.HasPrefix(id, quotaKeyPrefix) {
		owner := strings.TrimPrefix(id, quotaKeyPrefix)
		if registry {
			owner = strings.TrimPrefix(id, registryPrefix)
		}
		if !validQuotaOwner(owner) || item[attrOwnerID] != nil || item[attrURL] != nil || item[attrVersion] != nil {
			return errors.New("malformed quota key or collision with monitor")
		}
		if _, err := quotaNumber(item, attrQuotaCount); err != nil {
			return err
		}
		if c.Phase == q.Count {
			deltas[owner] += 0 // stale counter or registry, including owners now at zero
			return nil
		}
		if !registry {
			if c.Phase == q.Verify {
				c.Counters++
			}
			return nil
		}
		n, err := quotaNumber(item, attrQuotaCount)
		if err != nil || quotaString(item, "epoch") != c.Run {
			return errors.New("unreconciled owner registry")
		}
		switch c.Phase {
		case q.Publish:
			*writes = append(*writes, r.ownerPut(quotaMonitorID(owner), c.Run, n))
			c.Owners++
		case q.Verify:
			observed, err := quotaNumber(item, "observed")
			if err != nil || observed != n {
				return errors.New("owner recount mismatch")
			}
			counter, err := r.readQuotaItem(ctx, quotaMonitorID(owner))
			if err != nil {
				return err
			}
			count, err := quotaNumber(counter, attrQuotaCount)
			if err != nil || count != n || quotaString(counter, "epoch") != c.Run {
				return errors.New("quota counter mismatch")
			}
			c.Registries++
			c.VerifiedTotal += n
		}
		return nil
	}
	m, err := unmarshalItem(item)
	if err != nil || m.ID != id || !validQuotaOwner(m.OwnerID) || m.OwnerID != quotaString(item, attrOwnerID) || !versionMatches(item, m.Version) {
		return errors.New("malformed or unattributable monitor")
	}
	if v, ok := item[attrQuotaCounted]; ok {
		if _, valid := v.(*types.AttributeValueMemberBOOL); !valid {
			return errors.New("invalid quotaCounted")
		}
	}
	if c.Phase == q.Count {
		c.Monitors++
		deltas[m.OwnerID]++
		if !itemQuotaCounted(item) {
			c.Marked++
			*writes = append(*writes, types.TransactWriteItem{Update: &types.Update{
				TableName: &r.tableName, Key: monitorKey(id), UpdateExpression: aws.String("SET quotaCounted = :yes"),
				ConditionExpression:       aws.String("attribute_exists(monitorId) AND ownerId = :owner AND #v = :v AND createdAt = :created"),
				ExpressionAttributeNames:  map[string]string{"#v": attrVersion},
				ExpressionAttributeValues: quotaItem{":yes": &types.AttributeValueMemberBOOL{Value: true}, ":owner": strAV(m.OwnerID), ":v": versionAttr(m.Version), ":created": item[attrCreatedAt]},
			}})
		}
	} else if !itemQuotaCounted(item) {
		return errors.New("monitor missing quotaCounted")
	} else if c.Phase == q.Recount {
		c.Recounted++
		deltas[m.OwnerID]++
	}
	return nil
}

func (r *MonitorRepository) ownerPut(key, epoch string, count int) types.TransactWriteItem {
	item := monitorKey(key)
	item["epoch"], item[attrQuotaCount] = strAV(epoch), versionAttr(count)
	if strings.HasPrefix(key, registryPrefix) {
		item["observed"] = versionAttr(0)
	}
	return types.TransactWriteItem{Put: &types.Put{TableName: &r.tableName, Item: item,
		ConditionExpression:      aws.String("attribute_not_exists(ownerId) AND attribute_not_exists(#v) AND attribute_not_exists(#url)"),
		ExpressionAttributeNames: map[string]string{"#v": attrVersion, "#url": attrURL},
	}}
}

func (r *MonitorRepository) tallyOwner(ctx context.Context, c q.Checkpoint, owner string, delta int) (types.TransactWriteItem, error) {
	key := registryPrefix + owner
	if c.Phase == q.Recount {
		return types.TransactWriteItem{Update: &types.Update{
			TableName: &r.tableName, Key: monitorKey(key), UpdateExpression: aws.String("ADD observed :n"),
			ConditionExpression:       aws.String("epoch = :run AND attribute_exists(observed)"),
			ExpressionAttributeValues: quotaItem{":run": strAV(c.Run), ":n": versionAttr(delta)},
		}}, nil
	}
	item, err := r.readQuotaItem(ctx, key)
	if err != nil {
		return types.TransactWriteItem{}, err
	}
	if len(item) != 0 {
		if _, err := quotaNumber(item, attrQuotaCount); err != nil || quotaString(item, "epoch") == "" {
			return types.TransactWriteItem{}, fmt.Errorf("malformed registry sha256=%x", sha256.Sum256([]byte(key)))
		}
	}
	if quotaString(item, "epoch") == c.Run {
		n, err := quotaNumber(item, attrQuotaCount)
		if err != nil {
			return types.TransactWriteItem{}, err
		}
		delta += n
	}
	return r.ownerPut(key, c.Run, delta), nil
}
