package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// openAITransport speaks the OpenAI embeddings and chat completions shape. It
// never logs or returns request text.
type openAITransport struct {
	baseURL    string
	apiKey     string
	model      string
	dimensions int
	client     *http.Client
}

const maxProviderResponseBytes = 32 << 20

type openAIErrorBody struct {
	Error struct {
		Type string `json:"type"`
		Code string `json:"code"`
	} `json:"error"`
}

func (t *openAITransport) embed(ctx context.Context, texts []string) ([][]float32, int, error) {
	body := map[string]any{
		"model": t.model,
		"input": texts,
	}
	if t.dimensions > 0 {
		body["dimensions"] = t.dimensions
	}
	var response struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := t.post(ctx, "/embeddings", body, &response); err != nil {
		return nil, 0, err
	}
	if len(response.Data) != len(texts) {
		return nil, 0, newError(CodeInvalidResponse, "provider returned an unexpected embedding count", nil)
	}
	vectors := make([][]float32, len(texts))
	for _, item := range response.Data {
		index := item.Index
		if index < 0 || index >= len(texts) {
			return nil, 0, newError(CodeInvalidResponse, "provider returned an out-of-range embedding index", nil)
		}
		vectors[index] = item.Embedding
	}
	units := response.Usage.PromptTokens
	if units == 0 {
		units = response.Usage.TotalTokens
	}
	return vectors, units, nil
}

func (t *openAITransport) complete(ctx context.Context, request CompletionRequest) (CompletionResult, error) {
	messages := make([]map[string]string, 0, 2)
	if strings.TrimSpace(request.System) != "" {
		messages = append(messages, map[string]string{"role": "system", "content": request.System})
	}
	messages = append(messages, map[string]string{"role": "user", "content": request.Prompt})
	body := map[string]any{
		"model":    t.model,
		"messages": messages,
	}
	if request.MaxOutputTokens > 0 {
		body["max_tokens"] = request.MaxOutputTokens
	}
	if request.Temperature > 0 {
		body["temperature"] = request.Temperature
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := t.post(ctx, "/chat/completions", body, &response); err != nil {
		return CompletionResult{}, err
	}
	if len(response.Choices) == 0 {
		return CompletionResult{}, newError(CodeInvalidResponse, "provider returned no completion choices", nil)
	}
	return CompletionResult{
		Text:        response.Choices[0].Message.Content,
		InputUnits:  response.Usage.PromptTokens,
		OutputUnits: response.Usage.CompletionTokens,
	}, nil
}

func (t *openAITransport) call(ctx context.Context, operation string, body, out any) error {
	return t.post(ctx, "/"+strings.TrimPrefix(operation, "/"), body, out)
}

func (t *openAITransport) post(ctx context.Context, path string, body, out any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return newError(CodeInvalidRequest, "could not encode the provider request", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, t.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return newError(CodeInvalidRequest, "could not build the provider request", err)
	}
	request.Header.Set("content-type", "application/json")
	request.Header.Set("authorization", "Bearer "+t.apiKey)
	response, err := t.client.Do(request)
	if err != nil {
		return classifyTransportError(err)
	}
	defer func() { _ = response.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxProviderResponseBytes))
	if err != nil {
		return classifyTransportError(err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return classifyHTTPError(response, payload)
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return newError(CodeInvalidResponse, "provider returned malformed JSON", err)
	}
	return nil
}

func classifyTransportError(err error) *Error {
	if errors.Is(err, context.DeadlineExceeded) {
		return newError(CodeTimeout, "provider request timed out", err)
	}
	if errors.Is(err, context.Canceled) {
		return newError(CodeCancelled, "provider request was cancelled", err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return newError(CodeTimeout, "provider request timed out", err)
	}
	return newError(CodeNetworkError, "could not reach the provider", err)
}

// classifyHTTPError maps a status to a stable code. It deliberately keeps only
// the provider's machine tokens (type and code), never its message, because a
// provider may echo request content there.
func classifyHTTPError(response *http.Response, payload []byte) *Error {
	var body openAIErrorBody
	_ = json.Unmarshal(payload, &body)
	token := strings.ToLower(body.Error.Type + " " + body.Error.Code)
	failure := func(code ErrorCode, message string) *Error {
		return &Error{Code: code, Message: message, HTTPStatus: response.StatusCode}
	}
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return failure(CodeAuthenticationFailed, "the provider rejected the credential")
	case response.StatusCode == http.StatusTooManyRequests:
		if strings.Contains(token, "insufficient_quota") || strings.Contains(token, "billing") {
			return failure(CodeQuotaExceeded, "the provider account has no remaining quota")
		}
		classified := failure(CodeRateLimited, "the provider rate limited the request")
		classified.RetryAfter = parseRetryAfter(response.Header.Get("retry-after"))
		return classified
	case response.StatusCode == http.StatusRequestTimeout:
		return failure(CodeTimeout, "the provider timed out the request")
	case response.StatusCode == http.StatusRequestEntityTooLarge:
		return failure(CodeContextLimit, "the request exceeded the provider's size limit")
	case response.StatusCode == http.StatusBadRequest:
		if strings.Contains(token, "context") || strings.Contains(token, "too_long") {
			return failure(CodeContextLimit, "the input exceeded the model's context window")
		}
		return failure(CodeInvalidRequest, "the provider rejected the request")
	case response.StatusCode == http.StatusNotFound:
		if strings.Contains(token, "model") {
			return failure(CodeModelUnavailable, "the configured model is not available")
		}
		return failure(CodeInvalidRequest, "the provider endpoint was not found")
	case response.StatusCode == http.StatusUnprocessableEntity:
		return failure(CodeInvalidRequest, "the provider rejected the request")
	case response.StatusCode >= 500:
		return failure(CodeProviderUnavailable, "the provider is unavailable")
	default:
		return failure(CodeUnknown, "the provider returned an unexpected status")
	}
}

func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil {
		if delay := time.Until(when); delay > 0 {
			return delay
		}
	}
	return 0
}
