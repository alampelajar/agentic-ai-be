package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// scriptedModel answers each request with the next reply and records what it
// was sent.
type scriptedModel struct {
	mu       sync.Mutex
	replies  []string
	requests []chatRequest
	server   *httptest.Server
}

func newScriptedModel(t *testing.T, replies ...string) *scriptedModel {
	t.Helper()
	m := &scriptedModel{replies: replies}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var request chatRequest
		_ = json.Unmarshal(body, &request)
		m.mu.Lock()
		index := len(m.requests)
		m.requests = append(m.requests, request)
		m.mu.Unlock()
		if index >= len(m.replies) {
			http.Error(w, "no more scripted replies", http.StatusInternalServerError)
			return
		}
		reply := m.replies[index]
		if reply == "http-400-max-tokens" {
			http.Error(w, `{"error":{"message":"max_tokens must be less than or equal to 8192"}}`, http.StatusBadRequest)
			return
		}
		if reply == "http-500" {
			http.Error(w, `{"error":{"message":"upstream exploded"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(m.server.Close)
	return m
}

func textReply(text string) string {
	encoded, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}}})
	return string(encoded)
}

func TestARefusedMaxTokensIsAskedAgainWithoutALimit(t *testing.T) {
	model := newScriptedModel(t, "http-400-max-tokens", textReply("selesai"))
	request := chatRequest{Model: "test-model", Messages: []chatMessage{{Role: "user", Content: "halo"}}, MaxTokens: 64000}
	answer, err := callAIProviderWithRetry("key", model.server.URL, request)
	if err != nil || answer != "selesai" {
		t.Fatalf("answer = %q, err = %v", answer, err)
	}
	if len(model.requests) != 2 || model.requests[0].MaxTokens != 64000 || model.requests[1].MaxTokens != 0 {
		t.Fatalf("requests = %+v", model.requests)
	}
}

func TestOtherErrorsAreNotRetried(t *testing.T) {
	model := newScriptedModel(t, "http-500", textReply("never"))
	request := chatRequest{Model: "test-model", Messages: []chatMessage{{Role: "user", Content: "halo"}}, MaxTokens: 64000}
	if _, err := callAIProviderWithRetry("key", model.server.URL, request); err == nil || len(model.requests) != 1 {
		t.Fatalf("err = %v, requests = %d", err, len(model.requests))
	}
}
