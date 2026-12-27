package apikey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// openUnlocked is one running breakthrough instance's view of the store.
func openUnlocked(t *testing.T, path, passphrase string) *Session {
	t.Helper()
	s, err := OpenSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Unlock(passphrase); err != nil {
		t.Fatal(err)
	}
	return s
}

func wantKey(t *testing.T, path, passphrase, provider, want string) {
	t.Helper()
	got, err := openUnlocked(t, path, passphrase).Get(provider)
	if err != nil || got != want {
		t.Errorf("Get(%q) = %q, %v, want %q", provider, got, err, want)
	}
}

func TestSetKeepsAKeyAnotherInstanceStored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apikeys.json")
	if err := openUnlocked(t, path, "pw").Set("gemini", "G"); err != nil {
		t.Fatal(err)
	}
	a, b := openUnlocked(t, path, "pw"), openUnlocked(t, path, "pw")
	if err := a.Set("anthropic", "A"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("openai", "B"); err != nil {
		t.Fatal(err)
	}
	wantKey(t, path, "pw", "gemini", "G")
	wantKey(t, path, "pw", "anthropic", "A")
	wantKey(t, path, "pw", "openai", "B")
}

// TestSetRefusesAStoreAnotherInstanceSetUp: both instances started with
// no store at all, so each derived its key from a salt of its own. The
// second one must not replace the first one's file; unlocking again picks
// up the salt that is really in use.
func TestSetRefusesAStoreAnotherInstanceSetUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apikeys.json")
	a, b := openUnlocked(t, path, "pw"), openUnlocked(t, path, "pw")
	if err := a.Set("anthropic", "A"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("openai", "B"); !errors.Is(err, ErrStoreChanged) {
		t.Fatalf("err = %v, want ErrStoreChanged", err)
	}
	if b.IsUnlocked() {
		t.Error("still unlocked with a key that no longer fits the store")
	}
	wantKey(t, path, "pw", "anthropic", "A")

	if err := b.Unlock("pw"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("openai", "B"); err != nil {
		t.Fatal(err)
	}
	wantKey(t, path, "pw", "anthropic", "A")
	wantKey(t, path, "pw", "openai", "B")
}

func TestSetNeverOverwritesABrokenStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apikeys.json")
	s := openUnlocked(t, path, "pw")
	if err := os.WriteFile(path, []byte(`{"versi`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("openai", "B"); err == nil {
		t.Error("Set succeeded on top of a store it couldn't read")
	}
	if got, _ := os.ReadFile(path); string(got) != `{"versi` {
		t.Errorf("store = %q, want it left alone", got)
	}
}
