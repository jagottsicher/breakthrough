package remotefs

import (
	"errors"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// PasswordPrompt is asked for a password only once every other
// configured auth method (agent, key files) has already failed or
// wasn't available at all — the same "try the easy, non-interactive
// ways first" order a real `ssh` client already follows. A non-nil
// error aborts the connection instead of retrying.
type PasswordPrompt func() (string, error)

// PassphrasePrompt decrypts one specific private key file found on
// disk (see defaultIdentityFiles) — called at most once per key,
// immediately before that key is tried as an auth method.
type PassphrasePrompt func(keyPath string) (string, error)

// AuthOptions controls how Dial authenticates — see authMethods for
// the order these are actually tried in.
type AuthOptions struct {
	// AgentSocket is the SSH_AUTH_SOCK path to dial for agent-based
	// auth. Left for the caller to fill in (rather than reading
	// os.Getenv here directly) so a test can point this at its own
	// in-process fake agent instead of whatever the real environment
	// happens to have running.
	AgentSocket string

	// IdentityFiles overrides the private key paths tried, in order;
	// nil means the conventional default list (see
	// defaultIdentityFiles).
	IdentityFiles []string

	Passphrase PassphrasePrompt
	Password   PasswordPrompt
}

// authMethods builds every ssh.AuthMethod worth offering the server,
// in the order they should be tried: public keys first (every key the
// agent holds, then whichever default identity files actually exist),
// then an interactive password as the last resort. No agent running and
// no default key files present is the common case for a brand new setup,
// not a problem — Dial only fails once the server has rejected every
// method actually offered.
//
// All keys go into one single public-key method, deliberately: the ssh
// package only ever uses the first AuthMethod of each kind (see
// ssh.ClientConfig.Auth's own doc comment), so one method per key meant
// a running agent — even an empty one — silently disabled every key
// file, and one rejected key file disabled the next.
//
// passwordUsed, if non-nil, is set to true the moment the password
// method is actually tried against the server — the ssh package tries
// every method in this exact order and stops at the first the server
// accepts, so the password method (always last) is only ever reached
// once agent auth and every key file have already failed. That, plus
// Dial itself going on to succeed, is what lets Dial derive
// Connection.AuthMethod afterward without golang.org/x/crypto/ssh ever
// exposing "which method actually won" directly: there is nothing left
// after the password method for the server to accept instead, so a
// successful Dial with passwordUsed set true can only mean the
// password itself was what got accepted.
//
// closeAgent ends the agent connection and is always non-nil; the agent
// is only needed until the handshake is over.
func authMethods(opts AuthOptions, passwordUsed *bool) (methods []ssh.AuthMethod, closeAgent func()) {
	closeAgent = func() {}
	agentClient, agentConn, hasAgent := dialAgent(opts.AgentSocket)
	if hasAgent {
		closeAgent = func() { _ = agentConn.Close() }
	}

	var fileSigners []ssh.Signer
	for _, path := range identityFiles(opts.IdentityFiles) {
		if signer, ok := keyFileSigner(path, opts.Passphrase); ok {
			fileSigners = append(fileSigners, signer)
		}
	}

	if hasAgent || len(fileSigners) > 0 {
		methods = append(methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
			var signers []ssh.Signer
			if hasAgent {
				// An agent that can't list its keys is no reason to give
				// up on the key files, the same way ssh itself carries on.
				signers, _ = agentClient.Signers()
			}
			return appendNewSigners(signers, fileSigners), nil
		}))
	}

	if opts.Password != nil {
		// maxTries=1: a wrong password should surface as a real error
		// back through Dial, not silently re-prompt in a loop the
		// caller never asked for — the connection dialog itself is
		// what offers "try again" (a fresh Dial call), not this.
		methods = append(methods, ssh.RetryableAuthMethod(ssh.PasswordCallback(func() (string, error) {
			if passwordUsed != nil {
				*passwordUsed = true
			}
			return opts.Password()
		}), 1))
	}

	return methods, closeAgent
}

// appendNewSigners adds more to signers, skipping any key already in
// there: a default key file is usually loaded in the agent too, and
// offering it twice would waste one of the server's few allowed tries.
func appendNewSigners(signers, more []ssh.Signer) []ssh.Signer {
	seen := make(map[string]bool, len(signers))
	for _, s := range signers {
		seen[string(s.PublicKey().Marshal())] = true
	}
	for _, s := range more {
		if !seen[string(s.PublicKey().Marshal())] {
			signers = append(signers, s)
		}
	}
	return signers
}

func dialAgent(socketPath string) (agent.Agent, net.Conn, bool) {
	if socketPath == "" {
		return nil, nil, false
	}
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, nil, false
	}
	return agent.NewClient(conn), conn, true
}

// defaultIdentityFiles is the same short, conventional list `ssh`
// itself tries with no -i flag — ed25519 first (the modern default
// `ssh-keygen` itself now produces), then the two older algorithms
// still common in existing setups. Returns nil (nothing to try) if
// the home directory itself can't be determined.
func defaultIdentityFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	names := []string{"id_ed25519", "id_ecdsa", "id_rsa"}
	files := make([]string, len(names))
	for i, name := range names {
		files[i] = filepath.Join(home, ".ssh", name)
	}
	return files
}

func identityFiles(configured []string) []string {
	if configured != nil {
		return configured
	}
	return defaultIdentityFiles()
}

// keyFileSigner reads and parses path as a private key, prompting
// for a passphrase only if the key is actually encrypted. Returns
// ok=false for anything that isn't a usable key — the file
// not existing (overwhelmingly the common case: most of
// defaultIdentityFiles's own three candidates usually aren't there),
// failing to parse, or a passphrase that turns out to be wrong —
// rather than treating any of those as fatal: an unusable candidate
// key just isn't offered, the same way a real `ssh` client silently
// skips one.
func keyFileSigner(path string, passphrase PassphrasePrompt) (ssh.Signer, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}

	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return signer, true
	}

	var passErr *ssh.PassphraseMissingError
	if !errors.As(err, &passErr) || passphrase == nil {
		return nil, false
	}
	pass, err := passphrase(path)
	if err != nil {
		return nil, false
	}
	signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(pass))
	if err != nil {
		return nil, false
	}
	return signer, true
}
