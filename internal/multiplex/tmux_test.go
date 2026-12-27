package multiplex

import (
	"reflect"
	"testing"
)

// realTmuxListTranscript has the shape a real `tmux list-sessions -F
// tmuxListFormat` prints (checked against tmux 3.5a, in a UTF-8 locale and
// under LC_ALL=C): two sessions, one of them attached.
const realTmuxListTranscript = "0 bt-test-a\n1 bt-test-b\n"

func TestParseTmuxListParsesARealTranscript(t *testing.T) {
	got := parseTmuxList(realTmuxListTranscript)
	want := []Session{
		{Name: "bt-test-a", Backend: BackendTmux, Status: StatusDetached},
		{Name: "bt-test-b", Backend: BackendTmux, Status: StatusAttached},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseTmuxList() = %+v, want %+v", got, want)
	}
}

func TestParseTmuxListOnNoServerRunningReturnsNil(t *testing.T) {
	const transcript = "no server running on /tmp/tmux-1000/default\n"
	if got := parseTmuxList(transcript); got != nil {
		t.Errorf("parseTmuxList(no server) = %+v, want nil", got)
	}
}

func TestParseTmuxListOnEmptyTextReturnsNil(t *testing.T) {
	if got := parseTmuxList(""); got != nil {
		t.Errorf("parseTmuxList(\"\") = %+v, want nil", got)
	}
}

func TestTmuxAttachCommandUsesDashDDashT(t *testing.T) {
	got := tmuxAttachCommand(Session{Name: "foo", Backend: BackendTmux})
	want := []string{"tmux", "attach", "-d", "-t", "=foo"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tmuxAttachCommand() = %v, want %v", got, want)
	}
}

func TestTmuxCloseCommandUsesKillSession(t *testing.T) {
	got := tmuxCloseCommand(Session{Name: "foo", Backend: BackendTmux})
	want := []string{"tmux", "kill-session", "-t", "=foo"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tmuxCloseCommand() = %v, want %v", got, want)
	}
}

func TestListTmuxSessionsReadsThroughRunTmuxList(t *testing.T) {
	orig := runTmuxList
	t.Cleanup(func() { runTmuxList = orig })
	runTmuxList = func() (string, error) { return realTmuxListTranscript, nil }

	got, err := listTmuxSessions()
	if err != nil {
		t.Fatalf("listTmuxSessions: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("len(got) = %d, want 2", len(got))
	}
}

func TestParseTmuxListHandlesSpacesAndSeveralClients(t *testing.T) {
	got := parseTmuxList("2 my session\n")
	want := []Session{{Name: "my session", Backend: BackendTmux, Status: StatusAttached}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseTmuxList() = %+v, want %+v", got, want)
	}
}
