package api

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Request parsing and validation, kept free of HTTP response handling.
// Every error returned here is a client error; its text is sent as-is.

const (
	defaultTreeDepth   = 1
	maxTreeDepth       = 10 // prevents excessive recursion
	logPageSize        = 100
	maxSearchBodyBytes = 1 << 20
)

func normalizePath(path string) string {
	// Ensure path starts with /
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	// Remove trailing slash unless it's the root path
	if path != "/" && strings.HasSuffix(path, "/") {
		path = path[:len(path)-1]
	}

	return path
}

// parseFileTreeQuery reads ?path= (default "/") and ?depth= (default 1,
// capped at maxTreeDepth).
func parseFileTreeQuery(q url.Values) (string, int, error) {
	path := q.Get("path")
	if path == "" {
		path = "/"
	} else {
		path = normalizePath(path)
	}

	depth := defaultTreeDepth
	if depthStr := q.Get("depth"); depthStr != "" {
		d, err := strconv.Atoi(depthStr)
		if err != nil || d <= 0 {
			return "", 0, errors.New("depth must be a positive integer")
		}
		depth = d
	}
	if depth > maxTreeDepth {
		depth = maxTreeDepth
	}
	return path, depth, nil
}

// parseLogPageQuery reads the required ?file= and optional RFC 3339 ?before=
// (default now).
func parseLogPageQuery(q url.Values) (string, time.Time, error) {
	filePath := q.Get("file")
	if filePath == "" {
		return "", time.Time{}, errors.New("file parameter required")
	}

	before := time.Now()
	if beforeStr := q.Get("before"); beforeStr != "" {
		var err error
		before, err = time.Parse(time.RFC3339, beforeStr)
		if err != nil {
			return "", time.Time{}, errors.New("invalid before time")
		}
	}
	return filePath, before, nil
}

// parseTimeRangeQuery reads RFC 3339 ?start= and ?end=. Missing bounds
// default to the Unix epoch and one minute after now.
func parseTimeRangeQuery(q url.Values, now time.Time) (time.Time, time.Time, error) {
	startTime := time.Unix(0, 0).UTC()
	endTime := now.Add(time.Minute)
	var err error
	if startStr := q.Get("start"); startStr != "" {
		startTime, err = time.Parse(time.RFC3339, startStr)
		if err != nil {
			return time.Time{}, time.Time{}, errors.New("invalid start time")
		}
	}
	if endStr := q.Get("end"); endStr != "" {
		endTime, err = time.Parse(time.RFC3339, endStr)
		if err != nil {
			return time.Time{}, time.Time{}, errors.New("invalid end time")
		}
	}
	if endTime.Before(startTime) {
		return time.Time{}, time.Time{}, errors.New("end must not precede start")
	}
	return startTime, endTime, nil
}

// searchRequest is the JSON body of POST /api/logs/search.
type searchRequest struct {
	Query     string    `json:"query"`
	Files     []string  `json:"files"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
}

// normalize validates the search and fills default time bounds.
func (req *searchRequest) normalize(now time.Time) error {
	if strings.TrimSpace(req.Query) == "" {
		return errors.New("query must not be empty")
	}
	if req.StartTime.IsZero() {
		req.StartTime = time.Unix(0, 0).UTC()
	}
	if req.EndTime.IsZero() {
		req.EndTime = now.Add(time.Minute)
	}
	if req.EndTime.Before(req.StartTime) {
		return errors.New("end_time must not precede start_time")
	}
	return nil
}
