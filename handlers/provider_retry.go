package handlers

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"agentic-ai-backend/services"
)

// callAIProviderWithRetry is callAIProvider that asks once more without max_tokens
// when the provider refuses the limit as larger than the model allows. Any other
// error is returned at once.
func callAIProviderWithRetry(apiKey, baseURL string, request chatRequest) (string, error) {
	answer, err := callAIProvider(apiKey, baseURL, request)
	if request.MaxTokens > 0 && maxTokensRefused(err) {
		// The model allows a shorter answer than asked for: ask again without a limit,
		// so the provider uses the model's own maximum.
		log.Printf("[MODEL] provider menolak max_tokens=%d (%v); mengulang tanpa batas", request.MaxTokens, err)
		request.MaxTokens = 0
		answer, err = callAIProvider(apiKey, baseURL, request)
	}
	return answer, err
}

// maxTokensRefused is true when the provider refused the request because max_tokens is more than
// the model allows (for example "max_tokens must be less than or equal to 8192").
func maxTokensRefused(err error) bool {
	var providerErr *services.ProviderHTTPError
	if !errors.As(err, &providerErr) || (providerErr.Status != http.StatusBadRequest && providerErr.Status != http.StatusUnprocessableEntity) {
		return false
	}
	message := strings.ToLower(providerErr.Message)
	return strings.Contains(message, "max_tokens") || strings.Contains(message, "max_completion_tokens") || strings.Contains(message, "maximum number of tokens") || strings.Contains(message, "max output tokens")
}
