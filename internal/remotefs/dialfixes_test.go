package remotefs

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// newClientKey generates one client key pair: the private half to write
// to disk or load into an agent, the public half for the server to trust.
func newClientKey(t *testing.T) (ed25519.PrivateKey, ssh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return priv, sshPub
}

// publicKeyServerConfig accepts exactly one client key and nothing else.
func publicKeyServerConfig(trusted ssh.PublicKey) *ssh.ServerConfig {
	return &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if string(key.Marshal()) == string(trusted.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		},
	}
}

// startCountingTestAgent serves an in-process SSH agent holding keys on a private
// socket. closed receives one value per agent connection that ended.
func startCountingTestAgent(t *testing.T, keys ...ed25519.PrivateKey) (socket string, closed <-chan struct{}) {
	t.Helper()
	keyring := agent.NewKeyring()
	for _, k := range keys {
		if err := keyring.Add(agent.AddedKey{PrivateKey: k}); err != nil {
			t.Fatal(err)
		}
	}
	// Not t.TempDir(): macOS allows a socket path of 103 bytes at most, and
	// its temporary directory plus a long test name exceeds that.
	dir, err := os.MkdirTemp("", "agent")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket = filepath.Join(dir, "agent.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ended := make(chan struct{}, 16)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_ = agent.ServeAgent(keyring, conn)
				_ = conn.Close()
				ended <- struct{}{}
			}()
		}
	}()
	return socket, ended
}

func testDialOptions(t *testing.T, addr string, auth AuthOptions) DialOptions {
	t.Helper()
	return DialOptions{
		Connection:     Connection{Host: mustSplitHost(t, addr), Port: mustSplitPort(t, addr), User: "tester"},
		Auth:           auth,
		HostKeyPrompt:  noPromptHostKeyCallback,
		KnownHostsFile: testKnownHostsFile(t),
	}
}

func TestDialTriesEveryKeyNotJustTheFirst(t *testing.T) {
	goodKey, goodPub := newClientKey(t)
	badKey, _ := newClientKey(t)
	dir := t.TempDir()
	goodFile := writeTestKeyFile(t, dir, "good", goodKey, "")
	badFile := writeTestKeyFile(t, dir, "bad", badKey, "")
	emptyAgent, _ := startCountingTestAgent(t)
	badAgent, _ := startCountingTestAgent(t, badKey)
	goodAgent, _ := startCountingTestAgent(t, goodKey)

	for _, tc := range []struct {
		name string
		auth AuthOptions
	}{
		{"second key file", AuthOptions{IdentityFiles: []string{badFile, goodFile}}},
		{"empty agent, then key file", AuthOptions{AgentSocket: emptyAgent, IdentityFiles: []string{goodFile}}},
		{"agent with the wrong key, then key file", AuthOptions{AgentSocket: badAgent, IdentityFiles: []string{goodFile}}},
		{"agent only", AuthOptions{AgentSocket: goodAgent, IdentityFiles: []string{}}},
		{"agent ahead of a wrong key file", AuthOptions{AgentSocket: goodAgent, IdentityFiles: []string{badFile}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := startTestSFTPServer(t, publicKeyServerConfig(goodPub))
			client, err := Dial(context.Background(), testDialOptions(t, addr, tc.auth))
			if err != nil {
				t.Fatalf("Dial: %v", err)
			}
			defer func() { _ = client.Close() }()
			if client.AuthMethod() != AuthMethodKeyOrAgent {
				t.Errorf("AuthMethod = %q, want %q", client.AuthMethod(), AuthMethodKeyOrAgent)
			}
		})
	}
}

func TestDialClosesItsAgentConnection(t *testing.T) {
	key, pub := newClientKey(t)
	socket, closed := startCountingTestAgent(t, key)
	addr := startTestSFTPServer(t, publicKeyServerConfig(pub))

	client, err := Dial(context.Background(), testDialOptions(t, addr, AuthOptions{AgentSocket: socket, IdentityFiles: []string{}}))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer func() { _ = client.Close() }()

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Error("the agent connection is still open after Dial returned")
	}
}

// TestDialReconnectsToAHostRecordedWithAnRSAKey pins the difference
// between a key *type* and a signature *algorithm*: known_hosts records
// "ssh-rsa" for every RSA host key, but a current sshd only signs with
// rsa-sha2-256/512. Asking for the recorded type literally locked the
// user out of any such host from the second connection on.
func TestDialReconnectsToAHostRecordedWithAnRSAKey(t *testing.T) {
	signer, err := ssh.NewSignerWithAlgorithms(newTestRSAKeyPair(t).(ssh.AlgorithmSigner),
		[]string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256})
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := passwordServerConfig("tester", "pw")
	serverConfig.AddHostKey(signer)
	addr := startTestServerWithExactlyTheseHostKeys(t, serverConfig)

	opts := testDialOptions(t, addr, AuthOptions{
		IdentityFiles: []string{},
		Password:      func() (string, error) { return "pw", nil },
	})
	for attempt := 1; attempt <= 2; attempt++ {
		client, err := Dial(context.Background(), opts)
		if err != nil {
			t.Fatalf("connection %d: %v", attempt, err)
		}
		_ = client.Close()
	}
}

// startMuteServer accepts connections and then never says anything.
func startMuteServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, conn) }()
		}
	}()
	return ln.Addr().String()
}

func TestDialTimesOutAgainstAServerThatNeverAnswers(t *testing.T) {
	opts := testDialOptions(t, startMuteServer(t), AuthOptions{
		IdentityFiles: []string{},
		Password:      func() (string, error) { return "", nil },
	})
	opts.Timeout = 200 * time.Millisecond

	// Only a safety net, so a regression fails instead of hanging.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := Dial(ctx, opts)
	if err == nil {
		t.Fatal("Dial succeeded against a server that never answers")
	}
	if ctx.Err() != nil {
		t.Fatalf("Dial ignored its own Timeout and only ended with the caller's context: %v", err)
	}
	if !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("err = %v, want it to say the server did not answer", err)
	}
}

// TestDialTimeoutDoesNotRunWhileTheHostKeyPromptIsOpen: reading a
// fingerprint takes a person longer than a handshake is allowed to.
func TestDialTimeoutDoesNotRunWhileTheHostKeyPromptIsOpen(t *testing.T) {
	addr := startTestSFTPServer(t, passwordServerConfig("tester", "pw"))
	opts := testDialOptions(t, addr, AuthOptions{
		IdentityFiles: []string{},
		Password:      func() (string, error) { return "pw", nil },
	})
	opts.Timeout = time.Second
	opts.HostKeyPrompt = func(string, string, string) (bool, error) {
		time.Sleep(1500 * time.Millisecond)
		return true, nil
	}
	client, err := Dial(context.Background(), opts)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	_ = client.Close()
}

// TestDialStopsWhenCancelledWhileSFTPStarts covers the phase after a
// successful login, which used to ignore ctx altogether.
func TestDialStopsWhenCancelledWhileSFTPStarts(t *testing.T) {
	hostSigner, _ := newTestKeyPair(t)
	serverConfig := passwordServerConfig("tester", "pw")
	serverConfig.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	loggedIn := make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, chans, reqs, err := ssh.NewServerConn(conn, serverConfig)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		<-chans // the client asks for its session channel...
		close(loggedIn)
		for range chans { // ...and never gets an answer
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	opts := testDialOptions(t, ln.Addr().String(), AuthOptions{
		IdentityFiles: []string{},
		Password:      func() (string, error) { return "pw", nil },
	})
	opts.Timeout = time.Minute
	go func() {
		_, err := Dial(ctx, opts)
		done <- err
	}()
	<-loggedIn
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Dial kept waiting for the sftp subsystem after it was cancelled")
	}
}

func TestConnectionAddrAndLabelForIPv6(t *testing.T) {
	for _, host := range []string{"2001:db8::1", "[2001:db8::1]"} {
		c := Connection{Host: host}
		if got, want := c.Addr(), "[2001:db8::1]:22"; got != want {
			t.Errorf("Addr() for %q = %q, want %q", host, got, want)
		}
		c.Port = 2222
		if got, want := c.HostPort(), "[2001:db8::1]:2222"; got != want {
			t.Errorf("HostPort() for %q = %q, want %q", host, got, want)
		}
	}
}

func TestEditConnectionCanClearIdentifierAndTags(t *testing.T) {
	withTestConfigHome(t)
	original := Connection{Host: "h", User: "u", Identifier: "old", Tags: []string{"x"}, AuthMethod: AuthMethodPassword}
	if err := RecordAttempt(original, false); err != nil {
		t.Fatal(err)
	}
	if err := EditConnection(Connection{Host: "h", User: "u"}); err != nil {
		t.Fatal(err)
	}
	entries, err := LoadHistory()
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %+v, err = %v, want exactly one", entries, err)
	}
	if entries[0].Identifier != "" || len(entries[0].Tags) != 0 {
		t.Errorf("entry = %+v, want Identifier and Tags cleared", entries[0])
	}
}

func TestSavingAConnectionKeepsItsAuthMethod(t *testing.T) {
	for name, save := range map[string]func(Connection) error{"SaveConnection": SaveConnection, "EditConnection": EditConnection} {
		t.Run(name, func(t *testing.T) {
			withTestConfigHome(t)
			if err := RecordAttempt(Connection{Host: "h", User: "u", AuthMethod: AuthMethodPassword}, false); err != nil {
				t.Fatal(err)
			}
			if err := save(Connection{Host: "h", User: "u"}); err != nil {
				t.Fatal(err)
			}
			entries, err := LoadHistory()
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries = %+v, err = %v, want exactly one", entries, err)
			}
			if entries[0].AuthMethod != AuthMethodPassword {
				t.Errorf("AuthMethod = %q, want %q kept", entries[0].AuthMethod, AuthMethodPassword)
			}
		})
	}
}

func TestLoadHistoryNamesTheBrokenFile(t *testing.T) {
	withTestConfigHome(t)
	if err := RecordAttempt(Connection{Host: "h"}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(connectionsFile(), []byte(`[{"Ho`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := RecordAttempt(Connection{Host: "h"}, false)
	if err == nil || !strings.Contains(err.Error(), connectionsFile()) {
		t.Errorf("err = %v, want it to name %s so the user knows what to repair", err, connectionsFile())
	}
}

// TestConcurrentRecordAttemptsLoseNothing stands in for two running
// instances: each call is its own load-modify-save of the shared file.
func TestConcurrentRecordAttemptsLoseNothing(t *testing.T) {
	withTestConfigHome(t)
	hosts := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	errs := make(chan error, len(hosts))
	for _, h := range hosts {
		go func() { errs <- RecordAttempt(Connection{Host: h}, false) }()
	}
	// Every one is waited for, also after an error: once the test returns,
	// a straggler would no longer see its temporary config directory.
	for range hosts {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	entries, err := LoadHistory()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		got[e.Host] = true
	}
	want := map[string]bool{}
	for _, h := range hosts {
		want[h] = true
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hosts = %v, want all of %v", got, hosts)
	}
}

func TestFailedFirstAttemptWritesNoHistory(t *testing.T) {
	withTestConfigHome(t)
	if err := RecordAttempt(Connection{Host: "typo"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(connectionsFile()); !os.IsNotExist(err) {
		t.Errorf("Stat = %v, want no history file for a host that never worked", err)
	}
}
