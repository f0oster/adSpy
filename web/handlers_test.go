package web

import (
	"net/http/httptest"
	"testing"
)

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
