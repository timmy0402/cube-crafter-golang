package endpoints

import (
	"maps"
	"testing"
)

func TestParsePatternRejects(t *testing.T) {
	for _, pattern := range []string{
		"",                      // empty part
		"timer//stop",           // empty part
		"timer/{id}/",           // empty last part
		"timer/{id",             // unclosed brace
		"timer/id}",             // brace inside a literal
		"timer/a{id}",           // brace inside a literal
		"timer/{}",              // empty name
		"timer/{...}",           // empty rest name
		"timer/{id}/{id}",       // name used twice
		"reminder/{tz...}/save", // rest not last
	} {
		if _, err := parsePattern(pattern); err == nil {
			t.Errorf("parsePattern(%q) = nil error, want one", pattern)
		}
	}
}

func TestComponentRouteMatch(t *testing.T) {
	tests := []struct {
		pattern string
		id      string
		want    map[string]string // nil with ok false: no match
		ok      bool
	}{
		{"timer/{id}/stop", "timer/0a1b/stop", map[string]string{"id": "0a1b"}, true},
		{"timer/{id}/stop", "timer/0a1b/start", nil, false},
		{"timer/{id}/stop", "timer/0a1b/stop/extra", nil, false},
		{"timer/{id}/stop", "timer/0a1b", nil, false},
		{"timer/{id}/stop", "timer//stop", nil, false},
		{"timer/{id}/stop", "times/0a1b/stop", nil, false},
		{"reminder/tz", "reminder/tz", nil, true},
		{"reminder/tz", "reminder/tz/", nil, false},
		{"reminder/time/{tz...}", "reminder/time/America/New_York", map[string]string{"tz": "America/New_York"}, true},
		{"reminder/time/{tz...}", "reminder/time/UTC", map[string]string{"tz": "UTC"}, true},
		{"reminder/time/{tz...}", "reminder/time/", nil, false},
		{"reminder/time/{tz...}", "reminder/time", nil, false},
		{"alg/{mode}/{owner}/{group}/{page}/{dir}", "alg/oll/500/3/1/next",
			map[string]string{"mode": "oll", "owner": "500", "group": "3", "page": "1", "dir": "next"}, true},
	}
	for _, tt := range tests {
		parts, err := parsePattern(tt.pattern)
		if err != nil {
			t.Fatalf("parsePattern(%q): %v", tt.pattern, err)
		}
		got, ok := componentRoute{pattern: tt.pattern, parts: parts}.match(tt.id)
		if ok != tt.ok || !maps.Equal(got, tt.want) {
			t.Errorf("%q matching %q = %v, %v; want %v, %v", tt.pattern, tt.id, got, ok, tt.want, tt.ok)
		}
	}
}
