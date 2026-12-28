package kodekloud

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/SyedUmar95/inference-mesh/internal/provider"
)

type streamCompletionResponse struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
}

// Stream sends a streaming chat completion request to KodeKloud
// and forwards normalized content chunks to the caller.
func (c *Client) Stream(
	ctx context.Context,
	request provider.GenerateRequest,
	handler provider.StreamHandler,
) error {
	if c.apiKey == "" {
		return errors.New("kodekloud API key is not configured")
	}

	if request.Model == "" || len(request.Messages) == 0 || handler == nil {
		return provider.ErrInvalidRequest
	}

	payload := chatCompletionRequest{
		Model:       request.Model,
		Messages:    request.Messages,
		MaxTokens:   request.MaxTokens,
		Temperature: request.Temperature,
		Stream:      true,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal KodeKloud streaming request: %w", err)
	}

	endpoint := strings.TrimRight(c.baseURL, "/") + "/chat/completions"

	httpRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return fmt.Errorf("create KodeKloud streaming request: %w", err)
	}

	httpRequest.Header.Set("Authorization", "Bearer "+c.apiKey)
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "text/event-stream")

	httpResponse, err := c.streamClient.Do(httpRequest)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: KodeKloud streaming request failed", provider.ErrUnavailable)
	}
	defer httpResponse.Body.Close()

	if httpResponse.StatusCode < 200 || httpResponse.StatusCode >= 300 {
		switch httpResponse.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return fmt.Errorf("KodeKloud authentication failed: HTTP %d", httpResponse.StatusCode)
		case http.StatusTooManyRequests:
			return fmt.Errorf("KodeKloud rate limit exceeded: HTTP %d", httpResponse.StatusCode)
		default:
			if httpResponse.StatusCode >= 500 {
				return fmt.Errorf("%w: KodeKloud returned HTTP %d", provider.ErrUnavailable, httpResponse.StatusCode)
			}
			return fmt.Errorf("KodeKloud rejected streaming request: HTTP %d", httpResponse.StatusCode)
		}
	}

	return readSSEStream(ctx, httpResponse.Body, handler)
}

func readSSEStream(
	ctx context.Context,
	body io.Reader,
	handler provider.StreamHandler,
) error {
	scanner := bufio.NewScanner(body)

	// The default Scanner limit is 64 KiB. Allow larger SSE events.
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)

	var dataLines []string
	done := false

	dispatch := func() error {
		if len(dataLines) == 0 {
			return nil
		}

		data := strings.Join(dataLines, "\n")
		dataLines = nil

		if data == "[DONE]" {
			done = true
			return nil
		}

		var event streamCompletionResponse
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return fmt.Errorf("decode KodeKloud SSE event: %w", err)
		}

		for _, choice := range event.Choices {
			if err := ctx.Err(); err != nil {
				return err
			}

			if choice.Delta.Content == "" {
				continue
			}

			if err := handler(provider.StreamChunk{
				Content: choice.Delta.Content,
			}); err != nil {
				return err
			}
		}

		return nil
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}

		line := strings.TrimSuffix(scanner.Text(), "\r")

		if line == "" {
			if err := dispatch(); err != nil {
				return err
			}
			if done {
				return nil
			}
			continue
		}

		// SSE comment / heartbeat.
		if strings.HasPrefix(line, ":") {
			continue
		}

		field, value, found := strings.Cut(line, ":")
		if !found || field != "data" {
			continue
		}

		// SSE permits one optional space after the colon.
		dataLines = append(dataLines, strings.TrimPrefix(value, " "))
	}

	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("read KodeKloud SSE stream: %w", err)
	}

	// Dispatch a final event even if the stream ended without a blank line.
	if err := dispatch(); err != nil {
		return err
	}

	if done {
		return nil
	}

	return io.ErrUnexpectedEOF
}

var _ provider.StreamingProvider = (*Client)(nil)
