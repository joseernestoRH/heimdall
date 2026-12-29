package telemetry

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

var _ ports.InfraStore = (*Store)(nil)

// infraSchema adds the infrastructure columns. Each has a default, so a process
// without this change keeps inserting and reading the table.
const infraSchema = `ALTER TABLE heimdall.telemetry_records
	ADD COLUMN IF NOT EXISTS infra_kind LowCardinality(String),
	ADD COLUMN IF NOT EXISTS infra_id String,
	ADD COLUMN IF NOT EXISTS infra_pod_id String,
	ADD COLUMN IF NOT EXISTS infra_scope String,
	ADD COLUMN IF NOT EXISTS infra_namespace String,
	ADD COLUMN IF NOT EXISTS infra_name String,
	ADD COLUMN IF NOT EXISTS infra_instance String,
	ADD COLUMN IF NOT EXISTS infra_labels Map(String, String),
	ADD INDEX IF NOT EXISTS idx_infra_id infra_id TYPE bloom_filter GRANULARITY 4`

const infraFrom = ` FROM heimdall.telemetry_records
	WHERE owner_id = {owner:String} AND infra_kind != '' AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}`

// infraStream groups the points of one stream. Only catalogued keys, which are
// constants, enter the expression.
var infraStream = func() string {
	parts := []string{"infra_id", "infra_instance", "body"}
	for _, k := range infra.StreamLabels() {
		parts = append(parts, "infra_labels['"+k+"']")
	}
	return "(" + strings.Join(parts, ", ") + ")"
}()

type infraRow struct {
	ID        string `json:"i_id"`
	Pod       string `json:"i_pod"`
	Kind      string `json:"i_kind"`
	Workload  string `json:"i_workload"`
	Scope     string `json:"i_scope"`
	Namespace string `json:"i_ns"`
	Name      string `json:"i_name"`
	Instance  string `json:"i_inst"`
	At        string `json:"i_at"`
	Points    int    `json:"i_points"`
	Series    int    `json:"i_series"`
	Exception string `json:"exception"`
}

func (r infraRow) resource() infra.Resource {
	return infra.Resource{ID: r.ID, Kind: infra.Kind(r.Kind), WorkloadKind: r.Workload, Scope: r.Scope, Namespace: r.Namespace, Name: r.Name}
}

// eachInfra streams rows and fails on any error raised mid-stream.
func (s *Store) eachInfra(ctx context.Context, query string, params map[string]string, visit func(infraRow) error) error {
	resp, err := s.post(ctx, query+" FORMAT JSONEachRow", params, apmSettings, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if readErr != nil {
			return readErr
		}
		return fmt.Errorf("clickhouse status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var row infraRow
		if err := dec.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				return ctx.Err()
			}
			return fmt.Errorf("clickhouse result: %w", err)
		}
		if row.Exception != "" || row.ID == "" {
			return errors.New("clickhouse failed while sending the result")
		}
		if err := visit(row); err != nil {
			return err
		}
	}
}

func arrayParam(values []string) string { return "[" + quoteList(values) + "]" }

// listChunks splits a list so each array parameter stays under the HTTP field limit.
func listChunks(values []string) [][]string {
	if len(values) == 0 {
		return [][]string{nil}
	}
	values = slices.Compact(slices.Sorted(slices.Values(values)))
	var out [][]string
	start, size := 0, 0
	for i, v := range values {
		n := len(url.QueryEscape(quoteList([]string{v}))) + len("%2C")
		if size > 0 && size+n > maxServicesParam {
			out = append(out, values[start:i])
			start, size = i, 0
		}
		size += n
	}
	return append(out, values[start:])
}

func inList(where *string, params map[string]string, column, name string, values []string) {
	if len(values) > 0 {
		*where += " AND " + column + " IN {" + name + ":Array(String)}"
		params[name] = arrayParam(values)
	}
}

func (s *Store) InfraResources(ctx context.Context, ownerID string, f ports.InfraFilter) ([]ports.InfraEntry, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := rangeParams(ownerID, f.From, f.To)
	params["limit"] = strconv.Itoa(f.Limit)
	where := infraFrom
	for _, c := range [][3]string{{"infra_kind", "kind", string(f.Kind)}, {"infra_scope", "scope", f.Scope}, {"infra_namespace", "ns", f.Namespace}} {
		if c[2] != "" {
			where += " AND " + c[0] + " = {" + c[1] + ":String}"
			params[c[1]] = paramText.Replace(c[2])
		}
	}
	having := ""
	if a := f.After; a != nil {
		params["ak"], params["as"], params["ans"] = paramText.Replace(string(a.Kind)), paramText.Replace(a.Scope), paramText.Replace(a.Namespace)
		params["an"], params["ai"] = paramText.Replace(a.Name), paramText.Replace(a.ID)
		having = ` HAVING (i_kind, i_scope, i_ns, i_name, i_id) > ({ak:String}, {as:String}, {ans:String}, {an:String}, {ai:String})`
	}
	out := []ports.InfraEntry{}
	for _, ids := range listChunks(f.IDs) {
		for _, pods := range listChunks(f.PodIDs) {
			w := where
			inList(&w, params, "infra_id", "ids", ids)
			inList(&w, params, "infra_pod_id", "pods", pods)
			err := s.eachInfra(ctx, `SELECT infra_id AS i_id, any(infra_pod_id) AS i_pod, toString(any(infra_kind)) AS i_kind,
				any(infra_labels['`+infra.LabelWorkloadKind+`']) AS i_workload, any(infra_scope) AS i_scope,
				any(infra_namespace) AS i_ns, max(infra_name) AS i_name, max(ts) AS i_at`+w+`
				GROUP BY infra_id`+having+`
				ORDER BY i_kind, i_scope, i_ns, i_name, i_id LIMIT {limit:UInt32}`, params, func(r infraRow) error {
				at, err := parseCHTime(r.At)
				out = append(out, ports.InfraEntry{Resource: r.resource(), PodID: r.Pod, Last: at})
				return err
			})
			if err != nil {
				return nil, err
			}
		}
	}
	slices.SortFunc(out, func(a, b ports.InfraEntry) int { return ports.CompareInfra(a.Resource, b.Resource) })
	return out[:min(len(out), f.Limit)], nil
}

func (s *Store) InfraOwners(ctx context.Context, ownerID string, f ports.InfraOwnerFilter) ([]ports.InfraOwner, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := rangeParams(ownerID, f.From, f.To)
	params["limit"] = strconv.Itoa(f.Limit)
	const owner = "infra_labels['" + infra.LabelOwnerID + "']"
	const latest = "(ts, " + owner + ")"
	where := infraFrom + " AND " + owner + " != ''"
	inList(&where, params, "infra_scope", "scopes", f.Scopes)
	inList(&where, params, "infra_namespace", "nss", f.Namespaces)
	out := []ports.InfraOwner{}
	for _, pods := range listChunks(f.PodIDs) {
		w := where
		inList(&w, params, "infra_pod_id", "pods", pods)
		err := s.eachInfra(ctx, `SELECT argMax(`+owner+`, `+latest+`) AS i_id, infra_pod_id AS i_pod, infra_instance AS i_inst,
			'workload' AS i_kind, argMax(infra_labels['`+infra.LabelOwnerKind+`'], `+latest+`) AS i_workload,
			argMax(infra_labels['`+infra.LabelOwnerName+`'], `+latest+`) AS i_name, any(infra_scope) AS i_scope, any(infra_namespace) AS i_ns`+w+`
			GROUP BY infra_pod_id, infra_instance ORDER BY i_pod, i_inst LIMIT {limit:UInt32}`, params, func(r infraRow) error {
			out = append(out, ports.InfraOwner{Instance: infra.Instance{PodID: r.Pod, UID: r.Instance}, Workload: r.resource()})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b ports.InfraOwner) int {
		return cmp.Or(cmp.Compare(a.Instance.PodID, b.Instance.PodID), cmp.Compare(a.Instance.UID, b.Instance.UID))
	})
	return out[:min(len(out), f.Limit)], nil
}

type infraPart struct {
	where  string
	params map[string]string
	pods   bool
}

// scanParts renders a scan. A scan too long for one request is split, and then
// the pod parts skip the resources already read by id.
func scanParts(ownerID string, sc ports.InfraScan) (parts []infraPart, skip map[string]bool) {
	pods := slices.DeleteFunc(slices.Clone(sc.PodIDs), func(v string) bool { return v == "" })
	if len(sc.IDs) == 0 && len(pods) == 0 {
		return nil, nil
	}
	part := func(ids, pods []string) infraPart {
		params := rangeParams(ownerID, sc.From, sc.To)
		params["ids"], params["pods"] = arrayParam(ids), arrayParam(pods)
		w := infraFrom + " AND point_state != '" + string(apm.PointNoValue) + "' AND (infra_id IN {ids:Array(String)} OR infra_pod_id IN {pods:Array(String)})"
		inList(&w, params, "body", "metrics", sc.Metrics)
		return infraPart{where: w, params: params}
	}
	ic, pc := listChunks(sc.IDs), listChunks(pods)
	if len(ic) == 1 && len(pc) == 1 {
		return []infraPart{part(ic[0], pc[0])}, nil
	}
	skip = map[string]bool{}
	if len(sc.IDs) > 0 {
		for _, id := range sc.IDs {
			skip[id] = true
		}
		for _, c := range ic {
			parts = append(parts, part(c, nil))
		}
	}
	if len(pods) > 0 {
		for _, c := range pc {
			p := part(nil, c)
			p.pods = true
			parts = append(parts, p)
		}
	}
	return parts, skip
}

func (s *Store) InfraLoad(ctx context.Context, ownerID string, sc ports.InfraScan) ([]ports.InfraLoad, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []ports.InfraLoad{}
	parts, skip := scanParts(ownerID, sc)
	for _, p := range parts {
		err := s.eachInfra(ctx, `SELECT infra_id AS i_id, any(infra_pod_id) AS i_pod, count() AS i_points,
			uniqExact`+infraStream+` AS i_series`+p.where+` GROUP BY infra_id`, p.params, func(r infraRow) error {
			if !(p.pods && skip[r.ID]) {
				out = append(out, ports.InfraLoad{ID: r.ID, PodID: r.Pod, Points: r.Points, Series: r.Series})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b ports.InfraLoad) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (s *Store) ScanInfra(ctx context.Context, ownerID string, sc ports.InfraScan, visit func(infra.Point) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	parts, skip := scanParts(ownerID, sc)
	for _, p := range parts {
		if err := s.scanCompact(ctx, infraScanSelect+p.where+" ORDER BY "+infraStream+", ts", p.params, func(pt infra.Point) error {
			if p.pods && skip[pt.Class.Resource.ID] {
				return nil
			}
			return visit(pt)
		}); err != nil {
			return err
		}
	}
	return nil
}

var infraKeys = infra.StreamLabels()

// infraScanSelect keeps only the labels that distinguish streams. Times travel
// as seconds and nanoseconds so that float64 decoding stays exact.
var infraScanSelect = func() string {
	cols := []string{"infra_id", "infra_pod_id", "infra_kind", "infra_scope", "infra_namespace", "infra_name", "infra_instance",
		"infra_labels['" + infra.LabelWorkloadKind + "']", "body", "metric_type", "temporality", "is_monotonic", "unit", "point_state",
		"intDiv(toUnixTimestamp64Nano(start_ts), 1000000000)", "toUnixTimestamp64Nano(start_ts) % 1000000000",
		"intDiv(toUnixTimestamp64Nano(ts), 1000000000)", "toUnixTimestamp64Nano(ts) % 1000000000", "metric_value"}
	for _, k := range infraKeys {
		cols = append(cols, "infra_labels['"+k+"']")
	}
	return "SELECT " + strings.Join(cols, ", ")
}()

// scanCompact decodes positional rows, which cost less than objects near the
// point limit. Points of one stream share their labels, which are read-only.
func (s *Store) scanCompact(ctx context.Context, query string, params map[string]string, visit func(infra.Point) error) error {
	resp, err := s.post(ctx, query+" FORMAT JSONCompactEachRow", params, apmSettings, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if readErr != nil {
			return readErr
		}
		return fmt.Errorf("clickhouse status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	const fixed = 19
	dec := json.NewDecoder(resp.Body)
	row := make([]any, 0, fixed+len(infraKeys))
	var class infra.Class
	metric, first := "", true
	dims := make([]string, len(infraKeys))
	for {
		row = row[:0]
		if err := dec.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				return ctx.Err()
			}
			return fmt.Errorf("clickhouse result: %w", err)
		}
		if len(row) != fixed+len(infraKeys) {
			return errors.New("clickhouse failed while sending the result")
		}
		str := func(i int) string { v, _ := row[i].(string); return v }
		mono, ok := row[11].(bool)
		var tm [4]int64
		for i := range tm {
			f, isNum := row[14+i].(float64)
			tm[i], ok = int64(f), ok && isNum
		}
		if !ok || str(0) == "" {
			return errors.New("clickhouse returned an unexpected row")
		}
		same := !first && class.Resource.ID == str(0) && class.Instance == str(6) && metric == str(8)
		for i := range infraKeys {
			same = same && dims[i] == str(fixed+i)
		}
		if !same {
			first, metric = false, str(8)
			class = infra.Class{PodID: str(1), Instance: str(6), Labels: map[string]string{}, Resource: infra.Resource{
				ID: str(0), Kind: infra.Kind(str(2)), Scope: str(3), Namespace: str(4), Name: str(5), WorkloadKind: str(7)}}
			for i, k := range infraKeys {
				if dims[i] = str(fixed + i); dims[i] != "" {
					class.Labels[k] = dims[i]
				}
			}
		}
		pt := infra.Point{Class: class, Metric: metric, Type: str(9), Temporality: str(10), Monotonic: mono, Unit: str(12),
			Time: time.Unix(tm[2], tm[3]).UTC()}
		if tm[0] != 0 || tm[1] != 0 {
			pt.Start = time.Unix(tm[0], tm[1]).UTC()
		}
		v, has := row[18].(float64)
		pt.Value, pt.Invalid = v, !has || str(13) == string(apm.PointInvalid)
		if err := visit(pt); err != nil {
			return err
		}
	}
}
