package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAcceptsYesAndNo(t *testing.T) {
	for value, want := range map[string]bool{"yes": true, "no": false, "Yes": true, "NO": false, "true": true, "0": false} {
		path := filepath.Join(t.TempDir(), "user")
		writeFile(t, path, "show_hidden = "+value+"\ntrash_confirm = "+value+"\n")
		s, warnings := Load(filepath.Join(t.TempDir(), "none"), path)
		if len(warnings) != 0 {
			t.Errorf("%q: warnings = %v, want none", value, warnings)
		}
		if s.ShowHidden != want || s.TrashConfirm != want {
			t.Errorf("%q: ShowHidden = %v, TrashConfirm = %v, want %v", value, s.ShowHidden, s.TrashConfirm, want)
		}
	}
}

// TestSetKeyWinsOverADuplicateLine: the last assignment in the file is
// the one that counts, so changing an earlier one had no effect at all.
func TestSetKeyWinsOverADuplicateLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user")
	writeFile(t, path, "color_scheme = a\n# note\nshow_hidden = true\ncolor_scheme = b\nsize_bytes = true\n")
	if err := SetKey(path, "color_scheme", "c"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "# note\nshow_hidden = true\ncolor_scheme = c\nsize_bytes = true\n"; string(got) != want {
		t.Errorf("file = %q, want %q", got, want)
	}
}

func TestSetKeyKeepsASymlinkedConfigAndItsMode(t *testing.T) {
	target := filepath.Join(t.TempDir(), "dotfiles-config")
	writeFile(t, target, "show_hidden = true\n")
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(link, "show_hidden", "false"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("mode = %v, %v, want the config to still be a symlink", info.Mode(), err)
	}
	if got, _ := os.ReadFile(target); !strings.Contains(string(got), "show_hidden = false") {
		t.Errorf("target = %q, want the change written there", got)
	}
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o640 {
		t.Errorf("target mode = %v, want 0640 kept", info.Mode())
	}
}

// TestRetiredRsyncDeleteKeyIsStillAccepted: earlier versions wrote it into
// every config file Rsync was used with, which must not become an error.
func TestRetiredRsyncDeleteKeyIsStillAccepted(t *testing.T) {
	var s Settings
	if err := s.apply("rsync_delete", "true"); err != nil {
		t.Error(err)
	}
}
