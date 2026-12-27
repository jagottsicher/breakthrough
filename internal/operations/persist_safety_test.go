package operations

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// TestSaveReplacesTheFileInsteadOfRewritingIt: a second hard link to the
// old file still holds the complete old history afterward, which is only
// true if nothing ever truncates the file in place.
func TestSaveReplacesTheFileInsteadOfRewritingIt(t *testing.T) {
	dir := t.TempDir()
	path, old := filepath.Join(dir, "operations.json"), filepath.Join(dir, "old.json")
	tracker := NewTrackerWithPersistence(path)
	tracker.Finish(tracker.Start("paste", "a", "b"), OutcomeSucceeded, 1, 0, 0, nil)
	if err := os.Link(path, old); err != nil {
		t.Skipf("hard links: %v", err)
	}
	tracker.Finish(tracker.Start("paste", "c", "d"), OutcomeSucceeded, 1, 0, 0, nil)

	if got := len(NewTrackerWithPersistence(old).List()); got != 1 {
		t.Errorf("old file holds %d operations, want 1", got)
	}
	if got := len(NewTrackerWithPersistence(path).List()); got != 2 {
		t.Errorf("new file holds %d operations, want 2", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("directory holds %d entries, want no temporary left behind", len(entries))
	}
}

// TestConcurrentFinishesAreAllPersisted: whichever save lands last must
// carry every finished operation, not an older snapshot.
func TestConcurrentFinishesAreAllPersisted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operations.json")
	const jobs = 50
	for round := 0; round < 5; round++ {
		_ = os.Remove(path)
		tracker := NewTrackerWithPersistence(path)
		var wg sync.WaitGroup
		for i := 0; i < jobs; i++ {
			id := tracker.Start("paste", "a", "b")
			wg.Add(1)
			go func() {
				defer wg.Done()
				tracker.Finish(id, OutcomeSucceeded, 1, 0, 0, nil)
			}()
		}
		wg.Wait()
		if got := len(NewTrackerWithPersistence(path).List()); got != jobs {
			t.Fatalf("round %d: %d operations persisted, want %d", round, got, jobs)
		}
	}
}
