package compare

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// unsearchableDir creates root/sub/file.txt and then takes the execute
// bit off sub: its names can still be listed, but nothing in it can be
// stat'ed.
func unsearchableDir(t *testing.T, root string) {
	t.Helper()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sub, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })
}

// TestWalkReportsAnUnstatablePathAsErrored used to panic (both sides
// unreadable) or to claim the file was missing (one side unreadable).
func TestWalkReportsAnUnstatablePathAsErrored(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can stat inside a directory without its execute bit")
	}
	for _, bothSides := range []bool{true, false} {
		a, b := t.TempDir(), t.TempDir()
		unsearchableDir(t, a)
		if bothSides {
			unsearchableDir(t, b)
		} else {
			if err := os.Mkdir(filepath.Join(b, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(b, "sub", "file.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		entries, stats, err := Walk(context.Background(), a, b, ModeQuick, nil, nil)
		if err != nil {
			t.Fatalf("Walk: %v", err)
		}
		if len(entries) != 1 || entries[0].Verdict != Errored || entries[0].Err == nil || stats.Errored != 1 {
			t.Errorf("both sides unreadable = %v: got %+v, want one Errored entry", bothSides, entries)
		}
	}
}

// TestWalkSkipsAPathGoneFromBothSides covers files deleted between
// listing a directory and looking at its entries.
func TestWalkSkipsAPathGoneFromBothSides(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		for _, name := range []string{"1-kept", "2-deleted"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Runs right after 1-kept is reported, before 2-deleted is looked at.
	deleteSecond := func(int) {
		_ = os.Remove(filepath.Join(a, "2-deleted"))
		_ = os.Remove(filepath.Join(b, "2-deleted"))
	}

	entries, _, err := Walk(context.Background(), a, b, ModeQuick, nil, deleteSecond)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if len(entries) != 1 || entries[0].RelPath != "1-kept" {
		t.Errorf("entries = %+v, want only 1-kept", entries)
	}
}
