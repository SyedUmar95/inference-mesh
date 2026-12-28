package kodekloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

const defaultBaseURL = "https://api.ai.kodekloud.com/v1"

type Client struct {
	apiKey       string
	baseURL      string
	httpClient   *http.Client
	streamClient *http.Client
}

func New(apiKey string) *Client {
	return &Client{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
		streamClient: &http.Client{},
	}
}

func (c *Client) Name() string {
	return "kodekloud"
}

type chatCompletionRequest struct {
	Model       string             `json:"model"`
	Messages    []provider.Message `json:"messages"`
	MaxTokens   int                `json:"max_tokens,omitempty"`
	Temperature float64            `json:"temperature,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
}

type chatCompletionResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (c *Client) Generate(
	ctx context.Context,
	request provider.GenerateRequest,
) (provider.GenerateResponse, error) {
	if c.apiKey == "" {
		return provider.GenerateResponse{},
			errors.New("kodekloud API key is not configured")
	}

	if request.Model == "" || len(request.Messages) == 0 {
		return provider.GenerateResponse{}, provider.ErrInvalidRequest
	}

	payload := chatCompletionRequest{
		Model:       request.Model,
		Messages:    request.Messages,
		MaxTokens:   request.MaxTokens,
		Temperature: request.Temperature,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return provider.GenerateResponse{}, fmt.Errorf(
			"marshal KodeKloud request: %w", err,
		)
	}

	endpoint := strings.TrimRight(c.baseURL, "/") + "/chat/completions"

	httpRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return provider.GenerateResponse{}, fmt.Errorf(
			"create KodeKloud request: %w", err,
		)
	}

	httpRequest.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "application/json")

	httpResponse, err := c.httpClient.Do(httpRequest)
	if err != nil {
		if ctx.Err() != nil {
			return provider.GenerateResponse{}, ctx.Err()
		}

		return provider.GenerateResponse{}, fmt.Errorf(
			"%w: %v", provider.ErrUnavailable, err,
		)
	}
	defer httpResponse.Body.Close()

	if httpResponse.StatusCode < 200 || httpResponse.StatusCode >= 300 {
		responseBody, _ := io.ReadAll(
			io.LimitReader(httpResponse.Body, 8*1024),
		)

		switch httpResponse.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return provider.GenerateResponse{}, fmt.Errorf(
				"KodeKloud authentication failed: HTTP %d",
				httpResponse.StatusCode,
			)

		case http.StatusTooManyRequests:
			return provider.GenerateResponse{}, fmt.Errorf(
				"KodeKloud rate limit exceeded: HTTP %d",
				httpResponse.StatusCode,
			)

		default:
			return provider.GenerateResponse{}, fmt.Errorf(
				"KodeKloud request failed: HTTP %d: %s",
				httpResponse.StatusCode,
				strings.TrimSpace(string(responseBody)),
			)
		}
	}

	var result chatCompletionResponse

	if err := json.NewDecoder(
		io.LimitReader(httpResponse.Body, 2*1024*1024),
	).Decode(&result); err != nil {
		return provider.GenerateResponse{}, fmt.Errorf(
			"decode KodeKloud response: %w", err,
		)
	}

	if len(result.Choices) == 0 {
		return provider.GenerateResponse{},
			errors.New("KodeKloud returned no completion choices")
	}

	return provider.GenerateResponse{
		ID:           result.ID,
		Model:        result.Model,
		Provider:     c.Name(),
		Content:      result.Choices[0].Message.Content,
		InputTokens:  result.Usage.PromptTokens,
		OutputTokens: result.Usage.CompletionTokens,
	}, nil
}

var _ provider.Provider = (*Client)(nil)
