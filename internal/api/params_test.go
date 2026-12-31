package api

import (
	"net/url"
	"testing"
	"time"
)

func TestParseFileTreeQuery(t *testing.T) {
	cases := []struct {
		query     string
		wantPath  string
		wantDepth int
		wantErr   bool
	}{
		{"", "/", 1, false},
		{"path=var/log/&depth=3", "/var/log", 3, false},
		{"path=/&depth=50", "/", maxTreeDepth, false},
		{"depth=0", "", 0, true},
		{"depth=abc", "", 0, true},
	}
	for _, tc := range cases {
		q, _ := url.ParseQuery(tc.query)
		path, depth, err := parseFileTreeQuery(q)
		if (err != nil) != tc.wantErr {
			t.Fatalf("%q: err = %v", tc.query, err)
		}
		if !tc.wantErr && (path != tc.wantPath || depth != tc.wantDepth) {
			t.Fatalf("%q: got %q %d", tc.query, path, depth)
		}
	}
}

func TestParseLogPageQuery(t *testing.T) {
	if _, _, err := parseLogPageQuery(url.Values{}); err == nil || err.Error() != "file parameter required" {
		t.Fatalf("missing file: %v", err)
	}
	q := url.Values{"file": {"/var/log/a.log"}, "before": {"2026-10-09T12:00:00Z"}}
	file, before, err := parseLogPageQuery(q)
	if err != nil || file != "/var/log/a.log" || !before.Equal(time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %q %v %v", file, before, err)
	}
	q.Set("before", "nope")
	if _, _, err := parseLogPageQuery(q); err == nil || err.Error() != "invalid before time" {
		t.Fatalf("bad before: %v", err)
	}
}

func TestParseTimeRangeQuery(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	start, end, err := parseTimeRangeQuery(url.Values{}, now)
	if err != nil || !start.Equal(time.Unix(0, 0)) || !end.Equal(now.Add(time.Minute)) {
		t.Fatalf("defaults: %v %v %v", start, end, err)
	}
	for query, want := range map[string]string{
		"start=x": "invalid start time",
		"end=x":   "invalid end time",
		"start=2026-10-09T12:00:00Z&end=2026-10-09T11:00:00Z": "end must not precede start",
	} {
		q, _ := url.ParseQuery(query)
		if _, _, err := parseTimeRangeQuery(q, now); err == nil || err.Error() != want {
			t.Fatalf("%q: got %v, want %q", query, err, want)
		}
	}
}

func TestSearchRequestNormalize(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	req := searchRequest{Query: "error"}
	if err := req.normalize(now); err != nil {
		t.Fatal(err)
	}
	if !req.StartTime.Equal(time.Unix(0, 0)) || !req.EndTime.Equal(now.Add(time.Minute)) {
		t.Fatalf("defaults not applied: %+v", req)
	}
	if err := (&searchRequest{Query: "  "}).normalize(now); err == nil {
		t.Fatal("blank query accepted")
	}
	bad := searchRequest{Query: "x", StartTime: now, EndTime: now.Add(-time.Hour)}
	if err := bad.normalize(now); err == nil || err.Error() != "end_time must not precede start_time" {
		t.Fatalf("reversed range: %v", err)
	}
}
