package handlers

import (
	"crypto/sha256"
	"encoding/hex"

	"net/http"
	"strings"
	"sync"
	"time"
)

// What providers say about how much is left, kept in memory per provider and key. Groq and
// OpenAI-style APIs send x-ratelimit-* headers on every answer; OpenRouter sends X-RateLimit-*
// when it limits, and tells more on GET /key.

type providerQuota struct {
	Limit     string    `json:"limit,omitempty"`
	Remaining string    `json:"remaining,omitempty"`
	Reset     string    `json:"reset,omitempty"`
	SeenAt    time.Time `json:"seen_at"`
}

var (
	quotaMu   sync.Mutex
	quotaSeen = map[string]providerQuota{}
)

// quotaKey names a provider and the key used with it, without keeping the key itself.
func quotaKey(baseURL, apiKey string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/")) + "|" + apiKey))
	return hex.EncodeToString(sum[:12])
}

// recordProviderQuota keeps the request quota a provider reported in its answer headers.
func recordProviderQuota(baseURL, apiKey string, header http.Header) {
	pick := func(names ...string) string {
		for _, name := range names {
			if value := strings.TrimSpace(header.Get(name)); value != "" {
				return value
			}
		}
		return ""
	}
	quota := providerQuota{
		Limit:     pick("x-ratelimit-limit-requests", "X-RateLimit-Limit"),
		Remaining: pick("x-ratelimit-remaining-requests", "X-RateLimit-Remaining"),
		Reset:     pick("x-ratelimit-reset-requests", "X-RateLimit-Reset"),
	}
	if quota.Limit == "" && quota.Remaining == "" {
		return
	}
	quota.SeenAt = time.Now()
	quotaMu.Lock()
	quotaSeen[quotaKey(baseURL, apiKey)] = quota
	quotaMu.Unlock()
}
