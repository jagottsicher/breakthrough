package consigliere

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testKey() (string, error) { return "k", nil }

func TestRedirectsAreRefused(t *testing.T) {
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	// 307 is the kind that repeats the request body at the new address.
	server := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer server.Close()

	ctx := context.Background()
	req := Request{History: []Message{{Role: RoleUser, Text: "private log line"}}}
	for name, call := range map[string]func() error{
		"Anthropic": func() error {
			_, err := Anthropic{BaseURL: server.URL, APIKey: testKey}.Reply(ctx, req)
			return err
		},
		"OpenAICompat": func() error {
			_, err := OpenAICompat{BaseURL: server.URL, APIKey: testKey}.Reply(ctx, req)
			return err
		},
		"ListAnthropicModels": func() error {
			_, err := ListAnthropicModels(ctx, "k", server.URL, nil)
			return err
		},
		"ListOpenAICompatModels": func() error {
			_, err := ListOpenAICompatModels(ctx, "k", server.URL, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			reached = false
			err := call()
			if reached {
				t.Error("the request was sent on to the redirect target")
			}
			if err == nil || !strings.Contains(err.Error(), "redirects to "+other.URL) {
				t.Errorf("err = %v, want it to name the redirect target", err)
			}
		})
	}
}

func TestAnthropicReplyJoinsAllTextBlocks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"first half, "},{"type":"thinking"},{"type":"text","text":"second half"}],"stop_reason":"end_turn"}`))
	}))
	defer server.Close()
	got, err := Anthropic{BaseURL: server.URL, APIKey: testKey}.Reply(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "first half, second half"; got != want {
		t.Errorf("Reply = %q, want %q", got, want)
	}
}
