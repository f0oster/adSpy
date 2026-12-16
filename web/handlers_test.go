package web

import (
	"net/http/httptest"
	"testing"
	"time"

	"f0oster/adspy/database/sqlcgen"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestPollerStatus(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) pgtype.Timestamptz { return pgtype.Timestamptz{Time: now.Add(-d), Valid: true} }
	never := pgtype.Timestamptz{}
	const recent, old = 5 * time.Second, 10 * time.Minute

	cases := []struct {
		name               string
		processed, highest int64
		polled, progress   pgtype.Timestamptz
		status, reason     string
	}{
		{"never polled", 0, 0, never, never, "unknown", ""},
		{"full sync started", 0, 500, ago(recent), ago(recent), "syncing", ""},
		{"long full sync, still storing", 0, 500, ago(old), ago(recent), "syncing", ""},
		{"full sync stuck", 0, 500, ago(recent), ago(old), "stalled", "no_progress"},
		{"caught up", 500, 500, ago(recent), ago(recent), "ok", ""},
		{"catching up", 400, 500, ago(recent), ago(recent), "ok", ""},
		{"long catch-up, still storing", 400, 500, ago(old), ago(recent), "ok", ""},
		{"polling but storing nothing", 400, 500, ago(recent), ago(old), "stalled", "no_progress"},
		{"USN went backwards", 500, 400, ago(recent), ago(recent), "stalled", "usn_behind"},
		{"silent", 500, 500, ago(old), ago(old), "stale", ""},
		{"silent during a full sync", 0, 500, ago(old), ago(old), "stale", ""},
	}
	for _, c := range cases {
		status, reason := pollerStatus(sqlcgen.GetPollerHealthRow{
			LastProcessedUsn: c.processed, HighestUsn: c.highest, LastPollAt: c.polled, ProgressAt: c.progress,
		}, now, 2*time.Minute)
		if status != c.status || reason != c.reason {
			t.Errorf("%s: got %q %q, want %q %q", c.name, status, reason, c.status, c.reason)
		}
	}
}

func TestVersionParam(t *testing.T) {
	cases := []struct {
		query string
		want  int64
		valid bool
		fails bool
	}{
		{"", 0, false, false},
		{"before=42", 42, true, false},
		{"before=4294967296", 4294967296, true, false},
		{"before=abc", 0, false, true},
		{"before=99999999999999999999", 0, false, true},
	}
	for _, c := range cases {
		got, err := versionParam(httptest.NewRequest("GET", "/api/changes?"+c.query, nil), "before")
		if got.Int64 != c.want || got.Valid != c.valid || (err != nil) != c.fails {
			t.Errorf("%q: got %+v, %v", c.query, got, err)
		}
	}
}

func TestPageParams(t *testing.T) {
	cases := []struct {
		query               string
		wantLimit, wantOffs int32
	}{
		{"", 50, 0},
		{"limit=10&offset=20", 10, 20},
		{"limit=200", 200, 0},
		{"limit=201", 50, 0}, // over the maximum
		{"limit=0", 50, 0},   // not positive
		{"limit=-5", 50, 0},
		{"limit=abc&offset=abc", 50, 0},
		{"offset=-1", 50, 0},
		{"offset=2147483647", 50, 2147483647},
		// Too large for 32 bits: ignored, not wrapped around to another number.
		{"offset=2147483648", 50, 0},
		{"offset=4294967296", 50, 0},
		{"limit=4294967306", 50, 0},
		{"offset=99999999999999999999", 50, 0},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/api/objects?"+c.query, nil)
		limit, offset := pageParams(r, 50, 200)
		if limit != c.wantLimit || offset != c.wantOffs {
			t.Errorf("%q: limit %d offset %d, want %d and %d", c.query, limit, offset, c.wantLimit, c.wantOffs)
		}
	}
}
