package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/jagottsicher/breakthrough/internal/consigliere"
	"github.com/jagottsicher/breakthrough/internal/logview"
)

func TestLogAuditContextSnapshotNeverSendsClientAddressesByDefault(t *testing.T) {
	root := newPlainKeyRoot(t)
	root.activePage = logAuditStatsPage
	// Through the real parser: what matters is what an access log's
	// entries really look like.
	parse := func(file, text string) []logview.Entry {
		entries, _, err := logview.ParseAll(strings.NewReader(text), file, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	root.log.AllEntries = append(root.log.AllEntries, parse("access.log",
		`203.0.113.7 - - [10/Oct/2026:13:55:36 +0000] "GET / HTTP/1.1" 200 2326`+"\n"+
			`client.example.org - - [10/Oct/2026:13:55:37 +0000] "GET / HTTP/1.1" 200 2326`+"\n")...)
	root.log.AllEntries = append(root.log.AllEntries, parse("app.json", `{"source":"2001:db8::9","msg":"x"}`+"\n")...)
	root.log.AllEntries = append(root.log.AllEntries, parse("syslog", "Oct 10 13:55:36 web1 sshd[42]: Accepted publickey\n")...)
	if len(root.log.AllEntries) != 4 {
		t.Fatalf("entries = %+v, want 4", root.log.AllEntries)
	}

	got := root.logAuditContextSnapshot()
	for _, private := range []string{"203.0.113.7", "client.example.org", "2001:db8::9"} {
		if strings.Contains(got, private) {
			t.Errorf("snapshot = %q, must not contain the client %q", got, private)
		}
	}
	if !strings.Contains(got, "sshd") {
		t.Errorf("snapshot = %q, want the program name kept", got)
	}
	if !strings.Contains(got, "client addresses are left out") {
		t.Errorf("snapshot = %q, want it to say what is missing", got)
	}
	if root.log.AllEntries[0].Source != "203.0.113.7" {
		t.Error("the viewer's own entries were modified")
	}

	root.settings.ConsigliereHardcoreMode = true
	if got := root.logAuditContextSnapshot(); !strings.Contains(got, "203.0.113.7") {
		t.Errorf("snapshot = %q, want the address included under Machiavelli Mode", got)
	}
}

func TestChangingTheProviderOrItsServerStartsAFreshConversation(t *testing.T) {
	for name, change := range map[string]func(*Root){
		"provider": func(r *Root) { r.settings.ConsigliereProvider = "openai" },
		"base URL": func(r *Root) { r.settings.ConsigliereOllamaBaseURL = "http://192.0.2.1:11434/v1" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newPlainKeyRoot(t)
			r.settings.ConsigliereProvider = "ollama"
			r.syncConsigliereDestination()
			r.consigliere.Messages = []consigliere.Message{{Role: consigliere.RoleUser, Text: "for this server only"}}
			cancelled := false
			r.consigliere.Cancel = func() { cancelled = true }

			r.syncConsigliereDestination()
			if len(r.consigliere.Messages) != 1 || cancelled {
				t.Fatal("the conversation was reset although nothing changed")
			}

			change(r)
			r.syncConsigliereDestination()
			if len(r.consigliere.Messages) != 0 {
				t.Errorf("Messages = %+v, want none carried over", r.consigliere.Messages)
			}
			if !cancelled {
				t.Error("the reply still in flight was not cancelled")
			}
		})
	}
}

func TestModelFetchFromAnOutdatedBaseURLIsDiscarded(t *testing.T) {
	r := newPlainKeyRoot(t)
	r.settings.ConsigliereProvider = "ollama"
	r.settings.ConsigliereOllamaBaseURL = "http://192.0.2.2/v1"
	r.consigliere.ModelFetchInFlight["ollama"] = true

	r.applyConsigliereModelFetch("ollama", "http://192.0.2.1/v1", []consigliere.ModelInfo{{ID: "old"}}, nil)
	if _, ok := r.consigliere.ModelCache["ollama"]; ok {
		t.Error("the old server's models were cached for the new one")
	}
	if r.consigliere.ModelFetchInFlight["ollama"] {
		t.Error("still marked as in flight: the new server would never be asked")
	}

	r.applyConsigliereModelFetch("ollama", "http://192.0.2.2/v1", []consigliere.ModelInfo{{ID: "new"}}, nil)
	if got := r.consigliere.ModelCache["ollama"]; len(got) != 1 || got[0].ID != "new" {
		t.Errorf("ModelCache = %+v, want the new server's model", got)
	}
}
