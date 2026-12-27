package ui

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jagottsicher/breakthrough/internal/fsops"
	"github.com/jagottsicher/breakthrough/internal/remotefs"
)

// brokenUploadClient accepts Create but fails every write, like a
// connection dropping or a disk filling up during the upload.
type brokenUploadClient struct{ *fakeRemoteClient }

type brokenWriteCloser struct{}

var errBrokenUpload = errors.New("connection lost")

func (brokenWriteCloser) Write([]byte) (int, error) { return 0, errBrokenUpload }
func (brokenWriteCloser) Close() error              { return nil }

func (brokenUploadClient) Create(string) (io.WriteCloser, error) { return brokenWriteCloser{}, nil }

func TestCompleteRemoteEditKeepsTheEditedCopyWhenSomethingFails(t *testing.T) {
	working := func() remotefs.Client {
		return &fakeRemoteClient{root: "/remote", entries: map[string][]fsops.Entry{"/remote": {{Name: "a.conf", Type: fsops.TypeFile}}}}
	}
	editorFailed := errors.New("exit status 1")

	for _, tc := range []struct {
		name     string
		remote   remotefs.Client
		edit     bool
		runErr   error
		wantKept bool
		wantErr  error
	}{
		{"upload fails", brokenUploadClient{&fakeRemoteClient{}}, true, nil, true, errBrokenUpload},
		{"editor fails after saving", working(), true, editorFailed, true, editorFailed},
		{"editor fails without a change", working(), false, editorFailed, false, editorFailed},
		{"nothing changed", brokenUploadClient{&fakeRemoteClient{}}, false, nil, false, nil},
		{"upload works", working(), true, nil, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRootForConnect(t)
			localPath := filepath.Join(t.TempDir(), "staged.conf")
			if err := os.WriteFile(localPath, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(localPath)
			if err != nil {
				t.Fatal(err)
			}
			if tc.edit {
				if err := os.WriteFile(localPath, []byte("my edits"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			err = r.completeRemoteEdit(tc.remote, "/remote/a.conf", localPath, before, func() { _ = os.Remove(localPath) }, tc.runErr)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
			_, statErr := os.Stat(localPath)
			if kept := statErr == nil; kept != tc.wantKept {
				t.Errorf("local copy kept = %v, want %v", kept, tc.wantKept)
			}
			if tc.wantKept && (err == nil || !strings.Contains(err.Error(), localPath)) {
				t.Errorf("err = %v, want it to name the kept copy %s", err, localPath)
			}
		})
	}
}

func TestApplyConnectResultClosesAClientNobodyWaitsForAnymore(t *testing.T) {
	r := newTestRootForConnect(t)
	client := fakeConnectedClient()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	r.applyConnectResult(ctx, r.panel, remotefs.Connection{Host: "example.com"}, client, nil)

	if !client.closed {
		t.Error("a connection that succeeded just after Cancel was left open")
	}
	if r.panel.remote != nil {
		t.Error("a cancelled connection was attached to the panel")
	}
}

func TestEditingAConnectionCanClearItsIdentifierAndTags(t *testing.T) {
	withTestConfigHome(t)
	saved := remotefs.Connection{Host: "example.com", User: "tester", Identifier: "old", Tags: []string{"web"}}
	if err := remotefs.RecordAttempt(saved, false); err != nil {
		t.Fatal(err)
	}
	r := newTestRootForConnect(t)
	r.openConnectDialog(saved, connectDialogModeEdit)
	r.connect.IdentifierField.SetText("")
	r.connect.TagsField.SetText("")
	r.runConnectOK()

	history, err := remotefs.LoadHistory()
	if err != nil || len(history) != 1 {
		t.Fatalf("history = %+v, %v, want one entry", history, err)
	}
	if history[0].Identifier != "" || len(history[0].Tags) != 0 {
		t.Errorf("entry = %+v, want Identifier and Tags cleared", history[0])
	}
}

func TestFinishConnectReportsAnUnwritableHistory(t *testing.T) {
	withTestConfigHome(t)
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "breakthrough", "connections.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`[{"Ho`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newTestRootForConnect(t)
	client := fakeConnectedClient()

	r.finishConnect(r.panel, remotefs.Connection{Host: "example.com"}, client, nil)

	if r.panel.remote != client {
		t.Error("a broken history file must not cost the user the connection itself")
	}
	if got := r.errorView.GetText(true); !strings.Contains(strings.ReplaceAll(got, "\n", ""), "connections.json") {
		t.Errorf("error overlay = %q, want it to name the broken history file", got)
	}
}
