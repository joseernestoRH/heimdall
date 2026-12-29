package apm

import (
	"strconv"
	"testing"
)

func TestEndpointOf(t *testing.T) {
	cases := []struct {
		name   string
		metric string
		attrs  map[string]string
		want   Endpoint
	}{
		{"stable http", "http.server.request.duration", map[string]string{"http.request.method": "GET", "http.route": "/a"}, Endpoint{"http", "GET", "/a"}},
		{"old http", "http.server.duration", map[string]string{"http.method": "POST", "http.route": "/b"}, Endpoint{"http", "POST", "/b"}},
		{"no route", "http.server.request.duration", map[string]string{"http.request.method": "GET"}, Endpoint{"http", "GET", UnmatchedRoute}},
		{"old rpc", "rpc.server.duration", map[string]string{"rpc.service": "shop.Cart", "rpc.method": "Add"}, Endpoint{"rpc", "Add", "shop.Cart"}},
		{"stable rpc", "rpc.server.call.duration", map[string]string{"rpc.method": "shop.Cart/Add"}, Endpoint{"rpc", "Add", "shop.Cart"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := EndpointOf(Series{Metric: tc.metric, Attributes: tc.attrs}); got != tc.want {
				t.Fatalf("endpoint=%#v want %#v", got, tc.want)
			}
		})
	}
}

func TestClassifyError(t *testing.T) {
	const http, rpc = "http.server.request.duration", "rpc.server.duration"
	cases := []struct {
		name   string
		metric string
		attrs  map[string]string
		want   outcome
	}{
		{"2xx", http, map[string]string{"http.response.status_code": "200"}, outcomeOK},
		{"4xx is not an error", http, map[string]string{"http.response.status_code": "404"}, outcomeOK},
		{"5xx", http, map[string]string{"http.response.status_code": "503"}, outcomeError},
		{"old 5xx", "http.server.duration", map[string]string{"http.status_code": "500"}, outcomeError},
		{"missing", http, nil, outcomeMissing},
		{"not a status", http, map[string]string{"http.response.status_code": "abc"}, outcomeMissing},
		{"grpc ok", rpc, map[string]string{"rpc.grpc.status_code": "0"}, outcomeOK},
		{"grpc not found", rpc, map[string]string{"rpc.grpc.status_code": "5"}, outcomeOK},
		{"grpc unavailable number", rpc, map[string]string{"rpc.grpc.status_code": "14"}, outcomeError},
		{"grpc internal name", "rpc.server.call.duration", map[string]string{"rpc.response.status_code": "INTERNAL"}, outcomeError},
		{"grpc deadline", "rpc.server.call.duration", map[string]string{"rpc.response.status_code": "DEADLINE_EXCEEDED"}, outcomeError},
		{"grpc missing", rpc, nil, outcomeMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classify(Series{Metric: tc.metric, Attributes: tc.attrs}); got != tc.want {
				t.Fatalf("outcome=%d want %d", got, tc.want)
			}
		})
	}
}

var grpcStatusKeys = []string{"rpc.status_code", "rpc.response.status_code", "rpc.grpc.status_code"}

// FR-003: every gRPC status means the same under the stable and the older keys.
func TestClassifyGRPCStatusUnderEveryKey(t *testing.T) {
	statuses := []struct {
		name string
		want outcome
	}{
		{"OK", outcomeOK}, {"CANCELLED", outcomeOK}, {"UNKNOWN", outcomeError}, {"INVALID_ARGUMENT", outcomeOK},
		{"DEADLINE_EXCEEDED", outcomeError}, {"NOT_FOUND", outcomeOK}, {"ALREADY_EXISTS", outcomeOK},
		{"PERMISSION_DENIED", outcomeOK}, {"RESOURCE_EXHAUSTED", outcomeOK}, {"FAILED_PRECONDITION", outcomeOK},
		{"ABORTED", outcomeOK}, {"OUT_OF_RANGE", outcomeOK}, {"UNIMPLEMENTED", outcomeError}, {"INTERNAL", outcomeError},
		{"UNAVAILABLE", outcomeError}, {"DATA_LOSS", outcomeError}, {"UNAUTHENTICATED", outcomeOK},
	}
	for _, metric := range []string{"rpc.server.call.duration", "rpc.server.duration"} {
		for _, key := range grpcStatusKeys {
			for n, status := range statuses {
				for _, code := range []string{status.name, strconv.Itoa(n)} {
					got := classify(Series{Metric: metric, Attributes: map[string]string{"rpc.system.name": "grpc", key: code}})
					if got != status.want {
						t.Errorf("%s %s=%s: outcome=%d want %d", metric, key, code, got, status.want)
					}
				}
			}
			for _, code := range []string{"", "-1", "17", "-32602", "SOMETHING_ELSE"} {
				if got := classify(Series{Metric: metric, Attributes: map[string]string{key: code}}); got != outcomeMissing {
					t.Errorf("%s %s=%q: outcome=%d want missing", metric, key, code, got)
				}
			}
		}
	}
}

func TestClassifyGRPCPrefersTheNewestKey(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		want  outcome
	}{
		{"stable over pre-stable", map[string]string{"rpc.status_code": "OK", "rpc.response.status_code": "INTERNAL"}, outcomeOK},
		{"stable over legacy", map[string]string{"rpc.status_code": "UNAVAILABLE", "rpc.grpc.status_code": "0"}, outcomeError},
		{"pre-stable over legacy", map[string]string{"rpc.response.status_code": "INTERNAL", "rpc.grpc.status_code": "0"}, outcomeError},
		{"empty stable falls back", map[string]string{"rpc.status_code": "", "rpc.grpc.status_code": "14"}, outcomeError},
		{"http key is not a grpc status", map[string]string{"http.response.status_code": "500"}, outcomeMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classify(Series{Metric: "rpc.server.call.duration", Attributes: tc.attrs}); got != tc.want {
				t.Fatalf("outcome=%d want %d", got, tc.want)
			}
		})
	}
}

func TestAccumulatorCountsStableGRPCErrors(t *testing.T) {
	rpc := func(id, code string) Series {
		s := series(id, "")
		s.Metric = "rpc.server.call.duration"
		s.Attributes = map[string]string{"rpc.system.name": "grpc", "rpc.method": "shop.Cart/Add", "rpc.status_code": code}
		return s
	}
	got := summaryOf([]Series{rpc("ok", "OK"), rpc("down", "UNAVAILABLE"), rpc("gone", "NOT_FOUND")},
		point("ok", Delta, 0, 30, 6, 0, 0, 0, 0),
		point("down", Delta, 0, 30, 3, 0, 0, 0, 0),
		point("gone", Delta, 0, 30, 1, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 10, "")
	want(t, "errors", got.Errors, StatusOK, 3, "")
	want(t, "errorRatio", got.ErrorRatio, StatusOK, 0.3, "")
}
