package checkcursor_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/checkcursor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

var (
	from = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	to   = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	at   = time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
)

func valid() checkcursor.Cursor {
	return checkcursor.Cursor{
		MonitorID: "m1",
		From:      from,
		To:        to,
		SortKey:   checkcursor.SortKey(at, check.StableID("m1", at)),
	}
}

func TestRoundTripAndMatches(t *testing.T) {
	raw := checkcursor.Encode(valid())
	got, err := checkcursor.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.MonitorID != "m1" || !got.From.Equal(from) || !got.To.Equal(to) || got.SortKey != valid().SortKey {
		t.Fatalf("got=%+v", got)
	}
	if !got.Matches("m1", from, to, false) {
		t.Fatal("should match its own query")
	}
	if got.Matches("m2", from, to, false) {
		t.Fatal("must not match another monitor")
	}
	if got.Matches("m1", from.Add(time.Second), to, false) || got.Matches("m1", from, to.Add(time.Nanosecond), false) {
		t.Fatal("must not match a different range")
	}
	if got.Matches("m1", from, to, true) {
		t.Fatal("descending cursor must not resume an ascending query")
	}
}

func TestAscendingRoundTrip(t *testing.T) {
	c := valid()
	c.Ascending = true
	got, err := checkcursor.Decode(checkcursor.Encode(c))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ascending || !got.Matches("m1", from, to, true) || got.Matches("m1", from, to, false) {
		t.Fatalf("got=%+v", got)
	}
}

func encodeRaw(json string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(json))
}

func TestDecodeRejects(t *testing.T) {
	sk := valid().SortKey
	otherSK := checkcursor.SortKey(at, check.StableID("m2", at))
	outside := time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	outsideSK := checkcursor.SortKey(outside, check.StableID("m1", outside))
	cases := map[string]string{
		"empty":            "",
		"too long":         strings.Repeat("a", checkcursor.MaxEncodedLen+1),
		"not base64":       "%%%",
		"not json":         encodeRaw("nope"),
		"unknown field":    encodeRaw(`{"v":1,"m":"m1","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + sk + `","x":1}`),
		"wrong version":    encodeRaw(`{"v":2,"m":"m1","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + sk + `"}`),
		"missing monitor":  encodeRaw(`{"v":1,"m":"","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + sk + `"}`),
		"bad from":         encodeRaw(`{"v":1,"m":"m1","f":"yesterday","t":"2026-12-14T12:00:00.000000000Z","k":"` + sk + `"}`),
		"from after to":    encodeRaw(`{"v":1,"m":"m1","f":"2026-12-14T13:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + sk + `"}`),
		"malformed sk":     encodeRaw(`{"v":1,"m":"m1","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"garbage"}`),
		"sk other monitor": encodeRaw(`{"v":1,"m":"m1","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + otherSK + `"}`),
		"sk outside range": encodeRaw(`{"v":1,"m":"m1","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + outsideSK + `"}`),
		"trailing data":    encodeRaw(`{"v":1,"m":"m1","f":"2026-12-14T10:00:00.000000000Z","t":"2026-12-14T12:00:00.000000000Z","k":"` + sk + `"}{}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := checkcursor.Decode(raw); !errors.Is(err, checkcursor.ErrInvalid) {
				t.Fatalf("err=%v want ErrInvalid", err)
			}
		})
	}
}
