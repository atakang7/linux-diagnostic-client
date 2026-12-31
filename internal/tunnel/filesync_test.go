package tunnel

import (
	"sort"
	"testing"
	"time"

	"diagnostic-client/pkg/models"
)

func TestDiffFiles(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	current := map[string]models.FileNode{
		"/a": {Path: "/a", Size: 1, ModTime: t0},
		"/b": {Path: "/b", Size: 1, ModTime: t0},
		"/c": {Path: "/c", Size: 1, ModTime: t0},
	}
	incoming := []models.FileNode{
		{Path: "/a", Size: 1, ModTime: t0}, // unchanged
		{Path: "/b", Size: 2, ModTime: t0}, // updated
		{Path: "/d", Size: 1, ModTime: t0}, // added
	}
	changes := diffFiles(current, incoming)
	if len(changes.added) != 1 || changes.added[0].Path != "/d" {
		t.Fatalf("added = %+v", changes.added)
	}
	if len(changes.updated) != 1 || changes.updated[0].Path != "/b" {
		t.Fatalf("updated = %+v", changes.updated)
	}
	sort.Strings(changes.deleted)
	if len(changes.deleted) != 1 || changes.deleted[0] != "/c" {
		t.Fatalf("deleted = %+v", changes.deleted)
	}
	if diffFiles(current, []models.FileNode{current["/a"], current["/b"], current["/c"]}).isEmpty() == false {
		t.Fatal("identical inventory should produce no changes")
	}
}
