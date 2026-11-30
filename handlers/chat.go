package handlers

import (
	"bytes"

	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"

	"net/http"

	"strconv"
	"strings"
	"time"

	"agentic-ai-backend/services"
)

// ================================================================
// TYPES
// ================================================================

type chatResponse struct {
	ID      string         `json:"id"`
	Model   string         `json:"model"`
	Error   *providerError `json:"error,omitempty"`
	Choices []struct {
		Message struct {
			Role             string             `json:"role"`
			Content          json.RawMessage    `json:"content"`
			ReasoningContent string             `json:"reasoning_content,omitempty"`
			Reasoning        json.RawMessage    `json:"reasoning,omitempty"`
			ReasoningDetails json.RawMessage    `json:"reasoning_details,omitempty"`
			Refusal          json.RawMessage    `json:"refusal,omitempty"`
			ToolCalls        []providerToolCall `json:"tool_calls,omitempty"`
		} `json:"message"`
		Text         string `json:"text,omitempty"`
		FinishReason string `json:"finish_reason,omitempty"`
	} `json:"choices"`
	Usage providerUsage `json:"usage,omitempty"`
}

type providerToolCall struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}
type providerUsage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
	TotalTokens      int `json:"total_tokens,omitempty"`
}

// total is the tokens of the call, from total_tokens or, when a provider leaves it out,
// the sum of its parts.
func (u providerUsage) total() int {
	if u.TotalTokens > 0 {
		return u.TotalTokens
	}
	return u.PromptTokens + u.CompletionTokens
}

type providerError struct {
	Message  string         `json:"message"`
	Type     string         `json:"type,omitempty"`
	Code     any            `json:"code,omitempty"`
	Param    string         `json:"param,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

type chatRequest struct {
	Model           string                   `json:"model"`
	Messages        []chatMessage            `json:"messages"`
	Tools           []providerToolDefinition `json:"tools,omitempty"`
	ToolChoice      string                   `json:"tool_choice,omitempty"`
	Temperature     float64                  `json:"temperature,omitempty"`
	MaxTokens       int                      `json:"max_tokens,omitempty"`
	ReasoningEffort string                   `json:"reasoning_effort,omitempty"`
	// Stream asks the provider for the answer piece by piece (see chat_stream.go).
	Stream bool `json:"stream,omitempty"`
	// Timeout limits this one call (0: the default). Not sent to the provider.
	Timeout time.Duration `json:"-"`
	// usage, when set, receives the tokens the provider reports for a successful call.
	usage *providerUsage
}

// providerCallTimeout is how long one call to a provider may take when nothing shorter is set.
const providerCallTimeout = 5 * time.Minute

type providerToolDefinition struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type chatMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

// ================================================================
// CHAT
// ================================================================

// ================================================================
// PARSE UINT FORM
// ================================================================

// ================================================================
// CALL OPENAI-COMPATIBLE PROVIDER
// ================================================================

func callAIProvider(
	apiKey string,
	baseURL string,
	requestBody chatRequest,
) (string, error) {

	baseURL = strings.TrimRight(
		strings.TrimSpace(baseURL),
		"/",
	)

	if baseURL == "" {
		return "", fmt.Errorf(
			"base URL provider kosong",
		)
	}

	// ------------------------------------------------------------
	// NORMALIZE ENDPOINT
	// ------------------------------------------------------------

	var endpoint string

	if strings.HasSuffix(
		baseURL,
		"/chat/completions",
	) {
		endpoint = baseURL
	} else {
		endpoint =
			baseURL +
				"/chat/completions"
	}

	// ------------------------------------------------------------
	// JSON
	// ------------------------------------------------------------

	jsonBody, err :=
		json.Marshal(
			requestBody,
		)

	if err != nil {
		return "", fmt.Errorf(
			"gagal membuat JSON request: %w",
			err,
		)
	}

	// ------------------------------------------------------------
	// HTTP REQUEST
	// ------------------------------------------------------------

	req, err :=
		http.NewRequest(
			http.MethodPost,
			endpoint,
			bytes.NewBuffer(jsonBody),
		)

	if err != nil {
		return "", fmt.Errorf(
			"gagal membuat HTTP request: %w",
			err,
		)
	}

	req.Header.Set(
		"Authorization",
		"Bearer "+apiKey,
	)

	req.Header.Set(
		"Content-Type",
		"application/json",
	)

	req.Header.Set(
		"Accept",
		"application/json",
	)

	// ------------------------------------------------------------
	// CLIENT
	// ------------------------------------------------------------

	// A call may set its own limit, shorter or longer than the default: the Website
	// Builder gives slow models more time for a whole page.
	timeout := providerCallTimeout
	if requestBody.Timeout > 0 {
		timeout = requestBody.Timeout
	}
	client := providerHTTPClient(timeout)

	start := time.Now()

	log.Printf(
		"[CHAT AI] Endpoint: %s",
		endpoint,
	)

	log.Printf(
		"[CHAT AI] Model: %s",
		requestBody.Model,
	)

	// ------------------------------------------------------------
	// REQUEST
	// ------------------------------------------------------------

	resp, err :=
		client.Do(req)
	if err == nil && rateLimitRetryAllowed(resp) {
		seconds, _ := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
		resp.Body.Close()
		if seconds > 0 {
			time.Sleep(time.Duration(seconds) * time.Second)
		}
		retryReq, retryErr := http.NewRequest(http.MethodPost, endpoint, bytes.NewBuffer(jsonBody))
		if retryErr != nil {
			return "", retryErr
		}
		retryReq.Header.Set("Authorization", "Bearer "+apiKey)
		retryReq.Header.Set("Content-Type", "application/json")
		retryReq.Header.Set("Accept", "application/json")
		resp, err = client.Do(retryReq)
	}

	duration :=
		time.Since(start)

	if err != nil {
		return "", fmt.Errorf(
			"gagal menghubungi provider AI: %w",
			err,
		)
	}

	defer resp.Body.Close()
	recordProviderQuota(baseURL, apiKey, resp.Header)

	// ------------------------------------------------------------
	// RESPONSE BODY
	// ------------------------------------------------------------

	responseBody, err :=
		io.ReadAll(
			resp.Body,
		)

	if err != nil {
		return "", fmt.Errorf(
			"gagal membaca response provider: %w",
			err,
		)
	}

	log.Printf(
		"[CHAT AI] HTTP %s setelah %s",
		resp.Status,
		duration,
	)

	// ------------------------------------------------------------
	// HTTP ERROR
	// ------------------------------------------------------------

	if resp.StatusCode < 200 ||
		resp.StatusCode >= 300 {
		diagnostic := providerRateLimitDiagnostic(resp, responseBody)
		log.Printf("[CHAT AI] provider diagnostic: %s", diagnostic)
		return "", formatProviderHTTPErrorWithDiagnostic(resp.StatusCode, responseBody, diagnostic)
	}

	// ------------------------------------------------------------
	// PARSE JSON
	// ------------------------------------------------------------

	var aiResponse chatResponse

	if err := json.Unmarshal(
		responseBody,
		&aiResponse,
	); err != nil {

		return "", fmt.Errorf(
			"response provider bukan JSON yang valid: %w",
			err,
		)
	}

	// ------------------------------------------------------------
	// VALIDATE CHOICES
	// ------------------------------------------------------------

	if aiResponse.Error != nil {
		return "", fmt.Errorf("provider response error: %s", formatProviderError(*aiResponse.Error))
	}
	if requestBody.usage != nil {
		requestBody.usage.PromptTokens += aiResponse.Usage.PromptTokens
		requestBody.usage.CompletionTokens += aiResponse.Usage.CompletionTokens
		requestBody.usage.TotalTokens += aiResponse.Usage.total()
	}
	if len(aiResponse.Choices) == 0 {
		return "", fmt.Errorf("provider response tidak memiliki choices (id=%s model=%s body=%s)", aiResponse.ID, aiResponse.Model, sanitizeProviderBody(responseBody))
	}
	choice := aiResponse.Choices[0]
	if len(choice.Message.ToolCalls) > 0 {
		marker, err := normalizeNativeToolCall(choice.Message.ToolCalls[0])
		var invalid *invalidToolCallError
		if errors.As(err, &invalid) {
			invalid.Truncated = choice.FinishReason == "length"
		}
		return marker, err
	}

	// ------------------------------------------------------------
	// ANSWER
	// ------------------------------------------------------------

	answer, err := decodeProviderContent(choice.Message.Content)
	if err != nil {
		return "", err
	}
	if answer == "" {
		answer = strings.TrimSpace(choice.Text)
	}

	if answer == "" && choice.FinishReason == "length" {
		limit := "batas model"
		if requestBody.MaxTokens > 0 {
			limit = fmt.Sprintf("%d token", requestBody.MaxTokens)
		}
		return "", fmt.Errorf("jawaban model terpotong karena mencapai batas panjang jawaban (%s) sebelum selesai; minta perubahan yang lebih kecil atau coba model lain (model=%s)", limit, aiResponse.Model)
	}
	if answer == "" {
		return "", fmt.Errorf("provider response memiliki choices tetapi content kosong (id=%s model=%s finish_reason=%s completion_tokens=%d tool_calls=%d reasoning=%t reasoning_details=%t refusal=%t)", aiResponse.ID, aiResponse.Model, choice.FinishReason, aiResponse.Usage.CompletionTokens, len(choice.Message.ToolCalls), hasRawValue(choice.Message.Reasoning), hasRawValue(choice.Message.ReasoningDetails), hasRawValue(choice.Message.Refusal))
	}

	return answer, nil
}

func normalizeNativeToolCall(call providerToolCall) (string, error) {
	name := services.CanonicalToolName(call.Function.Name)
	if call.Type != "" && call.Type != "function" {
		return "", fmt.Errorf("provider tool call type tidak didukung")
	}
	var args map[string]any
	if len(call.Function.Arguments) == 0 {
		return "", &invalidToolCallError{Tool: name, Arguments: true}
	}
	if json.Unmarshal(call.Function.Arguments, &args) != nil {
		var encoded string
		if json.Unmarshal(call.Function.Arguments, &encoded) != nil || json.Unmarshal([]byte(encoded), &args) != nil {
			return "", &invalidToolCallError{Tool: name, Arguments: true}
		}
	}
	if err := services.ValidateToolRequest(name, args); err != nil {
		return "", &invalidToolCallError{Tool: name, Err: err}
	}
	payload, _ := json.Marshal(map[string]any{"action": name, "arguments": args})
	if name == "list-files" || name == "read-file" {
		return "<LOCAL_AGENT_TOOL>" + string(payload) + "</LOCAL_AGENT_TOOL>", nil
	}
	return "<AGENT_TOOL>" + string(payload) + "</AGENT_TOOL>", nil
}

func hasRawValue(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null" && string(raw) != "\"\""
}

func decodeProviderContent(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text), nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var out strings.Builder
		for _, p := range parts {
			if p.Text != "" {
				if out.Len() > 0 {
					out.WriteString("\n")
				}
				out.WriteString(p.Text)
			}
		}
		return strings.TrimSpace(out.String()), nil
	}
	return "", fmt.Errorf("provider response content memiliki format yang tidak didukung")
}

func formatProviderError(err providerError) string {
	parts := []string{strings.TrimSpace(err.Message)}
	if err.Type != "" {
		parts = append(parts, "type="+err.Type)
	}
	if err.Param != "" {
		parts = append(parts, "param="+err.Param)
	}
	if err.Code != nil {
		parts = append(parts, fmt.Sprintf("code=%v", err.Code))
	}
	if value, ok := err.Metadata["error_type"].(string); ok && value != "" {
		parts = append(parts, "error_type="+safeDiagnosticValue(value))
	}
	if value, ok := err.Metadata["provider_code"].(string); ok && value != "" {
		parts = append(parts, "provider_code="+safeDiagnosticValue(value))
	}
	return strings.TrimSpace(strings.Join(parts, "; "))
}

func sanitizeProviderBody(body []byte) string {
	const limit = 1200
	var envelope map[string]any
	if json.Unmarshal(body, &envelope) == nil {
		if raw, ok := envelope["error"]; ok {
			safe, _ := json.Marshal(redactProviderValue(raw))
			if len(safe) > limit {
				safe = safe[:limit]
			}
			return string(safe)
		}
		if id, ok := envelope["id"].(string); ok {
			return `{"id":"` + id + `"}`
		}
	}
	text := strings.TrimSpace(string(body))
	if len(text) > limit {
		text = text[:limit]
	}
	return text
}

func redactProviderValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, child := range item {
			lower := strings.ToLower(key)
			if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "api_key") || strings.Contains(lower, "credential") {
				out[key] = "[REDACTED]"
			} else {
				out[key] = redactProviderValue(child)
			}
		}
		return out
	case []any:
		out := make([]any, len(item))
		for i, child := range item {
			out[i] = redactProviderValue(child)
		}
		return out
	default:
		return value
	}
}

func formatProviderHTTPErrorWithDiagnostic(status int, body []byte, diagnostic string) error {
	var response chatResponse
	if json.Unmarshal(body, &response) == nil && response.Error != nil {
		message := fmt.Sprintf("provider HTTP %d: %s", status, formatProviderError(*response.Error))
		if diagnostic != "" {
			message += "; " + diagnostic
		}
		return &services.ProviderHTTPError{Status: status, Message: message}
	}
	var message string
	switch status {
	case http.StatusBadRequest:
		message = fmt.Sprintf("provider HTTP 400 bad request: %s", sanitizeProviderBody(body))
	case http.StatusTooManyRequests:
		message = fmt.Sprintf("provider HTTP 429 rate limited: %s", sanitizeProviderBody(body))
	case http.StatusBadGateway:
		message = fmt.Sprintf("provider HTTP 502 bad gateway: %s", sanitizeProviderBody(body))
	default:
		message = fmt.Sprintf("provider HTTP %d: %s", status, sanitizeProviderBody(body))
	}
	if diagnostic != "" {
		message += "; " + diagnostic
	}
	return &services.ProviderHTTPError{Status: status, Message: message}
}

func providerRateLimitDiagnostic(resp *http.Response, body []byte) string {
	var envelope struct {
		Error struct {
			Metadata map[string]any `json:"metadata"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &envelope)
	metadata := envelope.Error.Metadata
	errorType, _ := metadata["error_type"].(string)
	providerCode, _ := metadata["provider_code"].(string)
	providerName, _ := metadata["provider_name"].(string)
	classification := "platform rate limit"
	if strings.Contains(strings.ToLower(errorType), "provider") || providerCode != "" || providerName != "" {
		classification = "upstream provider rate limit"
	}
	parts := []string{"rate_limit_source=" + classification}
	for key, value := range map[string]string{"error_type": errorType, "provider_code": providerCode, "provider_name": providerName, "limit": safeHeader(resp.Header.Get("X-RateLimit-Limit")), "remaining": safeHeader(resp.Header.Get("X-RateLimit-Remaining")), "reset": safeHeader(resp.Header.Get("X-RateLimit-Reset")), "retry_after": safeHeader(resp.Header.Get("Retry-After"))} {
		if value != "" {
			parts = append(parts, key+"="+safeDiagnosticValue(value))
		}
	}
	return strings.Join(parts, ", ")
}

func safeHeader(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 100 {
		return ""
	}
	for _, r := range value {
		if (r < '0' || r > '9') && r != '.' && r != '-' && r != ':' && r != 'T' && r != 'Z' && r != '+' && r != ' ' {
			return ""
		}
	}
	return value
}
func safeDiagnosticValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 100 {
		value = value[:100]
	}
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == ':' {
			return r
		}
		return '_'
	}, value)
}
func rateLimitRetryAllowed(resp *http.Response) bool {
	if resp.StatusCode != http.StatusTooManyRequests || strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0" {
		return false
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After")))
	return err == nil && seconds >= 0 && seconds <= 2
}

// ================================================================
// BUILD CHAT CONTENT
// ================================================================

// ================================================================
// IMAGE VALIDATION
// ================================================================

// ================================================================
// IMAGE MIME TYPE
// ================================================================
