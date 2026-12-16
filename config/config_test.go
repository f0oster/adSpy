package config

import (
	"testing"
	"time"
)

func TestWebListenAddr(t *testing.T) {
	t.Setenv("WEB_LISTEN_ADDR", "")
	if got := LoadEnvConfig("no-such-file").WebListenAddr; got != "127.0.0.1:8080" {
		t.Errorf("default is %q, want this machine only", got)
	}
	t.Setenv("WEB_LISTEN_ADDR", ":9090")
	if got := LoadEnvConfig("no-such-file").WebListenAddr; got != ":9090" {
		t.Errorf("got %q, want :9090", got)
	}
}

func TestParseDurationOrOff(t *testing.T) {
	cases := []struct {
		value string
		want  time.Duration
		fails bool
	}{
		{"", 15 * time.Minute, false},
		{"0", 0, false},
		{"0s", 0, false},
		{"6h", 6 * time.Hour, false},
		{"-1m", 15 * time.Minute, true},
		{"soon", 15 * time.Minute, true},
		{"15", 15 * time.Minute, true}, // no unit
	}
	for _, c := range cases {
		failed := false
		got := parseDurationOrOff("X", c.value, 15*time.Minute, func(string, ...any) { failed = true })
		if got != c.want || failed != c.fails {
			t.Errorf("%q: got %v (failed %v), want %v (failed %v)", c.value, got, failed, c.want, c.fails)
		}
	}
}
