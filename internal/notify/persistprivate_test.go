package notify

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"
)

func TestPersistedMessagesArePrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "messages.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[]"), 0o644); err != nil { // as older versions left it
		t.Fatal(err)
	}
	NewWithPersistence(path).Push(LevelInfo, CategoryRsync, "x")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %04o, want 0600", got)
	}
}

// TestConcurrentPushesAllReachTheFile: the last write to disk has to be
// the newest state, not whichever goroutine happened to finish last.
func TestConcurrentPushesAllReachTheFile(t *testing.T) {
	for range 20 {
		path := filepath.Join(t.TempDir(), "messages.json")
		s := NewWithPersistence(path)
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s.Push(LevelInfo, CategoryRsync, strconv.Itoa(i))
			}()
		}
		wg.Wait()
		var want, got []uint64
		for _, m := range s.Messages() {
			want = append(want, m.ID)
		}
		for _, m := range NewWithPersistence(path).Messages() {
			got = append(got, m.ID)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("on disk = %v, in memory = %v", got, want)
		}
	}
}
