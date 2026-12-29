package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

type infraMeasure struct {
	Status     string   `json:"status"`
	Value      *float64 `json:"value"`
	Unit       string   `json:"unit"`
	Reason     string   `json:"reason"`
	Label      string   `json:"label,omitempty"`
	ObservedAt *string  `json:"observedAt"`
	LastValue  *float64 `json:"lastValue"`
}

type infraMeasures map[string]infraMeasure

type infraResource struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	WorkloadKind string `json:"workloadKind"`
	Scope        string `json:"scope"`
	Namespace    string `json:"namespace"`
	Name         string `json:"name"`
}

type infraItem struct {
	infraResource
	LastSampleAt string        `json:"lastSampleAt"`
	Freshness    string        `json:"freshness"`
	Summary      infraMeasures `json:"summary"`
}

type infraList struct {
	From       string      `json:"from"`
	To         string      `json:"to"`
	Items      []infraItem `json:"items"`
	NextCursor string      `json:"nextCursor,omitempty"`
}

type infraBreakdown struct {
	Dimension string        `json:"dimension"`
	Name      string        `json:"name"`
	Current   infraMeasures `json:"current"`
}

type infraPoint struct {
	At     string   `json:"at"`
	Status string   `json:"status"`
	Value  *float64 `json:"value"`
	Reason string   `json:"reason"`
}

type infraSeries struct {
	Metric string       `json:"metric"`
	Unit   string       `json:"unit"`
	Points []infraPoint `json:"points"`
}

type infraEvent struct {
	At         string `json:"at"`
	Type       string `json:"type"`
	ResourceID string `json:"resourceId"`
	Instance   string `json:"instance"`
}

type infraDetail struct {
	From              string           `json:"from"`
	To                string           `json:"to"`
	Step              int              `json:"step"`
	LastSampleAt      string           `json:"lastSampleAt"`
	Freshness         string           `json:"freshness"`
	Resource          infraResource    `json:"resource"`
	Parent            *infraResource   `json:"parent"`
	Current           infraMeasures    `json:"current"`
	Breakdowns        []infraBreakdown `json:"breakdowns"`
	Series            []infraSeries    `json:"series"`
	Children          []infraItem      `json:"children"`
	ChildrenTruncated bool             `json:"childrenTruncated"`
	Events            []infraEvent     `json:"events"`
	EventsTruncated   bool             `json:"eventsTruncated"`
}

func infraNumber(m infra.Measurement) *float64 {
	if m.Status == infra.OK || m.Status == infra.Partial {
		return &m.Value
	}
	return nil
}

func toInfraMeasures(in map[string]infra.Measurement) infraMeasures {
	out := infraMeasures{}
	for k, m := range in {
		v := infraMeasure{Status: string(m.Status), Value: infraNumber(m), Unit: m.Unit, Reason: m.Reason, Label: m.Label, LastValue: m.LastValue}
		if !m.ObservedAt.IsZero() {
			at := formatTime(m.ObservedAt)
			v.ObservedAt = &at
		}
		out[k] = v
	}
	return out
}

func toInfraResource(r infra.Resource) infraResource {
	return infraResource{r.ID, string(r.Kind), r.WorkloadKind, r.Scope, r.Namespace, r.Name}
}

func freshness(fresh bool) string {
	if fresh {
		return "fresh"
	}
	return "stale"
}

func toInfraItems(in []usecases.InfraItem) []infraItem {
	out := make([]infraItem, 0, len(in))
	for _, i := range in {
		out = append(out, infraItem{toInfraResource(i.Resource), formatTime(i.Last), freshness(i.Fresh), toInfraMeasures(i.Summary)})
	}
	return out
}

// handleInfra takes the owner from authentication only.
func (s *Server) handleInfra(w stdhttp.ResponseWriter, r *stdhttp.Request,
	query func(context.Context, string, url.Values, usecases.APMRange) (any, error)) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	from, e1 := time.Parse(time.RFC3339Nano, q.Get("from"))
	to, e2 := time.Parse(time.RFC3339Nano, q.Get("to"))
	if err != nil || e1 != nil || e2 != nil {
		writeInfraError(w, usecases.ErrInfraInvalid)
		return
	}
	body, err := query(r.Context(), owner, q, usecases.APMRange{From: from.UTC(), To: to.UTC()})
	if err != nil {
		writeInfraError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, body)
}

func (s *Server) handleInfraList(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleInfra(w, r, func(ctx context.Context, owner string, q url.Values, span usecases.APMRange) (any, error) {
		res, err := s.infra.List(ctx, owner, usecases.InfraListRequest{Range: span, Kind: infra.Kind(q.Get("kind")),
			Scope: q.Get("scope"), Namespace: q.Get("namespace"), Cursor: q.Get("cursor")})
		if err != nil {
			return nil, err
		}
		return infraList{formatTime(span.From), formatTime(span.To), toInfraItems(res.Items), res.NextCursor}, nil
	})
}

func (s *Server) handleInfraDetail(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleInfra(w, r, func(ctx context.Context, owner string, q url.Values, span usecases.APMRange) (any, error) {
		var step time.Duration
		if raw := q.Get("step"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || n <= 0 {
				return nil, usecases.ErrInfraInvalid
			}
			step = time.Duration(n) * time.Second
		}
		d, err := s.infra.Detail(ctx, owner, r.PathValue("id"), span, step)
		if err != nil {
			return nil, err
		}
		out := infraDetail{From: formatTime(span.From), To: formatTime(span.To), Step: int(d.Step / time.Second),
			LastSampleAt: formatTime(d.Last), Freshness: freshness(d.Fresh), Resource: toInfraResource(d.Resource),
			Current: toInfraMeasures(d.Result.Current), Breakdowns: []infraBreakdown{}, Series: []infraSeries{},
			Children: toInfraItems(d.Children), ChildrenTruncated: d.ChildrenTruncated, Events: []infraEvent{}, EventsTruncated: d.EventsTruncated}
		if d.Parent != nil {
			p := toInfraResource(*d.Parent)
			out.Parent = &p
		}
		for _, b := range d.Result.Breakdowns {
			out.Breakdowns = append(out.Breakdowns, infraBreakdown{b.Dimension, b.Name, toInfraMeasures(b.Current)})
		}
		for _, sr := range d.Result.Series {
			o := infraSeries{sr.Metric, sr.Unit, make([]infraPoint, 0, len(sr.Points))}
			for i, m := range sr.Points {
				o.Points = append(o.Points, infraPoint{formatTime(sr.At[i]), string(m.Status), infraNumber(m), m.Reason})
			}
			out.Series = append(out.Series, o)
		}
		for _, e := range d.Result.Events {
			out.Events = append(out.Events, infraEvent{formatTime(e.At), e.Type, e.ResourceID, e.Instance})
		}
		return out, nil
	})
}

func writeInfraError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecases.ErrInfraInvalid):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid infrastructure query", nil)
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "resource not found", nil)
	case errors.Is(err, usecases.ErrInfraTooBroad):
		writeError(w, stdhttp.StatusUnprocessableEntity, codeQueryTooBroad, "query too broad, narrow the window or selection", nil)
	case errors.Is(err, usecases.ErrInfraBusy):
		writeError(w, stdhttp.StatusTooManyRequests, codeRateLimited, "too many infrastructure queries in flight", nil)
	default:
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "infrastructure query unavailable", nil)
	}
}
