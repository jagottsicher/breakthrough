package consigliere

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Role distinguishes the human's own turns from the Consigliere's own
// replies within a Session's history — see Message.
type Role int

const (
	RoleUser Role = iota
	RoleAssistant
)

// Message is one turn of a chat session, kept verbatim in Session.History
// so a follow-up question ("und kann man das jetzt besser erkennen?")
// can refer back to it — see the spec's own "Chat-Historie/Gedächtnis"
// section.
type Message struct {
	Role Role
	Text string
}

// Request is everything one call to Provider.Reply needs: the
// conversation so far, the current view's own curated context
// snapshot (see feature_ideas.txt's "AdvisorContext()") — rebuilt
// fresh from the live view state on every new question, never the
// one captured when the overlay was first opened — and System, the
// user's own fixed, editable system prompt (see internal/config's
// DefaultConsigliereSystemPrompt), which doesn't change per question
// the way Snapshot does.
type Request struct {
	History  []Message
	Snapshot string
	System   string
}

// Provider answers one Consigliere question. A real implementation
// (Claude/ChatGPT/DeepSeek/a local OpenAI-compatible endpoint) sends
// Request over HTTP and returns the model's own reply text; Mock
// (mock.go) answers without any network call at all.
type Provider interface {
	Reply(ctx context.Context, req Request) (string, error)
}

// KeyFunc resolves the API key a real Provider (Anthropic/
// OpenAICompat) needs, called fresh on every Reply rather than once at
// construction — see Anthropic.APIKey's own doc comment for why: this
// package never imports internal/apikey itself (that's a UI/config
// concern, not business logic), so a caller in internal/ui supplies
// one, typically a closure over apikey.Resolve plus whatever env var/
// file path/Session that call needs.
type KeyFunc func() (string, error)

// resolveKey runs key, or reports a clear error if none was supplied
// at all — a Provider built without one (e.g. a test's own zero
// value) fails loudly rather than sending an empty x-api-key/
// Authorization header, which a real server would otherwise reject
// with a confusing 401.
func resolveKey(key KeyFunc) (string, error) {
	if key == nil {
		return "", errNoAPIKey
	}
	return key()
}

// errNoAPIKey is resolveKey's own "no KeyFunc at all" case — distinct
// from whatever KeyFunc itself returns (e.g. apikey.Resolve's own
// TierNone case), which carries a more specific, user-facing message.
var errNoAPIKey = errNoAPIKeyError{}

type errNoAPIKeyError struct{}

func (errNoAPIKeyError) Error() string { return "no API key configured" }

// httpTimeout bounds every real provider's own HTTP call — the
// default http.Client has no timeout at all, which would otherwise
// let one hung request leave the sidebar's "thinking…" state stuck
// indefinitely (ctx's own cancellation handles the user explicitly
// backing out; this handles the network simply never answering).
//
// Minutes, not seconds: replies aren't streamed, so this has to cover
// the whole answer — a reasoning model thinking first, or an Ollama
// server still loading its model into memory. A server that can't be
// reached at all fails much sooner, by the transport's own dial timeout.
const httpTimeout = 3 * time.Minute

// maxResponseBytes caps how much of any response is read into memory.
// Real replies and model lists are a tiny fraction of this.
const maxResponseBytes = 16 << 20

// readBody reads resp's body, up to maxResponseBytes.
func readBody(resp *http.Response) ([]byte, error) {
	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
}

// refuseRedirect makes any redirect an error. Following one would hand
// the question, with whatever context goes along with it, to an address
// the user never configured — Anthropic's x-api-key header included,
// since net/http only strips the standard credential headers.
func refuseRedirect(req *http.Request, _ []*http.Request) error {
	return fmt.Errorf("the server redirects to %s, which is not followed", req.URL.Redacted())
}

// httpClient returns client if non-nil (a test's own fake transport),
// or a shared default with httpTimeout otherwise.
func httpClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return &http.Client{Timeout: httpTimeout, CheckRedirect: refuseRedirect}
}

// firstNonEmpty returns override if it's non-empty, otherwise
// fallback — BaseURL/Model's own "" means "use the package default"
// contract, shared by Anthropic and OpenAICompat.
func firstNonEmpty(override, fallback string) string {
	if override != "" {
		return override
	}
	return fallback
}

// combineConsigliereSystem joins Request.System (fixed instructions)
// and Request.Snapshot (per-question view context) into the one
// string each provider's own single "system" slot actually expects —
// System first, then a blank line, then Snapshot, so the model sees
// its own standing instructions before the specific situation they
// apply to this question. Either half being empty is omitted outright
// rather than leaving a stray blank line or sending an empty system
// prompt when there's really nothing to say.
func combineConsigliereSystem(system, snapshot string) string {
	switch {
	case system == "":
		return snapshot
	case snapshot == "":
		return system
	default:
		return system + "\n\n" + snapshot
	}
}
